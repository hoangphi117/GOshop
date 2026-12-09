package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"

	"goshop/shared/pkg/auth"
	"goshop/shared/pkg/utils"
)

type seededUser struct {
	UserID   int32  `json:"user_id"`
	UserUUID string `json:"user_uuid"`
	Email    string `json:"email"`
	Token    string `json:"token"`
}

type tokensBundle struct {
	BaseURL       string       `json:"base_url"`
	APIKey        string       `json:"api_key"`
	FlashSaleUUID string       `json:"flash_sale_uuid"`
	ProductUUID   string       `json:"product_uuid"`
	ProductName   string       `json:"product_name"`
	SalePrice     float64      `json:"sale_price"`
	Quota         int          `json:"quota"`
	PerUserLimit  int          `json:"per_user_limit"`
	DistrictID    int          `json:"district_id"`
	WardCode      string       `json:"ward_code"`
	AdminToken    string       `json:"admin_token"`
	Users         []seededUser `json:"users"`
}

func main() {
	_ = godotenv.Load("../../.env", "../../../backend/.env", ".env")

	var (
		userCount     = flag.Int("count", 500, "number of distinct loadtest users to seed")
		quota         = flag.Int("quota", 10, "flash sale slot quota")
		perUserLimit  = flag.Int("per-user-limit", 1, "per-user purchase limit")
		baseURL       = flag.String("base-url", "http://localhost:8080", "API gateway base URL")
		apiKey        = flag.String("api-key", os.Getenv("API_KEY"), "X-API-KEY header value")
		identityDSN   = flag.String("identity-dsn", os.Getenv("IDENTITY_CONNECTION_STRING"), "Identity PostgreSQL DSN")
		productUUID   = flag.String("product-uuid", "", "optional target product UUID (auto-selected when empty)")
		salePrice     = flag.Float64("sale-price", 0, "optional flash sale price (defaults to 50% of product price)")
		districtID    = flag.Int("district-id", 1442, "GHN shipping district_id for test orders")
		wardCode      = flag.String("ward-code", "21211", "GHN shipping ward_code for test orders")
		outPath       = flag.String("out", "../../../scripts/loadtest/.tokens.json", "output JSON path for tokens bundle")
		skipFlashSale = flag.Bool("skip-flash-sale", false, "only seed users & mint tokens without creating a flash sale")
	)
	flag.Parse()

	if *userCount <= 0 {
		fatalf("count must be > 0")
	}
	if *quota <= 0 || *quota >= *userCount {
		fatalf("quota (%d) must be between 1 and count-1 (%d)", *quota, *userCount-1)
	}
	if *identityDSN == "" {
		*identityDSN = resolveIdentityDSN()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	// Ensure JWT keys resolve cleanly on the host even if backend/.env carries container paths.
	ensureHostKeyEnv("JWT_PRIVATE_KEY", []string{"../../certs/jwt_private.pem", "../../../certs/jwt_private.pem", "certs/jwt_private.pem"})
	ensureHostKeyEnv("JWT_PUBLIC_KEY", []string{"../../certs/jwt_public.pem", "../../../certs/jwt_public.pem", "certs/jwt_public.pem"})

	jwtSvc := auth.NewJWTService(nil)

	conn, err := pgx.Connect(ctx, *identityDSN)
	if err != nil {
		fatalf("connect identity DB: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	// 1. Seed / upsert loadtest admin + 500 distinct member users.
	adminUser, err := upsertUser(ctx, conn, "flash_loadtest_admin@loadtest.local", "Flash Loadtest Admin", 1)
	if err != nil {
		fatalf("upsert admin user: %v", err)
	}
	adminToken, err := jwtSvc.GenerateAccessToken(auth.UserTokenPayload{
		UserID:   adminUser.UserID,
		UserUUID: adminUser.UserUUID,
		Email:    adminUser.Email,
		Role:     1,
	})
	if err != nil {
		fatalf("generate admin JWT: %v", err)
	}

	users := make([]seededUser, 0, *userCount)
	for i := 1; i <= *userCount; i++ {
		email := fmt.Sprintf("flash_loadtest_%03d@loadtest.local", i)
		name := fmt.Sprintf("Flash Loadtest User %03d", i)
		u, err := upsertUser(ctx, conn, email, name, 3)
		if err != nil {
			fatalf("upsert user %s: %v", email, err)
		}
		tok, err := jwtSvc.GenerateAccessToken(auth.UserTokenPayload{
			UserID:   u.UserID,
			UserUUID: u.UserUUID,
			Email:    u.Email,
			Role:     3,
		})
		if err != nil {
			fatalf("generate JWT for %s: %v", email, err)
		}
		u.Token = tok
		users = append(users, u)
	}
	fmt.Printf("Seeded %d member users + 1 admin and minted RS256 access tokens.\n", len(users))

	cleanBase := strings.TrimRight(*baseURL, "/")
	httpClient := &http.Client{Timeout: 15 * time.Second}

	var (
		chosenUUID  = strings.TrimSpace(*productUUID)
		chosenName  = ""
		chosenPrice = *salePrice
		saleUUID    = ""
	)

	if !*skipFlashSale {
		// 2. Resolve target product with stock >= quota.
		if chosenUUID == "" || chosenPrice <= 0 {
			pUUID, pName, regularPrice, err := pickProduct(ctx, httpClient, cleanBase, *apiKey, chosenUUID, *quota)
			if err != nil {
				fatalf("pick product: %v", err)
			}
			chosenUUID = pUUID
			chosenName = pName
			if chosenPrice <= 0 {
				chosenPrice = math.Max(1000, math.Round(regularPrice*0.5))
			}
		}

		// 3. Create active flash sale campaign (validates inventory + warms Redis).
		saleUUID, err = createActiveCampaign(
			ctx,
			httpClient,
			cleanBase,
			*apiKey,
			adminToken,
			chosenUUID,
			chosenPrice,
			*quota,
			*perUserLimit,
		)
		if err != nil {
			fatalf("create active flash sale: %v", err)
		}
	}

	bundle := tokensBundle{
		BaseURL:       cleanBase,
		APIKey:        *apiKey,
		FlashSaleUUID: saleUUID,
		ProductUUID:   chosenUUID,
		ProductName:   chosenName,
		SalePrice:     chosenPrice,
		Quota:         *quota,
		PerUserLimit:  *perUserLimit,
		DistrictID:    *districtID,
		WardCode:      *wardCode,
		AdminToken:    adminToken,
		Users:         users,
	}

	absOut, err := filepath.Abs(*outPath)
	if err != nil {
		fatalf("resolve output path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		fatalf("mkdir %s: %v", filepath.Dir(absOut), err)
	}
	raw, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		fatalf("marshal bundle: %v", err)
	}
	if err := os.WriteFile(absOut, raw, 0o600); err != nil {
		fatalf("write %s: %v", absOut, err)
	}

	if !*skipFlashSale {
		fmt.Printf("Created active flash sale %s (product=%s, quota=%d, per_user_limit=%d, sale_price=%.0f)\n",
			saleUUID, chosenUUID, *quota, *perUserLimit, chosenPrice)
	}
	fmt.Printf("Exported tokens bundle to %s\n", absOut)
}

func upsertUser(ctx context.Context, conn *pgx.Conn, email, fullname string, level int32) (seededUser, error) {
	const q = `
INSERT INTO users (user_fullname, user_email, user_status, user_level)
VALUES ($1, $2, 1, $3)
ON CONFLICT (user_email) DO UPDATE
SET user_status = 1,
    user_level = EXCLUDED.user_level,
    user_deleted_at = NULL
RETURNING user_id, user_uuid, user_email`

	var (
		id       int32
		u        uuid.UUID
		outEmail string
	)
	if err := conn.QueryRow(ctx, q, fullname, email, level).Scan(&id, &u, &outEmail); err != nil {
		return seededUser{}, err
	}
	return seededUser{
		UserID:   id,
		UserUUID: u.String(),
		Email:    outEmail,
	}, nil
}

func pickProduct(ctx context.Context, client *http.Client, baseURL, apiKey, requestedUUID string, minStock int) (string, string, float64, error) {
	endpoint := baseURL + "/api/v1/products?limit=50"
	if requestedUUID != "" {
		endpoint = baseURL + "/api/v1/products/" + requestedUUID
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", "", 0, err
	}
	if apiKey != "" {
		req.Header.Set("X-API-KEY", apiKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", "", 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", "", 0, fmt.Errorf("GET %s returned %d: %s", endpoint, resp.StatusCode, string(body))
	}

	type productItem struct {
		UUID  string  `json:"uuid"`
		Name  string  `json:"name"`
		Price float64 `json:"price"`
		Stock int     `json:"stock"`
	}

	if requestedUUID != "" {
		var env struct {
			Data productItem `json:"data"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return "", "", 0, err
		}
		if env.Data.Stock < minStock {
			return "", "", 0, fmt.Errorf("product %s has stock %d < required quota %d", env.Data.UUID, env.Data.Stock, minStock)
		}
		return env.Data.UUID, env.Data.Name, env.Data.Price, nil
	}

	var env struct {
		Data []productItem `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return "", "", 0, err
	}
	for _, p := range env.Data {
		if p.UUID != "" && p.Stock >= minStock && p.Price > 0 {
			return p.UUID, p.Name, p.Price, nil
		}
	}
	return "", "", 0, fmt.Errorf("no product found with stock >= %d; pass -product-uuid or restock a product", minStock)
}

func createActiveCampaign(
	ctx context.Context,
	client *http.Client,
	baseURL, apiKey, adminToken, productUUID string,
	salePrice float64,
	quota, perUserLimit int,
) (string, error) {
	now := time.Now().UTC()
	payload := map[string]any{
		"title":     fmt.Sprintf("k6 Race Proof %s", now.Format("15:04:05")),
		"starts_at": now.Add(-1 * time.Minute).Format(time.RFC3339),
		"ends_at":   now.Add(2 * time.Hour).Format(time.RFC3339),
		"items": []map[string]any{
			{
				"product_uuid":   productUUID,
				"sale_price":     salePrice,
				"quota":          quota,
				"per_user_limit": perUserLimit,
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/admin/flash-sales", bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+adminToken)
	if apiKey != "" {
		req.Header.Set("X-API-KEY", apiKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("POST /api/v1/admin/flash-sales returned %d: %s", resp.StatusCode, string(body))
	}

	var env struct {
		Data struct {
			UUID string `json:"uuid"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return "", err
	}
	if env.Data.UUID == "" {
		return "", fmt.Errorf("missing flash sale uuid in response: %s", string(body))
	}
	return env.Data.UUID, nil
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "seed-flash-users: "+format+"\n", args...)
	os.Exit(1)
}

func resolveIdentityDSN() string {
	if raw := strings.TrimSpace(os.Getenv("DB_IDENTITY_URL")); raw != "" {
		return raw
	}
	host := utils.GetEnv("IDENTITY_DB_HOST", utils.GetEnv("DB_IDENTITY_HOST", utils.GetEnv("DB_HOST", "localhost")))
	// Container hostnames like "postgres" do not resolve on the host OS.
	if host == "postgres" {
		host = "localhost"
	}
	port := utils.GetEnv("IDENTITY_DB_PORT", utils.GetEnv("DB_IDENTITY_PORT", utils.GetEnv("DB_PORT", "5432")))
	user := utils.GetEnv("IDENTITY_DB_USER", utils.GetEnv("DB_IDENTITY_USER", utils.GetEnv("DB_USER", "postgres")))
	password := utils.GetEnv("IDENTITY_DB_PASSWORD", utils.GetEnv("DB_IDENTITY_PASSWORD", os.Getenv("DB_PASSWORD")))
	dbName := utils.GetEnv("IDENTITY_DB_NAME", utils.GetEnv("DB_IDENTITY_NAME", "shopping_identity"))
	sslMode := utils.GetEnv("IDENTITY_DB_SSL_MODE", utils.GetEnv("DB_IDENTITY_SSL_MODE", utils.GetEnv("DB_SSL_MODE", "disable")))

	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=%s",
		url.QueryEscape(user), url.QueryEscape(password), host, port, dbName, sslMode)
}

func ensureHostKeyEnv(envName string, candidates []string) {
	curr := strings.TrimSpace(os.Getenv(envName))
	if curr != "" {
		if _, err := os.Stat(curr); err == nil {
			return
		}
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			_ = os.Setenv(envName, p)
			return
		}
	}
}
