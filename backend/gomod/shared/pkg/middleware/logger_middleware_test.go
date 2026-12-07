package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
)

func TestLoggerMiddleware_ProductionSkipsResponseBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("APP_ENV", "production")
	t.Setenv("LOG_HTTP_BODIES", "")

	var logBuf bytes.Buffer
	zlog := zerolog.New(&logBuf)

	r := gin.New()
	r.Use(LoggerMiddleware(&zlog))
	r.GET("/api/v1/products", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"items": []string{"laptop", "phone"}})
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/products?page=1", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}

	var entry map[string]any
	if err := json.Unmarshal(logBuf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid JSON log: %v\nraw: %s", err, logBuf.String())
	}
	if _, hasBody := entry["response_body"]; hasBody {
		t.Fatalf("expected production log to omit response_body, got %v", entry["response_body"])
	}
	if entry["response_bytes"] == nil || entry["response_bytes"].(float64) <= 0 {
		t.Fatalf("expected positive response_bytes, got %v", entry["response_bytes"])
	}
	if int(entry["status_code"].(float64)) != http.StatusOK {
		t.Fatalf("expected status_code 200, got %v", entry["status_code"])
	}
}

func TestLoggerMiddleware_DevelopmentCapturesBodies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("APP_ENV", "development")

	var logBuf bytes.Buffer
	zlog := zerolog.New(&logBuf)

	r := gin.New()
	r.Use(LoggerMiddleware(&zlog))
	r.POST("/api/v1/auth/login", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"a@b.com","password":"secret"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	var entry map[string]any
	if err := json.Unmarshal(logBuf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid JSON log: %v", err)
	}
	if entry["response_body"] == nil {
		t.Fatalf("expected development log to include response_body")
	}
	reqBody, _ := entry["request_body"].(map[string]any)
	if reqBody["password"] != "*****" {
		t.Fatalf("expected password masked, got %v", reqBody["password"])
	}
}

func buildProductListPayload() []byte {
	type item struct {
		UUID        string  `json:"uuid"`
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Price       float64 `json:"price"`
		Stock       int     `json:"stock"`
	}
	items := make([]item, 24)
	for i := range items {
		items[i] = item{
			UUID:        "5059c978-5f06-4e4e-96d5-b7b51376fd5f",
			Name:        "Bose QuietComfort ANC Max Studio Edition",
			Description: strings.Repeat("High-fidelity wireless audio device with 24h battery. ", 12),
			Price:       2290000,
			Stock:       91,
		}
	}
	b, _ := json.Marshal(gin.H{"status": "success", "data": items})
	return b
}

func BenchmarkLoggerMiddleware_Production(b *testing.B) {
	gin.SetMode(gin.ReleaseMode)
	b.Setenv("APP_ENV", "production")
	b.Setenv("LOG_HTTP_BODIES", "")
	payload := buildProductListPayload()
	zlog := zerolog.New(io.Discard)

	r := gin.New()
	r.Use(LoggerMiddleware(&zlog))
	r.GET("/api/v1/products", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json", payload)
	})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/products?page=1&limit=24", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
	}
}

func BenchmarkLoggerMiddleware_VerboseBodies(b *testing.B) {
	gin.SetMode(gin.ReleaseMode)
	b.Setenv("APP_ENV", "development")
	payload := buildProductListPayload()
	zlog := zerolog.New(io.Discard)

	r := gin.New()
	r.Use(LoggerMiddleware(&zlog))
	r.GET("/api/v1/products", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/json", payload)
	})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/products?page=1&limit=24", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
	}
}
