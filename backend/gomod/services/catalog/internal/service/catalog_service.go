package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	catalogsqlc "goshop/services/catalog/internal/db/sqlc"
	"goshop/services/catalog/internal/dto"
	"goshop/services/catalog/internal/repository"
	inventorycontract "goshop/services/inventory/contract"
	"goshop/shared/pkg/cache"
	"goshop/shared/pkg/logger"
	"goshop/shared/pkg/search"
	"goshop/shared/pkg/utils"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"
	"golang.org/x/text/encoding/charmap"
)

type CatalogService interface {
	// Categories
	CreateCategory(ctx context.Context, input dto.CreateCategoryInput) (*dto.CategoryDTO, error)
	GetCategoryByUUID(ctx context.Context, u uuid.UUID) (*dto.CategoryDTO, error)
	GetCategoryBySlug(ctx context.Context, slug string) (*dto.CategoryDTO, error)
	GetCategoryByID(ctx context.Context, id int32) (*dto.CategoryDTO, error)
	GetAllCategories(ctx context.Context, activeOnly *bool) ([]dto.CategoryDTO, error)
	GetCategoryTree(ctx context.Context) ([]dto.CategoryDTO, error)

	// FAQs
	ListFAQs(ctx context.Context, q *string, limit, offset int32) ([]dto.FAQDTO, error)
	UpdateCategory(ctx context.Context, input dto.UpdateCategoryInput) (*dto.CategoryDTO, error)
	SoftDeleteCategory(ctx context.Context, u uuid.UUID) (*dto.CategoryDTO, error)
	RestoreCategory(ctx context.Context, u uuid.UUID) (*dto.CategoryDTO, error)
	TrashCategory(ctx context.Context, u uuid.UUID) error

	// Products
	CreateProduct(ctx context.Context, input dto.CreateProductInput) (*dto.ProductDTO, error)
	GetProductByUUID(ctx context.Context, u uuid.UUID) (*dto.ProductDTO, error)
	GetProductBySlug(ctx context.Context, slug string) (*dto.ProductDTO, error)
	GetProductByID(ctx context.Context, id int32) (*dto.ProductDTO, error)
	GetProductsBatch(ctx context.Context, uuids []string, ids []int32) ([]dto.ProductDTO, error)
	ValidateProducts(ctx context.Context, uuids []string) (bool, []string, error)
	GetAllProducts(
		ctx context.Context,
		search, categoryUUID string,
		minPrice, maxPrice, minRating float64,
		status int32,
		orderBy, sort string,
		page, limit int32,
		deleted bool,
		specs map[string][]string,
	) ([]dto.ProductDTO, int32, error)
	GetCategoryFacets(ctx context.Context, categorySlugOrUUID string) (*dto.CategoryFacetsResponseDTO, error)
	SearchProducts(
		ctx context.Context,
		q, categoryUUID string,
		minPrice, maxPrice, minRating float64,
		sort string,
		page, limit int32,
	) ([]dto.ProductDTO, int64, error)
	SuggestProducts(ctx context.Context, q string, limit int32) ([]dto.ProductSuggestionDTO, error)
	// SuggestProductsFiltered is the same read with a caller-supplied
	// Meilisearch filter, used by hybrid search so the keyword half cannot
	// return hits the shopper excluded. The filter is ANDed with the sellable
	// predicate; it never replaces it.
	SuggestProductsFiltered(ctx context.Context, q, filter string, limit int32) ([]dto.ProductSuggestionDTO, error)
	UpdateProduct(ctx context.Context, input dto.UpdateProductInput) (*dto.ProductDTO, error)
	SoftDeleteProduct(ctx context.Context, u uuid.UUID) (*dto.ProductDTO, error)
	RestoreProduct(ctx context.Context, u uuid.UUID) (*dto.ProductDTO, error)
	TrashProduct(ctx context.Context, u uuid.UUID) error

	// Variants
	CreateVariant(ctx context.Context, productUUID uuid.UUID, input dto.CreateVariantInput) (*dto.ProductVariantDTO, error)
	GetVariantsByProduct(ctx context.Context, productUUID uuid.UUID, activeOnly bool) ([]dto.ProductVariantDTO, error)
	UpdateVariant(ctx context.Context, productUUID, variantUUID uuid.UUID, input dto.UpdateVariantInput) (*dto.ProductVariantDTO, error)
	DeleteVariant(ctx context.Context, productUUID, variantUUID uuid.UUID) error
	ImportProductsCSV(ctx context.Context, file io.Reader) (*dto.ProductCSVImportResponse, error)

	// Outbox & Sync
	StartOutboxWorker(ctx context.Context)
	ProcessOutboxBatch(ctx context.Context) (int, error)
}

type catalogService struct {
	repo            repository.CatalogRepository
	pool            *pgxpool.Pool
	cache           cache.RedisCacheService
	search          *search.Client
	inventoryClient inventorycontract.InventoryClient
	reembed         *reembedClient
	// mediaBase is S3_PUBLIC_BASE_URL; product images are normalized against it
	// so nothing external ever sees the storage origin.
	mediaBase string
	sf        singleflight.Group
}

func NewCatalogService(
	repo repository.CatalogRepository,
	pool *pgxpool.Pool,
	cache cache.RedisCacheService,
	searchClient *search.Client,
	inventoryClient inventorycontract.InventoryClient,
) CatalogService {
	reembedClient := newReembedClient(os.Getenv("RECOMMENDATIONS_SERVICE_URL"))
	if reembedClient == nil {
		logger.Log.Info().Msg("RECOMMENDATIONS_SERVICE_URL unset; new products will not be embedded until the recommender restarts")
	}
	return &catalogService{
		repo:            repo,
		pool:            pool,
		cache:           cache,
		search:          searchClient,
		inventoryClient: inventoryClient,
		reembed:         reembedClient,
		mediaBase:       os.Getenv("S3_PUBLIC_BASE_URL"),
	}
}

// rewriteImage makes every outbound product image origin-agnostic. Rows written
// before the media service returned relative paths still carry
// http://host:9000/goshop-media/... or a stale edge origin; collapsing them to
// /goshop-media/... keeps the API in one shape and lets the client resolve it.
func (s *catalogService) rewriteImage(p *dto.ProductDTO) {
	if p == nil || p.ImageURL == nil {
		return
	}
	clean := utils.PublicMediaPath(s.mediaBase, *p.ImageURL)
	if clean == *p.ImageURL {
		return
	}
	p.ImageURL = &clean
}

// persistImage keeps the stored row origin-agnostic. The API response can be
// rewritten on read, but the row outlives whichever host produced it.
func (s *catalogService) persistImage(u **string) {
	if s.mediaBase == "" || u == nil || *u == nil || **u == "" {
		return
	}
	clean := utils.PublicMediaPath(s.mediaBase, **u)
	*u = &clean
}

func (s *catalogService) rewriteImages(list []dto.ProductDTO) []dto.ProductDTO {
	for i := range list {
		s.rewriteImage(&list[i])
	}
	return list
}

// cleanRow is rewriteImage for the row type the search document is built from.
func (s *catalogService) cleanRow(r catalogsqlc.GetProductByUUIDRow) catalogsqlc.GetProductByUUIDRow {
	if s.mediaBase != "" && r.ProductImageUrl != nil {
		clean := utils.PublicMediaPath(s.mediaBase, *r.ProductImageUrl)
		r.ProductImageUrl = &clean
	}
	return r
}

// =============================================================================
// FAQs
// =============================================================================

// ListFAQs serves the public FAQ endpoints. limit <= 0 means "every active
// row", which is what the assistant wants: the FAQ set is small and the model
// benefits from the full list rather than a truncated one.
func (s *catalogService) ListFAQs(ctx context.Context, q *string, limit, offset int32) ([]dto.FAQDTO, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	items, err := s.repo.ListFAQs(ctx, q, limit, offset)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to list faqs", err)
	}
	return dto.MapFAQsToDTOs(items), nil
}

// =============================================================================
// CATEGORIES
// =============================================================================

func (s *catalogService) CreateCategory(ctx context.Context, input dto.CreateCategoryInput) (*dto.CategoryDTO, error) {
	slug, err := generateUniqueSlug(ctx, input.Name, func(slugCtx context.Context, sl string) error {
		_, err := s.repo.GetCategoryBySlug(slugCtx, sl)
		return err
	})
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to generate category slug", err)
	}

	status := int32(1)
	if input.Status > 0 {
		status = input.Status
	}

	cat, err := s.repo.CreateCategory(ctx, catalogsqlc.CreateCategoryParams{
		CategoryName:        input.Name,
		CategorySlug:        slug,
		CategoryDescription: input.Description,
		CategoryStatus:      status,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, utils.NewError(utils.ErrCodeConflict, "category already exists")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to create category", err)
	}

	if s.cache != nil {
		_ = s.cache.Clear("categories:*")
	}

	s.assignCategoryParent(ctx, cat.CategoryUuid, input.ParentUUID, input.ParentID)

	res := dto.MapCategoryToDTO(cat)
	return &res, nil
}

func (s *catalogService) GetCategoryByUUID(ctx context.Context, u uuid.UUID) (*dto.CategoryDTO, error) {
	cat, err := s.repo.GetCategoryByUUID(ctx, u)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "category not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to get category", err)
	}
	res := dto.MapCategoryToDTO(cat)
	return &res, nil
}

func (s *catalogService) GetCategoryBySlug(ctx context.Context, slug string) (*dto.CategoryDTO, error) {
	cat, err := s.repo.GetCategoryBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "category not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to get category", err)
	}
	res := dto.MapCategoryToDTO(cat)
	return &res, nil
}

func (s *catalogService) GetCategoryByID(ctx context.Context, id int32) (*dto.CategoryDTO, error) {
	cat, err := s.repo.GetCategoryByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "category not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to get category", err)
	}
	res := dto.MapCategoryToDTO(cat)
	return &res, nil
}

func (s *catalogService) GetAllCategories(ctx context.Context, activeOnly *bool) ([]dto.CategoryDTO, error) {
	cacheKey := "categories:all"
	if activeOnly != nil {
		if *activeOnly {
			cacheKey = "categories:active"
		} else {
			cacheKey = "categories:inactive"
		}
	}

	if s.cache != nil {
		var cached []dto.CategoryDTO
		if err := s.cache.Get(cacheKey, &cached); err == nil && cached != nil {
			return cached, nil
		}
	}

	resAny, err, _ := s.sf.Do(cacheKey, func() (any, error) {
		cats, err := s.repo.ListCategories(ctx, activeOnly)
		if err != nil {
			return nil, utils.WrapError(utils.ErrCodeInternal, "failed to list categories", err)
		}
		dtos := dto.MapCategoriesToDTOs(cats)
		if s.cache != nil {
			_ = s.cache.Set(cacheKey, dtos, 5*time.Minute)
		}
		return dtos, nil
	})
	if err != nil {
		return nil, err
	}
	return resAny.([]dto.CategoryDTO), nil
}

func (s *catalogService) UpdateCategory(ctx context.Context, input dto.UpdateCategoryInput) (*dto.CategoryDTO, error) {
	u, err := uuid.Parse(input.UUID)
	if err != nil {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "invalid category UUID")
	}

	params := catalogsqlc.UpdateCategoryParams{
		CategoryUuid:        u,
		CategoryName:        input.Name,
		CategoryDescription: input.Description,
		CategoryStatus:      input.Status,
	}

	cat, err := s.repo.UpdateCategory(ctx, params)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "category not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to update category", err)
	}

	if s.cache != nil {
		_ = s.cache.Clear("categories:*")
	}

	if input.ParentUUID != nil || input.ParentID != nil {
		s.assignCategoryParent(ctx, cat.CategoryUuid, input.ParentUUID, input.ParentID)
	}

	res := dto.MapCategoryToDTO(cat)
	return &res, nil
}

func (s *catalogService) SoftDeleteCategory(ctx context.Context, u uuid.UUID) (*dto.CategoryDTO, error) {
	cat, err := s.repo.SoftDeleteCategory(ctx, u)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "category not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to delete category", err)
	}

	if s.cache != nil {
		_ = s.cache.Clear("categories:*")
	}

	res := dto.MapCategoryToDTO(cat)
	return &res, nil
}

func (s *catalogService) RestoreCategory(ctx context.Context, u uuid.UUID) (*dto.CategoryDTO, error) {
	cat, err := s.repo.RestoreCategory(ctx, u)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "category not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to restore category", err)
	}

	if s.cache != nil {
		_ = s.cache.Clear("categories:*")
	}

	res := dto.MapCategoryToDTO(cat)
	return &res, nil
}

func (s *catalogService) TrashCategory(ctx context.Context, u uuid.UUID) error {
	_, err := s.repo.TrashCategory(ctx, u)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return utils.NewError(utils.ErrCodeNotFound, "category not found")
		}
		return utils.WrapError(utils.ErrCodeInternal, "failed to trash category", err)
	}

	if s.cache != nil {
		_ = s.cache.Clear("categories:*")
	}

	return nil
}

// =============================================================================
// PRODUCTS
// =============================================================================

const (
	stockCacheTTL     = 30 * time.Second
	stockFetchTimeout = 1500 * time.Millisecond
)

func (s *catalogService) invalidateProductCaches() {
	if s.cache != nil {
		_ = s.cache.Clear("catalog:products:*")
		_ = s.cache.Clear("catalog:product:*")
	}
}

func (s *catalogService) enrichStockForDTO(ctx context.Context, d *dto.ProductDTO) error {
	if d == nil || d.UUID == "" {
		return nil
	}
	cacheKey := "catalog:stock:" + d.UUID
	if s.cache != nil {
		var cachedQty int32
		if err := s.cache.Get(cacheKey, &cachedQty); err == nil {
			d.Stock = cachedQty
			return nil
		}
	}
	if s.inventoryClient == nil {
		logger.Log.Warn().Str("product_uuid", d.UUID).Msg("Inventory client unavailable, returning fallback stock")
		return nil
	}
	resAny, err, _ := s.sf.Do("stock:"+d.UUID, func() (any, error) {
		fetchCtx, cancel := context.WithTimeout(context.Background(), stockFetchTimeout)
		defer cancel()
		stocks, err := s.inventoryClient.GetStock(fetchCtx, []string{d.UUID}, nil)
		if err != nil {
			return nil, err
		}
		var qty int32
		if len(stocks) > 0 {
			qty = stocks[0].Quantity
		}
		if s.cache != nil {
			_ = s.cache.Set(cacheKey, qty, stockCacheTTL)
		}
		return qty, nil
	})
	if err != nil {
		logger.Log.Warn().Err(err).Str("product_uuid", d.UUID).Msg("Failed to fetch stock from inventory service, returning fallback stock")
		return nil
	}
	d.Stock = resAny.(int32)
	return nil
}

func (s *catalogService) enrichStockForDTOs(ctx context.Context, dtos []dto.ProductDTO) ([]dto.ProductDTO, error) {
	if len(dtos) == 0 {
		return dtos, nil
	}

	uuids := make([]string, 0, len(dtos))
	seen := make(map[string]struct{}, len(dtos))
	for _, d := range dtos {
		if d.UUID != "" {
			if _, ok := seen[d.UUID]; !ok {
				seen[d.UUID] = struct{}{}
				uuids = append(uuids, d.UUID)
			}
		}
	}
	if len(uuids) == 0 {
		return dtos, nil
	}

	stockMap := make(map[string]int32, len(uuids))
	missingUUIDs := make([]string, 0, len(uuids))

	if s.cache != nil {
		if batchCache, ok := s.cache.(cache.BatchCache); ok {
			keys := make([]string, len(uuids))
			for i, u := range uuids {
				keys[i] = "catalog:stock:" + u
			}
			hits, _ := batchCache.MGet(keys)
			for i, u := range uuids {
				if raw, found := hits[keys[i]]; found {
					var qty int32
					if err := json.Unmarshal(raw, &qty); err == nil {
						stockMap[u] = qty
						continue
					}
				}
				missingUUIDs = append(missingUUIDs, u)
			}
		} else {
			for _, u := range uuids {
				var qty int32
				if err := s.cache.Get("catalog:stock:"+u, &qty); err == nil {
					stockMap[u] = qty
				} else {
					missingUUIDs = append(missingUUIDs, u)
				}
			}
		}
	} else {
		missingUUIDs = uuids
	}

	if len(missingUUIDs) > 0 {
		if s.inventoryClient == nil {
			logger.Log.Warn().Int("count", len(missingUUIDs)).Msg("Inventory client unavailable, returning fallback stocks")
		} else {
			sfKey := "stock:" + strings.Join(missingUUIDs, ",")
			resAny, err, _ := s.sf.Do(sfKey, func() (any, error) {
				fetchCtx, cancel := context.WithTimeout(context.Background(), stockFetchTimeout)
				defer cancel()
				stocks, err := s.inventoryClient.GetStock(fetchCtx, missingUUIDs, nil)
				if err != nil {
					return nil, err
				}
				fetched := make(map[string]int32, len(missingUUIDs))
				for _, st := range stocks {
					fetched[st.ProductUUID] = st.Quantity
				}
				if s.cache != nil {
					if batchCache, ok := s.cache.(cache.BatchCache); ok {
						toCache := make(map[string]any, len(missingUUIDs))
						for _, u := range missingUUIDs {
							toCache["catalog:stock:"+u] = fetched[u]
						}
						_ = batchCache.MSet(toCache, stockCacheTTL)
					} else {
						for _, u := range missingUUIDs {
							_ = s.cache.Set("catalog:stock:"+u, fetched[u], stockCacheTTL)
						}
					}
				}
				return fetched, nil
			})
			if err != nil {
				logger.Log.Warn().Err(err).Int("count", len(missingUUIDs)).Msg("Failed to fetch stocks from inventory service, returning fallback stocks")
			} else if fetched, ok := resAny.(map[string]int32); ok {
				for u, qty := range fetched {
					stockMap[u] = qty
				}
			}
		}
	}

	for i := range dtos {
		// A product with no inventory row is out of stock, not a broken service.
		// Failing the whole batch here made every search that reached a seeded
		// category without inventory rows (Cameras & Photography) return
		// SERVICE_UNAVAILABLE to the storefront and the assistant.
		// ponytail: missing row maps to 0 stock; if inventory ever needs to
		// distinguish "unknown" from "zero", return an explicit flag instead.
		dtos[i].Stock = stockMap[dtos[i].UUID]
	}
	return dtos, nil
}

func (s *catalogService) CreateProduct(ctx context.Context, input dto.CreateProductInput) (*dto.ProductDTO, error) {
	s.persistImage(&input.ImageURL)
	catUUID, err := uuid.Parse(input.CategoryUUID)
	if err != nil {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "invalid category UUID")
	}

	category, err := s.repo.GetCategoryByUUID(ctx, catUUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "category not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to get category", err)
	}

	slug, err := generateUniqueSlug(ctx, input.Name, func(slugCtx context.Context, sl string) error {
		_, err := s.repo.GetProductBySlug(slugCtx, sl)
		return err
	})
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to generate slug", err)
	}

	status := int32(1)
	if input.Status > 0 {
		status = input.Status
	}

	var sku *string
	if input.SKU != nil {
		trimmed := strings.ToUpper(strings.TrimSpace(*input.SKU))
		if trimmed != "" {
			sku = &trimmed
		}
	}

	created, err := s.repo.CreateProduct(ctx, catalogsqlc.CreateProductParams{
		ProductName:        input.Name,
		ProductSlug:        slug,
		ProductDescription: input.Description,
		ProductPrice:       utils.FloatToNumeric(input.Price),
		ProductSku:         sku,
		ProductCategoryID:  category.CategoryID,
		ProductImageUrl:    input.ImageURL,
		ProductStatus:      status,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, utils.NewError(utils.ErrCodeConflict, "product already exists")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to create product", err)
	}

	// Enqueue Outbox event for Meilisearch sync & trigger direct search sync
	if prodRow, err := s.repo.GetProductByUUID(ctx, created.ProductUuid); err == nil {
		doc := mapProductRowToSearchDoc(s.cleanRow(prodRow))
		if _, err := s.repo.InsertOutboxEvent(ctx, "product", created.ProductUuid.String(), "PRODUCT_UPSERT", doc); err != nil {
			return nil, s.compensateProductCreation(ctx, created.ProductUuid, utils.WrapError(utils.ErrCodeInternal, "failed to enqueue product event", err))
		}
	} else {
		if _, err := s.repo.InsertOutboxEvent(ctx, "product", created.ProductUuid.String(), "PRODUCT_UPSERT", created); err != nil {
			return nil, s.compensateProductCreation(ctx, created.ProductUuid, utils.WrapError(utils.ErrCodeInternal, "failed to enqueue product event", err))
		}
	}
	go s.syncProductToSearch(context.Background(), created.ProductUuid)
	// The product is sellable now, so its vector must exist before a shopper can
	// reach it. Best-effort in the background: a cold sidecar must not delay the
	// create response.
	go s.reembed.Embed(context.Background(), created.ProductUuid.String())

	// Adjust initial stock in inventory service. The product UUID is the
	// idempotency reference, so a retried call cannot double the initial stock.
	// On failure the product is kept and the stock init is queued in the
	// outbox, where the worker retries until inventory is reachable again.
	if err := s.initStock(ctx, created.ProductUuid.String(), created.ProductID, input.Stock); err != nil {
		if queueErr := s.queueInitialStock(ctx, created.ProductUuid.String(), created.ProductID, input.Stock); queueErr != nil {
			// Cannot guarantee recovery: fall back to compensating delete.
			cause := utils.WrapError(utils.ErrCodeServiceUnavailable, "failed to initialize stock and to queue the retry", errors.Join(err, queueErr))
			return nil, s.compensateProductCreation(ctx, created.ProductUuid, cause)
		}
		if s.cache != nil {
			_ = s.cache.Clear("products:*")
		}
		res := dto.MapCreateProductRowToDTO(created)
		res.Stock = max(input.Stock, 0)
		return &res, utils.NewError(utils.ErrCodeServiceUnavailable, "product created; stock initialization pending and will be retried automatically")
	}

	s.invalidateProductCaches()

	if len(input.Specifications) > 0 {
		_ = s.repo.UpdateProductSpecifications(ctx, created.ProductUuid, input.Specifications)
	}

	for idx, v := range input.Variants {
		if strings.TrimSpace(v.SKU) == "" {
			continue
		}
		if v.Position == 0 {
			v.Position = int32(idx)
		}
		if v.Status == 0 {
			v.Status = 1
		}
		if v.Price <= 0 {
			v.Price = input.Price
		}
		if v.Title == "" {
			v.Title = fmt.Sprintf("Variant %d", idx+1)
		}
		_, _ = s.CreateVariant(ctx, created.ProductUuid, v)
	}

	res := dto.MapCreateProductRowToDTO(created)
	res.Specifications = input.Specifications
	// Stock was written above; skip the extra inventory round-trip.
	res.Stock = max(input.Stock, 0)
	s.rewriteImage(&res)
	return &res, nil
}

// queueInitialStock persists an INITIAL_STOCK_SET outbox event so the outbox
// worker can retry the stock initialization after a transient inventory
// outage. Idempotency comes from the Movement.ReferenceID check in inventory.
func (s *catalogService) queueInitialStock(ctx context.Context, productUUID string, productID int32, quantity int32) error {
	if _, err := s.repo.InsertOutboxEvent(ctx, "product", productUUID, "INITIAL_STOCK_SET", map[string]any{
		"product_uuid": productUUID,
		"product_id":   productID,
		"quantity":     max(quantity, 0),
	}); err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "failed to enqueue initial stock retry event", err)
	}
	return nil
}

// initStock sets the opening quantity for a freshly created product. Called
// even for zero stock so every product gets an inventory row; the product UUID
// doubles as the idempotency reference so retries are safe.
func (s *catalogService) initStock(ctx context.Context, productUUID string, productID int32, quantity int32) error {
	if s.inventoryClient == nil {
		return utils.NewError(utils.ErrCodeServiceUnavailable, "inventory service is not configured")
	}
	if quantity < 0 {
		quantity = 0
	}
	ref := productUUID
	_, err := s.inventoryClient.AdjustStock(ctx, inventorycontract.AdjustStockInput{
		ProductUUID:    productUUID,
		ProductID:      productID,
		QuantityChange: quantity,
		ChangeType:     "INITIAL_STOCK",
		ReferenceID:    &ref,
	})
	return err
}

func (s *catalogService) compensateProductCreation(ctx context.Context, productUUID uuid.UUID, cause error) error {
	if _, err := s.repo.SoftDeleteProduct(ctx, productUUID); err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "product creation failed and compensation delete failed", errors.Join(cause, err))
	}
	if _, err := s.repo.InsertOutboxEvent(ctx, "product", productUUID.String(), "PRODUCT_DELETE", map[string]string{"id": productUUID.String()}); err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "product creation failed and delete event enqueue failed", errors.Join(cause, err))
	}
	return cause
}

func (s *catalogService) GetProductByUUID(ctx context.Context, u uuid.UUID) (*dto.ProductDTO, error) {
	cacheKey := "catalog:product:" + u.String()
	var cached dto.ProductDTO
	if s.cache != nil {
		if err := s.cache.Get(cacheKey, &cached); err == nil && cached.UUID != "" {
			if err := s.enrichStockForDTO(ctx, &cached); err != nil {
				return nil, err
			}
			return &cached, nil
		}
	}

	resAny, err, _ := s.sf.Do(cacheKey, func() (any, error) {
		prod, err := s.repo.GetProductByUUID(ctx, u)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
				return nil, utils.NewError(utils.ErrCodeNotFound, "product not found")
			}
			return nil, utils.WrapError(utils.ErrCodeInternal, "failed to get product", err)
		}

		res := dto.MapProductRowToDTO(prod)
		s.rewriteImage(&res)
		if specs, err := s.repo.GetProductSpecifications(ctx, prod.ProductUuid); err == nil {
			res.Specifications = specs
		}
		if s.cache != nil {
			_ = s.cache.Set(cacheKey, res, 5*time.Minute)
		}
		return res, nil
	})
	if err != nil {
		return nil, err
	}

	res := resAny.(dto.ProductDTO)
	if err := s.enrichStockForDTO(ctx, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (s *catalogService) GetProductBySlug(ctx context.Context, slug string) (*dto.ProductDTO, error) {
	prod, err := s.repo.GetProductBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "product not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to get product", err)
	}

	res := dto.ProductDTO{
		ID:           prod.ProductID,
		UUID:         prod.ProductUuid.String(),
		Name:         prod.ProductName,
		Slug:         prod.ProductSlug,
		Description:  prod.ProductDescription,
		Price:        utils.NumericToFloat(prod.ProductPrice),
		Stock:        0,
		SKU:          prod.ProductSku,
		CategoryID:   prod.ProductCategoryID,
		CategoryUUID: prod.CategoryUuid.String(),
		CategoryName: prod.CategoryName,
		ImageURL:     prod.ProductImageUrl,
		Status:       "Active",
		AvgRating:    utils.NumericToFloat(prod.ProductAvgRating),
		ReviewCount:  prod.ProductReviewCount,
		CreatedAt:    prod.ProductCreatedAt.Format(time.RFC3339),
		UpdatedAt:    prod.ProductUpdatedAt.Format(time.RFC3339),
	}
	s.rewriteImage(&res)
	if specs, err := s.repo.GetProductSpecifications(ctx, prod.ProductUuid); err == nil {
		res.Specifications = specs
	}
	if err := s.enrichStockForDTO(ctx, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (s *catalogService) GetProductByID(ctx context.Context, id int32) (*dto.ProductDTO, error) {
	prod, err := s.repo.GetProductByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "product not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to get product", err)
	}

	res := dto.ProductDTO{
		ID:           prod.ProductID,
		UUID:         prod.ProductUuid.String(),
		Name:         prod.ProductName,
		Slug:         prod.ProductSlug,
		Description:  prod.ProductDescription,
		Price:        utils.NumericToFloat(prod.ProductPrice),
		Stock:        0,
		SKU:          prod.ProductSku,
		CategoryID:   prod.ProductCategoryID,
		CategoryUUID: prod.CategoryUuid.String(),
		CategoryName: prod.CategoryName,
		ImageURL:     prod.ProductImageUrl,
		Status:       "Active",
		AvgRating:    utils.NumericToFloat(prod.ProductAvgRating),
		ReviewCount:  prod.ProductReviewCount,
		CreatedAt:    prod.ProductCreatedAt.Format(time.RFC3339),
		UpdatedAt:    prod.ProductUpdatedAt.Format(time.RFC3339),
	}
	s.rewriteImage(&res)
	if specs, err := s.repo.GetProductSpecifications(ctx, prod.ProductUuid); err == nil {
		res.Specifications = specs
	}
	if err := s.enrichStockForDTO(ctx, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (s *catalogService) GetProductsBatch(ctx context.Context, uuids []string, ids []int32) ([]dto.ProductDTO, error) {
	var results []dto.ProductDTO

	if len(uuids) > 0 {
		parsedUUIDs := make([]uuid.UUID, 0, len(uuids))
		for _, uStr := range uuids {
			if u, err := uuid.Parse(uStr); err == nil {
				parsedUUIDs = append(parsedUUIDs, u)
			}
		}
		if len(parsedUUIDs) > 0 {
			rows, err := s.repo.GetProductsByUUIDs(ctx, parsedUUIDs)
			if err != nil {
				return nil, utils.WrapError(utils.ErrCodeInternal, "failed to batch fetch by UUIDs", err)
			}
			for _, r := range rows {
				results = append(results, dto.ProductDTO{
					ID:           r.ProductID,
					UUID:         r.ProductUuid.String(),
					Name:         r.ProductName,
					Slug:         r.ProductSlug,
					Description:  r.ProductDescription,
					Price:        utils.NumericToFloat(r.ProductPrice),
					Stock:        0,
					SKU:          r.ProductSku,
					CategoryID:   r.ProductCategoryID,
					CategoryUUID: r.CategoryUuid.String(),
					CategoryName: r.CategoryName,
					ImageURL:     r.ProductImageUrl,
					Status:       "Active",
					AvgRating:    utils.NumericToFloat(r.ProductAvgRating),
					ReviewCount:  r.ProductReviewCount,
					CreatedAt:    r.ProductCreatedAt.Format(time.RFC3339),
					UpdatedAt:    r.ProductUpdatedAt.Format(time.RFC3339),
				})
			}
		}
	}

	if len(ids) > 0 {
		rows, err := s.repo.GetProductsByIDs(ctx, ids)
		if err != nil {
			return nil, utils.WrapError(utils.ErrCodeInternal, "failed to batch fetch by IDs", err)
		}
		for _, r := range rows {
			results = append(results, dto.ProductDTO{
				ID:           r.ProductID,
				UUID:         r.ProductUuid.String(),
				Name:         r.ProductName,
				Slug:         r.ProductSlug,
				Description:  r.ProductDescription,
				Price:        utils.NumericToFloat(r.ProductPrice),
				Stock:        0,
				SKU:          r.ProductSku,
				CategoryID:   r.ProductCategoryID,
				CategoryUUID: r.CategoryUuid.String(),
				CategoryName: r.CategoryName,
				ImageURL:     r.ProductImageUrl,
				Status:       "Active",
				AvgRating:    utils.NumericToFloat(r.ProductAvgRating),
				ReviewCount:  r.ProductReviewCount,
				CreatedAt:    r.ProductCreatedAt.Format(time.RFC3339),
				UpdatedAt:    r.ProductUpdatedAt.Format(time.RFC3339),
			})
		}
	}

	var enrichErr error
	results = s.rewriteImages(results)
	results, enrichErr = s.enrichStockForDTOs(ctx, results)
	if enrichErr != nil {
		return nil, enrichErr
	}
	return results, nil
}

func (s *catalogService) ValidateProducts(ctx context.Context, uuids []string) (bool, []string, error) {
	if len(uuids) == 0 {
		return true, nil, nil
	}
	parsedUUIDs := make([]uuid.UUID, 0, len(uuids))
	for _, uStr := range uuids {
		u, err := uuid.Parse(uStr)
		if err != nil {
			return false, []string{uStr}, nil
		}
		parsedUUIDs = append(parsedUUIDs, u)
	}

	rows, err := s.repo.GetProductsByUUIDs(ctx, parsedUUIDs)
	if err != nil {
		return false, nil, utils.WrapError(utils.ErrCodeInternal, "failed to validate products", err)
	}

	foundMap := make(map[string]bool, len(rows))
	for _, r := range rows {
		if r.ProductStatus == 1 { // Active only
			foundMap[r.ProductUuid.String()] = true
		}
	}

	var missing []string
	for _, uStr := range uuids {
		if !foundMap[uStr] {
			missing = append(missing, uStr)
		}
	}

	return len(missing) == 0, missing, nil
}

func (s *catalogService) GetAllProducts(
	ctx context.Context,
	searchStr, categoryUUID string,
	minPrice, maxPrice, minRating float64,
	status int32,
	orderBy, sort string,
	page, limit int32,
	deleted bool,
	specs map[string][]string,
) ([]dto.ProductDTO, int32, error) {
	if sort == "" {
		sort = "desc"
	}
	if orderBy == "" {
		orderBy = "product_created_at"
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 10
	}
	offset := (page - 1) * limit

	specParts := make([]string, 0, len(specs))
	for k, vList := range specs {
		if len(vList) > 0 {
			sortedVals := make([]string, len(vList))
			copy(sortedVals, vList)
			slices.Sort(sortedVals)
			specParts = append(specParts, k+"="+strings.Join(sortedVals, ","))
		}
	}
	slices.Sort(specParts)
	specKeyStr := strings.Join(specParts, "&")

	cacheKey := fmt.Sprintf("catalog:products:%s:%s:%.2f:%.2f:%.2f:%d:%s:%s:%d:%d:%t:%s",
		searchStr, categoryUUID, minPrice, maxPrice, minRating, status, orderBy, sort, page, limit, deleted, specKeyStr)

	var cacheData struct {
		Products []dto.ProductDTO `json:"products"`
		Total    int32            `json:"total"`
	}

	if s.cache != nil {
		if err := s.cache.Get(cacheKey, &cacheData); err == nil && cacheData.Products != nil {
			var enrichErr error
			cacheData.Products, enrichErr = s.enrichStockForDTOs(ctx, cacheData.Products)
			if enrichErr != nil {
				return nil, 0, enrichErr
			}
			return cacheData.Products, cacheData.Total, nil
		}
	}

	type fetchResult struct {
		products []dto.ProductDTO
		total    int64
	}

	res, err, _ := s.sf.Do(cacheKey, func() (any, error) {
		rows, err := s.repo.GetAllProducts(ctx, searchStr, categoryUUID, minPrice, maxPrice, minRating, status, orderBy, sort, limit, offset, deleted, specs)
		if err != nil {
			return nil, utils.WrapError(utils.ErrCodeInternal, "failed to get all products", err)
		}

		total, err := s.repo.CountAllProducts(ctx, searchStr, categoryUUID, minPrice, maxPrice, minRating, status, deleted, specs)
		if err != nil {
			return nil, utils.WrapError(utils.ErrCodeInternal, "failed to count products", err)
		}

		dtos := make([]dto.ProductDTO, len(rows))
		for i, r := range rows {
			dtos[i] = dto.MapProductRowToDTO(r)
		}
		dtos = s.rewriteImages(dtos)
		dtos, err = s.enrichStockForDTOs(ctx, dtos)
		if err != nil {
			return nil, err
		}

		// Enrich specifications in batch
		if len(dtos) > 0 {
			productIDs := make([]int32, len(dtos))
			for i, d := range dtos {
				productIDs[i] = d.ID
			}
			if specsMap, sErr := s.repo.GetProductsSpecificationsBatch(ctx, productIDs); sErr == nil {
				for i := range dtos {
					if sp, ok := specsMap[dtos[i].ID]; ok {
						dtos[i].Specifications = sp
					}
				}
			}
		}

		if s.cache != nil {
			cd := struct {
				Products []dto.ProductDTO `json:"products"`
				Total    int32            `json:"total"`
			}{
				Products: dtos,
				Total:    int32(total),
			}
			if err := s.cache.Set(cacheKey, cd, 5*time.Minute); err != nil {
				logger.Log.Warn().Err(err).Msg("Failed to cache catalog products")
			}
		}

		return fetchResult{products: dtos, total: total}, nil
	})

	if err != nil {
		return nil, 0, err
	}

	fr := res.(fetchResult)
	return fr.products, int32(fr.total), nil
}

func (s *catalogService) SearchProducts(
	ctx context.Context,
	q, categoryUUID string,
	minPrice, maxPrice, minRating float64,
	sort string,
	page, limit int32,
) ([]dto.ProductDTO, int64, error) {
	if s.search == nil {
		list, total, err := s.GetAllProducts(ctx, q, categoryUUID, minPrice, maxPrice, minRating, 1, "product_created_at", "desc", page, limit, false, nil)
		if err != nil {
			return nil, 0, err
		}
		return list, int64(total), nil
	}

	var filters []string
	filters = append(filters, "product_status = 1")
	if categoryUUID != "" {
		filters = append(filters, fmt.Sprintf("category_uuid = '%s'", categoryUUID))
	}
	if minPrice > 0 {
		filters = append(filters, fmt.Sprintf("product_price >= %f", minPrice))
	}
	if maxPrice > 0 && maxPrice >= minPrice {
		filters = append(filters, fmt.Sprintf("product_price <= %f", maxPrice))
	}
	if minRating > 0 {
		filters = append(filters, fmt.Sprintf("product_avg_rating >= %f", minRating))
	}

	filterStr := strings.Join(filters, " AND ")

	var sorts []string
	switch sort {
	case "price:asc":
		sorts = append(sorts, "product_price:asc")
	case "price:desc":
		sorts = append(sorts, "product_price:desc")
	case "rating:desc":
		sorts = append(sorts, "product_avg_rating:desc")
	case "rating:asc":
		sorts = append(sorts, "product_avg_rating:asc")
	default:
		sorts = append(sorts, "product_created_at:desc")
	}

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := int64((page - 1) * limit)

	docs, totalHits, err := s.search.SearchDocuments(ctx, q, filterStr, sorts, int64(limit), offset)
	if err != nil {
		logger.Log.Warn().Err(err).Msg("Meilisearch query failed, fallback to postgres")
		list, total, err := s.GetAllProducts(ctx, q, categoryUUID, minPrice, maxPrice, minRating, 1, "product_created_at", "desc", page, limit, false, nil)
		if err != nil {
			return nil, 0, err
		}
		return list, int64(total), nil
	}

	products := make([]dto.ProductDTO, 0, len(docs))
	for _, doc := range docs {
		var createdAtStr string
		if doc.CreatedAt > 0 {
			createdAtStr = time.Unix(doc.CreatedAt, 0).Format(time.RFC3339)
		}
		sku := doc.SKU
		img := utils.PublicMediaPath(s.mediaBase, doc.ImageURL)
		products = append(products, dto.ProductDTO{
			UUID:         doc.ID,
			Name:         doc.Name,
			Slug:         doc.Slug,
			Description:  &doc.Description,
			Price:        doc.Price,
			Stock:        doc.Stock,
			SKU:          &sku,
			CategoryUUID: doc.CategoryUUID,
			CategoryName: doc.CategoryName,
			ImageURL:     &img,
			Status:       "Active",
			CreatedAt:    createdAtStr,
		})
	}

	products, err = s.enrichStockForDTOs(ctx, products)
	if err != nil {
		return nil, 0, err
	}
	return products, totalHits, nil
}

func (s *catalogService) SuggestProducts(ctx context.Context, q string, limit int32) ([]dto.ProductSuggestionDTO, error) {
	return s.SuggestProductsFiltered(ctx, q, "", limit)
}

// SuggestProductsFiltered is the suggestion path with a caller-supplied
// Meilisearch filter.
//
// Hybrid search needs it for two reasons: fusion must not receive hits the
// visitor filtered out, and the suggestion limit is 20 while fusion wants ~50,
// so the internal caller also raises the cap. The filter is ANDed with the
// sellable predicate, never replaces it: a caller must not be able to surface
// archived products by passing its own string.
func (s *catalogService) SuggestProductsFiltered(ctx context.Context, q, filter string, limit int32) ([]dto.ProductSuggestionDTO, error) {
	if limit <= 0 || limit > 200 {
		limit = 8
	}
	filterClause := "product_status = 1"
	if strings.TrimSpace(filter) != "" {
		filterClause += " AND (" + filter + ")"
	}
	if s.search == nil {
		list, _, err := s.GetAllProducts(ctx, q, "", 0, 0, 0, 1, "product_name", "asc", 1, limit, false, nil)
		if err != nil {
			return nil, err
		}
		suggestions := make([]dto.ProductSuggestionDTO, 0, len(list))
		for _, item := range list {
			suggestions = append(suggestions, dto.ProductSuggestionDTO{
				UUID:         item.UUID,
				Name:         item.Name,
				Slug:         item.Slug,
				Price:        item.Price,
				ImageURL:     item.ImageURL,
				CategoryName: item.CategoryName,
			})
		}
		return suggestions, nil
	}

	docs, _, err := s.search.SearchDocuments(ctx, q, filterClause, nil, int64(limit), 0)
	if err != nil || len(docs) == 0 {
		// Meili may miss (broken filter settings, lagging index): fall back to
		// the DB path so suggestions never go blank while search works.
		list, _, dbErr := s.GetAllProducts(ctx, q, "", 0, 0, 0, 1, "product_name", "asc", 1, limit, false, nil)
		if dbErr != nil {
			if err != nil {
				return []dto.ProductSuggestionDTO{}, nil
			}
			return []dto.ProductSuggestionDTO{}, nil
		}
		suggestions := make([]dto.ProductSuggestionDTO, 0, len(list))
		for _, item := range list {
			suggestions = append(suggestions, dto.ProductSuggestionDTO{
				UUID:         item.UUID,
				Name:         item.Name,
				Slug:         item.Slug,
				Price:        item.Price,
				ImageURL:     item.ImageURL,
				CategoryName: item.CategoryName,
			})
		}
		return suggestions, nil
	}

	suggestions := make([]dto.ProductSuggestionDTO, 0, len(docs))
	for _, doc := range docs {
		img := utils.PublicMediaPath(s.mediaBase, doc.ImageURL)
		suggestions = append(suggestions, dto.ProductSuggestionDTO{
			UUID:         doc.ID,
			Name:         doc.Name,
			Slug:         doc.Slug,
			Price:        doc.Price,
			ImageURL:     &img,
			CategoryName: doc.CategoryName,
		})
	}

	return suggestions, nil
}

func (s *catalogService) UpdateProduct(ctx context.Context, input dto.UpdateProductInput) (*dto.ProductDTO, error) {
	u, err := uuid.Parse(input.UUID)
	if err != nil {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "invalid product UUID")
	}
	s.persistImage(&input.ImageURL)

	var catID *int32
	if input.CategoryUUID != nil {
		catUUID, err := uuid.Parse(*input.CategoryUUID)
		if err != nil {
			return nil, utils.NewError(utils.ErrCodeBadRequest, "invalid category UUID")
		}
		category, err := s.repo.GetCategoryByUUID(ctx, catUUID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
				return nil, utils.NewError(utils.ErrCodeNotFound, "category not found")
			}
			return nil, utils.WrapError(utils.ErrCodeInternal, "failed to get category", err)
		}
		catID = &category.CategoryID
	}

	var slug *string
	if input.Name != nil {
		sl, err := generateUniqueSlug(ctx, *input.Name, func(slugCtx context.Context, checkSlug string) error {
			_, err := s.repo.GetProductBySlug(slugCtx, checkSlug)
			return err
		})
		if err != nil {
			return nil, utils.WrapError(utils.ErrCodeInternal, "failed to generate slug", err)
		}
		slug = &sl
	}

	var sku *string
	if input.SKU != nil {
		trimmed := strings.ToUpper(strings.TrimSpace(*input.SKU))
		if trimmed != "" {
			sku = &trimmed
		}
	}

	var pgPrice pgtype.Numeric
	if input.Price != nil {
		pgPrice = utils.FloatToNumeric(*input.Price)
	}

	updated, err := s.repo.UpdateProduct(ctx, catalogsqlc.UpdateProductParams{
		ProductUuid:        u,
		ProductName:        input.Name,
		ProductDescription: input.Description,
		ProductSlug:        slug,
		ProductPrice:       pgPrice,
		ProductSku:         sku,
		ProductCategoryID:  catID,
		ProductImageUrl:    input.ImageURL,
		ProductStatus:      input.Status,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "product not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to update product", err)
	}

	// Enqueue Outbox event & trigger direct search sync
	if prodRow, err := s.repo.GetProductByUUID(ctx, updated.ProductUuid); err == nil {
		doc := mapProductRowToSearchDoc(s.cleanRow(prodRow))
		_, _ = s.repo.InsertOutboxEvent(ctx, "product", updated.ProductUuid.String(), "PRODUCT_UPSERT", doc)
	} else {
		_, _ = s.repo.InsertOutboxEvent(ctx, "product", updated.ProductUuid.String(), "PRODUCT_UPSERT", updated)
	}
	go s.syncProductToSearch(context.Background(), updated.ProductUuid)
	// A rename or description edit changes the embedded text, so the vector has
	// to be rebuilt or "similar products" keeps matching the old name.
	go s.reembed.Embed(context.Background(), updated.ProductUuid.String())

	// Stock is set absolutely (target_quantity) inside the inventory
	// transaction, so there is no read-then-write window and retrying the same
	// update is naturally idempotent.
	if s.inventoryClient != nil && input.Stock != nil {
		target := *input.Stock
		note := fmt.Sprintf("Admin set stock to %d", target)
		if _, err := s.inventoryClient.AdjustStock(ctx, inventorycontract.AdjustStockInput{
			ProductUUID:    updated.ProductUuid.String(),
			ProductID:      updated.ProductID,
			TargetQuantity: &target,
			ChangeType:     "MANUAL_ADJUSTMENT",
			Note:           &note,
		}); err != nil {
			return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "failed to set stock in inventory service", err)
		}
	}

	s.invalidateProductCaches()

	if input.Specifications != nil {
		_ = s.repo.UpdateProductSpecifications(ctx, updated.ProductUuid, input.Specifications)
	}

	res := dto.MapUpdateProductRowToDTO(updated)
	if input.Specifications != nil {
		res.Specifications = input.Specifications
	} else if specs, err := s.repo.GetProductSpecifications(ctx, updated.ProductUuid); err == nil {
		res.Specifications = specs
	}
	s.rewriteImage(&res)
	if input.Stock != nil {
		res.Stock = max(*input.Stock, 0)
	} else if err := s.enrichStockForDTO(ctx, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (s *catalogService) SoftDeleteProduct(ctx context.Context, u uuid.UUID) (*dto.ProductDTO, error) {
	prod, err := s.repo.SoftDeleteProduct(ctx, u)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "product not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to delete product", err)
	}

	_, _ = s.repo.InsertOutboxEvent(ctx, "product", u.String(), "PRODUCT_DELETE", map[string]string{"id": u.String()})
	go s.deleteProductFromSearch(context.Background(), u)

	s.invalidateProductCaches()

	res := dto.ProductDTO{
		ID:        prod.ProductID,
		UUID:      prod.ProductUuid.String(),
		Name:      prod.ProductName,
		Slug:      prod.ProductSlug,
		Price:     utils.NumericToFloat(prod.ProductPrice),
		Stock:     0,
		Status:    "Inactive",
		CreatedAt: prod.ProductCreatedAt.Format(time.RFC3339),
		UpdatedAt: prod.ProductUpdatedAt.Format(time.RFC3339),
	}
	return &res, nil
}

func (s *catalogService) RestoreProduct(ctx context.Context, u uuid.UUID) (*dto.ProductDTO, error) {
	prod, err := s.repo.RestoreProduct(ctx, u)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "product not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to restore product", err)
	}

	if prodRow, err := s.repo.GetProductByUUID(ctx, u); err == nil {
		doc := mapProductRowToSearchDoc(s.cleanRow(prodRow))
		_, _ = s.repo.InsertOutboxEvent(ctx, "product", u.String(), "PRODUCT_UPSERT", doc)
	} else {
		_, _ = s.repo.InsertOutboxEvent(ctx, "product", u.String(), "PRODUCT_UPSERT", prod)
	}
	go s.syncProductToSearch(context.Background(), u)

	s.invalidateProductCaches()

	res := dto.ProductDTO{
		ID:        prod.ProductID,
		UUID:      prod.ProductUuid.String(),
		Name:      prod.ProductName,
		Slug:      prod.ProductSlug,
		Price:     utils.NumericToFloat(prod.ProductPrice),
		Stock:     0,
		Status:    "Active",
		CreatedAt: prod.ProductCreatedAt.Format(time.RFC3339),
		UpdatedAt: prod.ProductUpdatedAt.Format(time.RFC3339),
	}
	return &res, nil
}

func (s *catalogService) TrashProduct(ctx context.Context, u uuid.UUID) error {
	_, err := s.repo.TrashProduct(ctx, u)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
			return utils.NewError(utils.ErrCodeNotFound, "product not found")
		}
		return utils.WrapError(utils.ErrCodeInternal, "failed to trash product", err)
	}

	_, _ = s.repo.InsertOutboxEvent(ctx, "product", u.String(), "PRODUCT_DELETE", map[string]string{"id": u.String()})
	go s.deleteProductFromSearch(context.Background(), u)

	s.invalidateProductCaches()

	return nil
}

func parseCSVAttributes(raw string) map[string]string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var m map[string]string
	if strings.HasPrefix(raw, "{") && strings.HasSuffix(raw, "}") {
		if err := json.Unmarshal([]byte(raw), &m); err == nil && len(m) > 0 {
			return m
		}
	}
	m = make(map[string]string)
	pairs := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ';' || r == '|'
	})
	if len(pairs) == 1 && !strings.ContainsAny(raw, ";|") && strings.Contains(raw, ",") {
		pairs = strings.Split(raw, ",")
	}
	for _, p := range pairs {
		parts := strings.FieldsFunc(p, func(r rune) bool {
			return r == ':' || r == '='
		})
		if len(parts) == 2 {
			k := strings.TrimSpace(parts[0])
			v := strings.TrimSpace(parts[1])
			if k != "" && v != "" {
				m[k] = v
			}
		}
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

func (s *catalogService) ImportProductsCSV(ctx context.Context, file io.Reader) (*dto.ProductCSVImportResponse, error) {
	rawBytes, err := io.ReadAll(file)
	if err != nil {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "Failed to read CSV file")
	}

	var utf8Reader io.Reader
	if utf8.Valid(rawBytes) {
		utf8Reader = bytes.NewReader(rawBytes)
	} else {
		decoded1258, err1258 := charmap.Windows1258.NewDecoder().Bytes(rawBytes)
		if err1258 == nil && utf8.Valid(decoded1258) {
			utf8Reader = bytes.NewReader(decoded1258)
		} else {
			decoded1252, err1252 := charmap.Windows1252.NewDecoder().Bytes(rawBytes)
			if err1252 == nil && utf8.Valid(decoded1252) {
				utf8Reader = bytes.NewReader(decoded1252)
			} else {
				return nil, utils.NewError(utils.ErrCodeBadRequest, "File encoding is not valid UTF-8")
			}
		}
	}

	reader := csv.NewReader(utf8Reader)
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	headers, err := reader.Read()
	if err != nil {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "Empty or invalid CSV file")
	}

	headerMap := make(map[string]int)
	for i, h := range headers {
		headerMap[strings.ToLower(strings.TrimSpace(h))] = i
	}

	getCol := func(record []string, colName string) string {
		if idx, ok := headerMap[colName]; ok && idx < len(record) {
			return strings.TrimSpace(record[idx])
		}
		return ""
	}

	expected := []string{"name", "price", "description", "imageUrl", "category_id", "stock", "sku"}
	if len(headers) < len(expected) && len(headerMap) < 3 {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "Missing columns in CSV header")
	}

	successCount := 0
	var csvErrors []dto.CSVRowError
	lineNum := 1

	var currentProductUUID *uuid.UUID
	var currentProductName string
	var currentProductPrice float64
	var currentProductImg string

	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		lineNum++
		if err != nil {
			csvErrors = append(csvErrors, dto.CSVRowError{
				Row:    lineNum,
				Field:  "row",
				Reason: "Malformed CSV line: " + err.Error(),
			})
			continue
		}

		if len(record) < len(expected) && len(record) < 3 {
			csvErrors = append(csvErrors, dto.CSVRowError{
				Row:    lineNum,
				Field:  "columns",
				Reason: "Not enough columns",
			})
			continue
		}

		var name, priceStr, desc, img, catIDStr, stockStr, skuStr string
		if _, ok := headerMap["name"]; ok {
			name = getCol(record, "name")
			priceStr = getCol(record, "price")
			desc = getCol(record, "description")
			img = getCol(record, "imageurl")
			if img == "" {
				img = getCol(record, "image_url")
			}
			catIDStr = getCol(record, "category_id")
			stockStr = getCol(record, "stock")
			skuStr = getCol(record, "sku")
		} else if len(record) >= 7 {
			name = strings.TrimSpace(record[0])
			priceStr = strings.TrimSpace(record[1])
			desc = strings.TrimSpace(record[2])
			img = strings.TrimSpace(record[3])
			catIDStr = strings.TrimSpace(record[4])
			stockStr = strings.TrimSpace(record[5])
			skuStr = strings.TrimSpace(record[6])
		}

		vTitle := getCol(record, "variant_title")
		if vTitle == "" {
			vTitle = getCol(record, "variant_name")
		}
		vSKU := getCol(record, "variant_sku")
		vPriceStr := getCol(record, "variant_price")
		vAttrsStr := getCol(record, "variant_attributes")
		vImg := getCol(record, "variant_image")
		if vImg == "" {
			vImg = getCol(record, "variant_image_url")
		}

		// Child variant row under previous product (name is empty or matches current product)
		isChildVariantRow := (name == "" || (currentProductName != "" && strings.EqualFold(name, currentProductName))) &&
			(vSKU != "" || vTitle != "") && currentProductUUID != nil

		if isChildVariantRow {
			vPrice := currentProductPrice
			if vPriceStr != "" {
				if parsedPrice, err := strconv.ParseFloat(vPriceStr, 64); err == nil && parsedPrice > 0 {
					vPrice = parsedPrice
				}
			}
			if vTitle == "" {
				vTitle = vSKU
			}
			if vSKU == "" {
				vSKU = fmt.Sprintf("%s-%s", currentProductName, vTitle)
			}
			var vImgPtr *string
			if vImg != "" {
				vImgPtr = &vImg
			} else if currentProductImg != "" {
				vImgPtr = &currentProductImg
			}
			attrs := parseCSVAttributes(vAttrsStr)

			_, vErr := s.CreateVariant(ctx, *currentProductUUID, dto.CreateVariantInput{
				SKU:        strings.ToUpper(vSKU),
				Title:      vTitle,
				Price:      vPrice,
				ImageURL:   vImgPtr,
				Attributes: attrs,
				Status:     1,
			})
			if vErr != nil {
				csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "variant", Reason: vErr.Error()})
			}
			continue
		}

		if name == "" {
			csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "name", Reason: "Name cannot be empty"})
			continue
		}
		price, err := strconv.ParseFloat(priceStr, 64)
		if err != nil || price <= 0 {
			csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "price", Reason: "Invalid price"})
			continue
		}
		catID, err := strconv.Atoi(catIDStr)
		if err != nil || catID <= 0 {
			csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "category_id", Reason: "Invalid category ID"})
			continue
		}
		stock, err := strconv.Atoi(stockStr)
		if err != nil || stock < 0 {
			csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "stock", Reason: "Invalid stock"})
			continue
		}

		slug, err := generateUniqueSlug(ctx, name, func(slugCtx context.Context, sl string) error {
			_, err := s.repo.GetProductBySlug(slugCtx, sl)
			return err
		})
		if err != nil {
			slug = strings.ToLower(strings.ReplaceAll(name, " ", "-")) + "-" + uuid.New().String()[:8]
		}

		var descPtr, imgPtr, skuPtr *string
		if desc != "" {
			descPtr = &desc
		}
		if img != "" {
			imgPtr = &img
		}
		if skuStr != "" {
			skuUpper := strings.ToUpper(skuStr)
			skuPtr = &skuUpper
		}

		created, err := s.repo.CreateProduct(ctx, catalogsqlc.CreateProductParams{
			ProductName:        name,
			ProductSlug:        slug,
			ProductDescription: descPtr,
			ProductPrice:       utils.FloatToNumeric(price),
			ProductSku:         skuPtr,
			ProductCategoryID:  int32(catID),
			ProductImageUrl:    imgPtr,
			ProductStatus:      1,
		})
		if err != nil {
			csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "database", Reason: err.Error()})
			continue
		}

		currentProductUUID = &created.ProductUuid
		currentProductName = name
		currentProductPrice = price
		currentProductImg = img

		if prodRow, err := s.repo.GetProductByUUID(ctx, created.ProductUuid); err == nil {
			doc := mapProductRowToSearchDoc(s.cleanRow(prodRow))
			if _, err := s.repo.InsertOutboxEvent(ctx, "product", created.ProductUuid.String(), "PRODUCT_UPSERT", doc); err != nil {
				compensationErr := s.compensateProductCreation(ctx, created.ProductUuid, err)
				csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "outbox", Reason: compensationErr.Error()})
				continue
			}
		} else {
			if _, err := s.repo.InsertOutboxEvent(ctx, "product", created.ProductUuid.String(), "PRODUCT_UPSERT", created); err != nil {
				compensationErr := s.compensateProductCreation(ctx, created.ProductUuid, err)
				csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "outbox", Reason: compensationErr.Error()})
				continue
			}
		}
		go s.syncProductToSearch(context.Background(), created.ProductUuid)
		if err := s.initStock(ctx, created.ProductUuid.String(), created.ProductID, int32(stock)); err != nil {
			// Keep the product and retry via the outbox unless even queuing fails.
			if queueErr := s.queueInitialStock(ctx, created.ProductUuid.String(), created.ProductID, int32(stock)); queueErr != nil {
				compensationErr := s.compensateProductCreation(ctx, created.ProductUuid, errors.Join(err, queueErr))
				csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "stock", Reason: compensationErr.Error()})
				continue
			}
			csvErrors = append(csvErrors, dto.CSVRowError{Row: lineNum, Field: "stock", Reason: "stock initialization queued for retry: " + err.Error()})
			continue
		}

		// If this parent product row also defines an inline first variant
		if vSKU != "" || vTitle != "" {
			vPrice := price
			if vPriceStr != "" {
				if parsedPrice, err := strconv.ParseFloat(vPriceStr, 64); err == nil && parsedPrice > 0 {
					vPrice = parsedPrice
				}
			}
			if vTitle == "" {
				vTitle = vSKU
			}
			if vSKU == "" {
				vSKU = fmt.Sprintf("%s-%s", name, vTitle)
			}
			var vImgPtr *string
			if vImg != "" {
				vImgPtr = &vImg
			} else if img != "" {
				vImgPtr = &img
			}
			attrs := parseCSVAttributes(vAttrsStr)

			_, _ = s.CreateVariant(ctx, created.ProductUuid, dto.CreateVariantInput{
				SKU:        strings.ToUpper(vSKU),
				Title:      vTitle,
				Price:      vPrice,
				ImageURL:   vImgPtr,
				Attributes: attrs,
				Status:     1,
			})
		}

		successCount++
	}

	s.invalidateProductCaches()

	return &dto.ProductCSVImportResponse{
		SuccessCount: successCount,
		ErrorCount:   len(csvErrors),
		Errors:       csvErrors,
	}, nil
}

func generateUniqueSlug(ctx context.Context, name string, existsCheck func(ctx context.Context, slug string) error) (string, error) {
	baseSlug := utils.Slugify(name)
	slug := baseSlug
	counter := 1
	for {
		err := existsCheck(ctx, slug)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) || errors.Is(err, pgx.ErrNoRows) {
				return slug, nil
			}
			return "", err
		}
		slug = fmt.Sprintf("%s-%d", baseSlug, counter)
		counter++
	}
}

func mapProductRowToSearchDoc(product catalogsqlc.GetProductByUUIDRow) search.ProductDocument {
	img := ""
	if product.ProductImageUrl != nil {
		img = *product.ProductImageUrl
	}
	desc := ""
	if product.ProductDescription != nil {
		desc = *product.ProductDescription
	}
	sku := ""
	if product.ProductSku != nil {
		sku = *product.ProductSku
	}
	return search.ProductDocument{
		ID:           product.ProductUuid.String(),
		ProductID:    product.ProductID,
		Name:         product.ProductName,
		Slug:         product.ProductSlug,
		Description:  desc,
		Price:        utils.NumericToFloat(product.ProductPrice),
		Stock:        0,
		SKU:          sku,
		CategoryUUID: product.CategoryUuid.String(),
		CategoryName: product.CategoryName,
		ImageURL:     img,
		Status:       product.ProductStatus,
		CreatedAt:    product.ProductCreatedAt.Unix(),
	}
}

// reembedClient fires the recommendations service's publish hook after a
// product is created or updated.
//
// The vector used to be produced only by the recommendation service's boot
// backfill, so anything published in between stayed invisible to every vector
// shelf until a restart. This is the publish-path half of that fix; the outbox
// below is the durable retry, in case the call is lost.
//
// A nil client is a deployment without the recommendation service: publishing
// still succeeds, there is simply no shelf to feed.
type reembedClient struct {
	baseURL string
	token   string
	http    *http.Client
}

func newReembedClient(baseURL string) *reembedClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return nil
	}
	return &reembedClient{
		baseURL: baseURL,
		token:   os.Getenv("INTERNAL_API_TOKEN"),
		// Short: this runs in a goroutine and must not pin a connection for a
		// minute if the embedder is cold.
		http: &http.Client{Timeout: 20 * time.Second},
	}
}

func (c *reembedClient) Embed(ctx context.Context, productUUID string) {
	if c == nil {
		return
	}
	url := c.baseURL + "/internal/embeddings/" + productUUID
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		logger.Log.Warn().Err(err).Str("product_uuid", productUUID).Msg("Recommendations embed: bad request")
		return
	}
	if c.token != "" {
		req.Header.Set("X-Internal-Token", c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		logger.Log.Warn().Err(err).Str("product_uuid", productUUID).Msg("Recommendations embed: unreachable")
		return
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		logger.Log.Warn().Int("status", resp.StatusCode).Str("product_uuid", productUUID).Msg("Recommendations embed rejected")
	}
}

func (s *catalogService) syncProductToSearch(ctx context.Context, u uuid.UUID) {
	if s.search == nil {
		return
	}
	prod, err := s.repo.GetProductByUUID(ctx, u)
	if err != nil {
		return
	}
	doc := mapProductRowToSearchDoc(s.cleanRow(prod))
	_, _ = s.search.IndexProducts(ctx, []search.ProductDocument{doc})
}

func (s *catalogService) deleteProductFromSearch(ctx context.Context, u uuid.UUID) {
	if s.search == nil {
		return
	}
	_, _ = s.search.DeleteProduct(ctx, u.String())
}

type initialStockEvent struct {
	EventID     int64  `json:"-"`
	ProductUUID string `json:"product_uuid"`
	ProductID   int32  `json:"product_id"`
	Quantity    int32  `json:"quantity"`
}

func (s *catalogService) ProcessOutboxBatch(ctx context.Context) (int, error) {
	events, err := s.repo.GetPendingOutboxEvents(ctx, 50)
	if err != nil {
		return 0, err
	}
	if len(events) == 0 {
		return 0, nil
	}

	upsertDocs := make([]search.ProductDocument, 0, len(events))
	deleteIDs := make([]string, 0)
	stockInits := make([]initialStockEvent, 0)
	processedIDs := make([]int64, 0, len(events))

	for _, ev := range events {
		switch ev.EventType {
		case "PRODUCT_UPSERT":
			if s.search == nil {
				// No search deployment: leave the event PENDING instead of
				// dropping it.
				continue
			}
			var doc search.ProductDocument
			if err := json.Unmarshal(ev.Payload, &doc); err == nil && doc.ID != "" && doc.Name != "" {
				// Events enqueued before the image fix carry the storage origin.
				doc.ImageURL = utils.PublicMediaPath(s.mediaBase, doc.ImageURL)
				upsertDocs = append(upsertDocs, doc)
			} else {
				if u, parseErr := uuid.Parse(ev.AggregateID); parseErr == nil {
					if prod, getErr := s.repo.GetProductByUUID(ctx, u); getErr == nil {
						upsertDocs = append(upsertDocs, mapProductRowToSearchDoc(s.cleanRow(prod)))
					}
				}
			}
			processedIDs = append(processedIDs, ev.EventID)

		case "PRODUCT_DELETE":
			if s.search == nil {
				continue
			}
			deleteIDs = append(deleteIDs, ev.AggregateID)
			processedIDs = append(processedIDs, ev.EventID)

		case "INITIAL_STOCK_SET":
			var evPayload initialStockEvent
			if err := json.Unmarshal(ev.Payload, &evPayload); err == nil && evPayload.ProductUUID != "" {
				evPayload.EventID = ev.EventID
				stockInits = append(stockInits, evPayload)
			} else {
				// Poison payload: mark processed so it cannot loop forever.
				logger.Log.Error().Str("aggregate_id", ev.AggregateID).Msg("Catalog outbox: unparsable INITIAL_STOCK_SET payload, dropping")
				processedIDs = append(processedIDs, ev.EventID)
			}

		default:
			processedIDs = append(processedIDs, ev.EventID)
		}
	}

	// Stock initialization runs independently of the search client so a
	// Meilisearch outage cannot block inventory recovery.
	for _, p := range stockInits {
		if err := s.initStock(ctx, p.ProductUUID, p.ProductID, p.Quantity); err != nil {
			// Leave the event PENDING; the next tick retries it.
			logger.Log.Warn().Err(err).Str("product_uuid", p.ProductUUID).Msg("Catalog outbox: initial stock retry failed")
			continue
		}
		processedIDs = append(processedIDs, p.EventID)
	}

	if len(upsertDocs) > 0 && s.search != nil {
		if _, err := s.search.IndexProducts(ctx, upsertDocs); err != nil {
			logger.Log.Error().Err(err).Int("count", len(upsertDocs)).Msg("Catalog outbox: failed to index products")
			return 0, err
		}
	}

	for _, id := range deleteIDs {
		// Without a search client (a deployment without Meilisearch) there is
		// nothing to delete, so the event must stay PENDING rather than be
		// dropped, exactly as the upsert branch does.
		if s.search == nil {
			continue
		}
		if _, err := s.search.DeleteProduct(ctx, id); err != nil {
			logger.Log.Warn().Err(err).Str("id", id).Msg("Catalog outbox: failed to delete product from search")
		}
	}

	for _, id := range processedIDs {
		// Marking must not be silent: an error here leaves the row PENDING, so
		// the next tick re-indexes it. Logging it is what makes that visible
		// instead of showing up later as documents missing from the index.
		if err := s.repo.MarkOutboxEventProcessed(ctx, id); err != nil {
			logger.Log.Warn().Err(err).Int64("event_id", id).Msg("Catalog outbox: failed to mark event processed")
		}
	}

	return len(processedIDs), nil
}

func (s *catalogService) StartOutboxWorker(ctx context.Context) {
	// The worker no longer depends on Meilisearch: it also retries initial
	// stock initialization, which must run even in a search-less deployment.
	logger.Log.Info().Msg("Starting Catalog outbox worker...")
	ticker := time.NewTicker(2 * time.Second)
	go func() {
		defer ticker.Stop()
		// The body below is synchronous, so a tick that arrives while the last
		// batch is still running is dropped rather than started in parallel.
		// Without that, a bulk enqueue (5000 rows) has its ticks overlap: each
		// tick re-reads a batch whose rows are not yet marked, the same rows are
		// indexed twice, and documents fall through. That is how 329 of 5000
		// products ended up missing from the index with every event PROCESSED.
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := s.ProcessOutboxBatch(ctx); err != nil {
					// Keep running: a transient Meilisearch or DB error is retried
					// on the next tick, and the unprocessed rows are still PENDING.
					logger.Log.Warn().Err(err).Msg("Catalog outbox: batch failed, retrying next tick")
				}
			}
		}
	}()
}
