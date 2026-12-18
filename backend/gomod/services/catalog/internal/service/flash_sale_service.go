package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"goshop/contracts/events"
	catalogsqlc "goshop/services/catalog/internal/db/sqlc"
	catalogdto "goshop/services/catalog/internal/dto"
	inventorycontract "goshop/services/inventory/contract"
	fskeys "goshop/shared/pkg/flashsale"
	"goshop/shared/pkg/logger"
	"goshop/shared/pkg/utils"
)

// FlashSaleRedis abstracts the Redis commands required by FlashSaleService.
// Satisfied by *redis.Client.
type FlashSaleRedis interface {
	HSet(ctx context.Context, key string, values ...any) *redis.IntCmd
	HGet(ctx context.Context, key, field string) *redis.StringCmd
	Set(ctx context.Context, key string, value any, expiration time.Duration) *redis.StatusCmd
	Get(ctx context.Context, key string) *redis.StringCmd
	Del(ctx context.Context, keys ...string) *redis.IntCmd
	Scan(ctx context.Context, cursor uint64, match string, count int64) *redis.ScanCmd
}

// FlashSaleService manages flash-sale campaigns, Redis warm/resync/purge,
// lifecycle ticking, and idempotent sold_count ledger synchronization.
type FlashSaleService interface {
	GetActiveFlashSale(ctx context.Context) (*catalogdto.ActiveFlashSaleDTO, error)
	ListFlashSales(ctx context.Context, query catalogdto.ListFlashSalesQuery) ([]catalogdto.FlashSaleDTO, int64, error)
	CreateFlashSale(ctx context.Context, input catalogdto.CreateFlashSaleInput) (*catalogdto.FlashSaleDTO, error)
	UpdateFlashSale(ctx context.Context, saleUUID uuid.UUID, input catalogdto.UpdateFlashSaleInput) (*catalogdto.FlashSaleDTO, error)
	ResyncFlashSaleRedis(ctx context.Context, saleUUID uuid.UUID) (*catalogdto.FlashSaleDTO, error)
	DeleteFlashSale(ctx context.Context, saleUUID uuid.UUID) error
	ApplyOrderCreated(ctx context.Context, evt events.OrderCreatedEvent) error
	ApplyOrderCancelled(ctx context.Context, evt events.OrderCancelledEvent) error
	RunLifecycleTick(ctx context.Context) error
	StartTicker(ctx context.Context)
}

type flashSaleService struct {
	querier         catalogsqlc.Querier
	dbPool          *pgxpool.Pool
	inventoryClient inventorycontract.InventoryClient
	rdb             FlashSaleRedis
	nowFn           func() time.Time
}

func NewFlashSaleService(
	querier catalogsqlc.Querier,
	dbPool *pgxpool.Pool,
	inventoryClient inventorycontract.InventoryClient,
	rdb FlashSaleRedis,
) FlashSaleService {
	return &flashSaleService{
		querier:         querier,
		dbPool:          dbPool,
		inventoryClient: inventoryClient,
		rdb:             rdb,
		nowFn:           func() time.Time { return time.Now().UTC() },
	}
}

func (s *flashSaleService) withTx(ctx context.Context, fn func(q catalogsqlc.Querier) error) error {
	if s.dbPool == nil {
		return fn(s.querier)
	}
	tx, err := s.dbPool.Begin(ctx)
	if err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "Failed to begin transaction", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()
	if err := fn(catalogsqlc.New(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "Failed to commit transaction", err)
	}
	return nil
}

func (s *flashSaleService) GetActiveFlashSale(ctx context.Context) (*catalogdto.ActiveFlashSaleDTO, error) {
	sale, err := s.querier.GetActiveFlashSale(ctx)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to load active flash sale", err)
	}

	items, err := s.querier.ListFlashSaleItemsBySaleID(ctx, sale.ID)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to load flash sale items", err)
	}

	enriched, err := s.enrichFlashSaleItems(ctx, sale.Uuid.String(), items)
	if err != nil {
		return nil, err
	}

	return &catalogdto.ActiveFlashSaleDTO{
		UUID:       sale.Uuid.String(),
		Title:      sale.Title,
		StartsAt:   sale.StartsAt.UTC(),
		EndsAt:     sale.EndsAt.UTC(),
		ServerTime: s.nowFn(),
		Items:      enriched,
	}, nil
}

func (s *flashSaleService) ListFlashSales(ctx context.Context, query catalogdto.ListFlashSalesQuery) ([]catalogdto.FlashSaleDTO, int64, error) {
	page := query.Page
	if page <= 0 {
		page = 1
	}
	limit := query.Limit
	if limit <= 0 {
		limit = 20
	}
	offset := (page - 1) * limit

	total, err := s.querier.CountFlashSales(ctx, query.Status)
	if err != nil {
		return nil, 0, utils.WrapError(utils.ErrCodeInternal, "Failed to count flash sales", err)
	}
	sales, err := s.querier.ListFlashSales(ctx, catalogsqlc.ListFlashSalesParams{
		Status: query.Status,
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		return nil, 0, utils.WrapError(utils.ErrCodeInternal, "Failed to list flash sales", err)
	}

	out := make([]catalogdto.FlashSaleDTO, 0, len(sales))
	for _, sale := range sales {
		items, itemErr := s.querier.ListFlashSaleItemsBySaleID(ctx, sale.ID)
		if itemErr != nil {
			return nil, 0, utils.WrapError(utils.ErrCodeInternal, "Failed to load flash sale items", itemErr)
		}
		enriched, enrichErr := s.enrichFlashSaleItems(ctx, sale.Uuid.String(), items)
		if enrichErr != nil {
			return nil, 0, enrichErr
		}
		out = append(out, mapFlashSaleDTO(sale, enriched))
	}
	return out, total, nil
}

func (s *flashSaleService) CreateFlashSale(ctx context.Context, input catalogdto.CreateFlashSaleInput) (*catalogdto.FlashSaleDTO, error) {
	startsAt := input.StartsAt.UTC()
	endsAt := input.EndsAt.UTC()
	if !endsAt.After(startsAt) {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "ends_at must be after starts_at")
	}

	validatedItems, err := s.validateCampaignItems(ctx, 0, startsAt, endsAt, input.Items)
	if err != nil {
		return nil, err
	}

	now := s.nowFn()
	status := catalogsqlc.FlashSaleStatusScheduled
	if !startsAt.After(now) && endsAt.After(now) {
		status = catalogsqlc.FlashSaleStatusActive
	}

	var createdSale catalogsqlc.FlashSale
	createdItems := make([]catalogsqlc.FlashSaleItem, 0, len(validatedItems))

	err = s.withTx(ctx, func(q catalogsqlc.Querier) error {
		var txErr error
		createdSale, txErr = q.CreateFlashSale(ctx, catalogsqlc.CreateFlashSaleParams{
			Title:    strings.TrimSpace(input.Title),
			StartsAt: startsAt,
			EndsAt:   endsAt,
			Status:   status,
		})
		if txErr != nil {
			return utils.WrapError(utils.ErrCodeInternal, "Failed to create flash sale", txErr)
		}

		for _, it := range validatedItems {
			row, itemErr := q.CreateFlashSaleItem(ctx, catalogsqlc.CreateFlashSaleItemParams{
				FlashSaleID:  createdSale.ID,
				ProductUuid:  it.productUUID,
				VariantUuid:  it.variantUUID,
				SalePrice:    utils.FloatToNumeric(it.salePrice),
				Quota:        it.quota,
				PerUserLimit: it.perUserLimit,
			})
			if itemErr != nil {
				return utils.WrapError(utils.ErrCodeInternal, "Failed to create flash sale item", itemErr)
			}
			createdItems = append(createdItems, row)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if err := s.warmCampaignRedis(ctx, createdSale, createdItems, nil); err != nil {
		return nil, err
	}

	enriched, err := s.enrichFlashSaleItems(ctx, createdSale.Uuid.String(), createdItems)
	if err != nil {
		return nil, err
	}
	dto := mapFlashSaleDTO(createdSale, enriched)
	return &dto, nil
}

func (s *flashSaleService) UpdateFlashSale(ctx context.Context, saleUUID uuid.UUID, input catalogdto.UpdateFlashSaleInput) (*catalogdto.FlashSaleDTO, error) {
	existing, err := s.querier.GetFlashSaleByUUID(ctx, saleUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "Flash sale not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to load flash sale", err)
	}

	existingItems, err := s.querier.ListFlashSaleItemsBySaleID(ctx, existing.ID)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to load flash sale items", err)
	}

	// Cancel is allowed anytime except when already ended.
	if input.Action != nil && strings.EqualFold(strings.TrimSpace(*input.Action), "cancel") {
		if existing.Status == catalogsqlc.FlashSaleStatusEnded {
			return nil, utils.NewError(utils.ErrCodeConflict, "Cannot cancel an ended flash sale")
		}
		updated := existing
		if existing.Status != catalogsqlc.FlashSaleStatusCancelled {
			updated, err = s.querier.UpdateFlashSaleStatus(ctx, catalogsqlc.UpdateFlashSaleStatusParams{
				Uuid:   saleUUID,
				Status: catalogsqlc.FlashSaleStatusCancelled,
			})
			if err != nil {
				return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to cancel flash sale", err)
			}
		}
		// Purge only fs:item keys owned by this campaign; keep fs:stock, fs:user, fs:resv so pending orders release cleanly.
		s.purgeItemMetaKeys(ctx, updated.Uuid.String(), existingItems)

		enriched, enrichErr := s.enrichFlashSaleItems(ctx, updated.Uuid.String(), existingItems)
		if enrichErr != nil {
			return nil, enrichErr
		}
		dto := mapFlashSaleDTO(updated, enriched)
		return &dto, nil
	}

	if existing.Status != catalogsqlc.FlashSaleStatusScheduled {
		return nil, utils.NewError(utils.ErrCodeConflict, "Only scheduled flash sales can be edited")
	}

	title := existing.Title
	if input.Title != nil && strings.TrimSpace(*input.Title) != "" {
		title = strings.TrimSpace(*input.Title)
	}
	startsAt := existing.StartsAt.UTC()
	if input.StartsAt != nil {
		startsAt = input.StartsAt.UTC()
	}
	endsAt := existing.EndsAt.UTC()
	if input.EndsAt != nil {
		endsAt = input.EndsAt.UTC()
	}
	if !endsAt.After(startsAt) {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "ends_at must be after starts_at")
	}

	var validatedItems []validatedFlashSaleItem
	if input.Items != nil {
		validatedItems, err = s.validateCampaignItems(ctx, existing.ID, startsAt, endsAt, *input.Items)
		if err != nil {
			return nil, err
		}
	} else {
		// Re-check overlap for the updated window using existing items.
		rawInputs := make([]catalogdto.FlashSaleItemInput, len(existingItems))
		for i, it := range existingItems {
			var vStr *string
			if it.VariantUuid != nil {
				s := it.VariantUuid.String()
				vStr = &s
			}
			rawInputs[i] = catalogdto.FlashSaleItemInput{
				ProductUUID:  it.ProductUuid.String(),
				VariantUUID:  vStr,
				SalePrice:    utils.NumericToFloat(it.SalePrice),
				Quota:        it.Quota,
				PerUserLimit: it.PerUserLimit,
			}
		}
		validatedItems, err = s.validateCampaignItems(ctx, existing.ID, startsAt, endsAt, rawInputs)
		if err != nil {
			return nil, err
		}
	}

	var updatedSale catalogsqlc.FlashSale
	finalItems := existingItems

	err = s.withTx(ctx, func(q catalogsqlc.Querier) error {
		var txErr error
		updatedSale, txErr = q.UpdateFlashSale(ctx, catalogsqlc.UpdateFlashSaleParams{
			Uuid:     saleUUID,
			Title:    title,
			StartsAt: startsAt,
			EndsAt:   endsAt,
		})
		if txErr != nil {
			if errors.Is(txErr, pgx.ErrNoRows) {
				return utils.NewError(utils.ErrCodeConflict, "Flash sale is no longer in scheduled status")
			}
			return utils.WrapError(utils.ErrCodeInternal, "Failed to update flash sale", txErr)
		}

		if input.Items != nil {
			if delErr := q.DeleteFlashSaleItemsBySaleID(ctx, updatedSale.ID); delErr != nil {
				return utils.WrapError(utils.ErrCodeInternal, "Failed to replace flash sale items", delErr)
			}
			finalItems = make([]catalogsqlc.FlashSaleItem, 0, len(validatedItems))
			for _, it := range validatedItems {
				row, itemErr := q.CreateFlashSaleItem(ctx, catalogsqlc.CreateFlashSaleItemParams{
					FlashSaleID:  updatedSale.ID,
					ProductUuid:  it.productUUID,
					VariantUuid:  it.variantUUID,
					SalePrice:    utils.FloatToNumeric(it.salePrice),
					Quota:        it.quota,
					PerUserLimit: it.perUserLimit,
				})
				if itemErr != nil {
					return utils.WrapError(utils.ErrCodeInternal, "Failed to create updated flash sale item", itemErr)
				}
				finalItems = append(finalItems, row)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if input.Items != nil {
		s.purgeItemMetaKeys(ctx, existing.Uuid.String(), existingItems)
		s.purgeStockKeys(ctx, existing.Uuid.String(), existingItems)
	}
	if err := s.warmCampaignRedis(ctx, updatedSale, finalItems, nil); err != nil {
		return nil, err
	}

	enriched, err := s.enrichFlashSaleItems(ctx, updatedSale.Uuid.String(), finalItems)
	if err != nil {
		return nil, err
	}
	dto := mapFlashSaleDTO(updatedSale, enriched)
	return &dto, nil
}

func (s *flashSaleService) ResyncFlashSaleRedis(ctx context.Context, saleUUID uuid.UUID) (*catalogdto.FlashSaleDTO, error) {
	sale, err := s.querier.GetFlashSaleByUUID(ctx, saleUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, utils.NewError(utils.ErrCodeNotFound, "Flash sale not found")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to load flash sale", err)
	}
	if sale.Status == catalogsqlc.FlashSaleStatusCancelled || sale.Status == catalogsqlc.FlashSaleStatusEnded {
		return nil, utils.NewError(utils.ErrCodeConflict, "Cannot resync an ended or cancelled flash sale")
	}

	itemsWithLedger, err := s.querier.ListFlashSaleItemSoldSumsBySaleID(ctx, sale.ID)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to aggregate flash sale ledger", err)
	}

	remainingOverride := make(map[int32]int32, len(itemsWithLedger))
	for _, it := range itemsWithLedger {
		rem := it.Quota - it.SoldCount
		if rem < 0 {
			rem = 0
		}
		remainingOverride[it.ID] = rem
	}

	if err := s.warmCampaignRedis(ctx, sale, itemsWithLedger, remainingOverride); err != nil {
		return nil, err
	}

	enriched, err := s.enrichFlashSaleItems(ctx, sale.Uuid.String(), itemsWithLedger)
	if err != nil {
		return nil, err
	}
	dto := mapFlashSaleDTO(sale, enriched)
	return &dto, nil
}

func (s *flashSaleService) DeleteFlashSale(ctx context.Context, saleUUID uuid.UUID) error {
	sale, err := s.querier.GetFlashSaleByUUID(ctx, saleUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return utils.NewError(utils.ErrCodeNotFound, "Flash sale not found")
		}
		return utils.WrapError(utils.ErrCodeInternal, "Failed to load flash sale", err)
	}

	orderCount, err := s.querier.CountFlashSaleSalesBySaleID(ctx, sale.ID)
	if err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "Failed to check flash sale orders", err)
	}
	if orderCount > 0 {
		return utils.NewError(utils.ErrCodeConflict, "Campaign has orders; cancel it instead")
	}
	if sale.Status != catalogsqlc.FlashSaleStatusScheduled {
		return utils.NewError(utils.ErrCodeConflict, "Campaign has already started or ended; cancel it instead")
	}

	items, err := s.querier.ListFlashSaleItemsBySaleID(ctx, sale.ID)
	if err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "Failed to load flash sale items", err)
	}

	rows, err := s.querier.DeleteFlashSale(ctx, saleUUID)
	if err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "Failed to delete flash sale", err)
	}
	if rows == 0 {
		return utils.NewError(utils.ErrCodeConflict, "Campaign is no longer scheduled; cancel it instead")
	}

	s.purgeItemMetaKeys(ctx, sale.Uuid.String(), items)
	s.purgeStockKeys(ctx, sale.Uuid.String(), items)
	return nil
}

// ApplyOrderCreated updates flash_sale_sales + flash_sale_items.sold_count idempotently.
func (s *flashSaleService) ApplyOrderCreated(ctx context.Context, evt events.OrderCreatedEvent) error {
	orderUUID, err := uuid.Parse(strings.TrimSpace(evt.OrderUUID))
	if err != nil {
		return nil
	}

	// Consolidate lines per (flash_sale_item_id) so multi-variant lines under a product-wide sale
	// insert a single ledger row with the combined quantity.
	qtyByItemID := make(map[int32]int32)
	for _, it := range evt.Items {
		if it.FlashSaleUUID == nil || strings.TrimSpace(*it.FlashSaleUUID) == "" || it.Quantity <= 0 {
			continue
		}
		itemRow, matchErr := s.resolveFlashSaleItem(ctx, *it.FlashSaleUUID, it.ProductUUID, it.VariantUUID)
		if matchErr != nil {
			return matchErr
		}
		if itemRow == nil {
			continue
		}
		qtyByItemID[itemRow.ID] += it.Quantity
	}
	if len(qtyByItemID) == 0 {
		return nil
	}

	return s.withTx(ctx, func(q catalogsqlc.Querier) error {
		for itemID, qty := range qtyByItemID {
			_, insErr := q.InsertFlashSaleSaleSold(ctx, catalogsqlc.InsertFlashSaleSaleSoldParams{
				OrderUuid:       orderUUID,
				FlashSaleItemID: itemID,
				Qty:             qty,
			})
			if insErr != nil {
				if errors.Is(insErr, pgx.ErrNoRows) {
					// Already recorded for (order_uuid, flash_sale_item_id) -> idempotent no-op.
					continue
				}
				return insErr
			}
			if incErr := q.IncrementFlashSaleItemSoldCount(ctx, catalogsqlc.AdjustFlashSaleItemSoldCountParams{
				ID:    itemID,
				Delta: qty,
			}); incErr != nil {
				return incErr
			}
		}
		return nil
	})
}

// ApplyOrderCancelled transitions flash_sale_sales sold -> released and decrements sold_count idempotently.
func (s *flashSaleService) ApplyOrderCancelled(ctx context.Context, evt events.OrderCancelledEvent) error {
	orderUUID, err := uuid.Parse(strings.TrimSpace(evt.OrderUUID))
	if err != nil {
		return nil
	}

	seenItems := make(map[int32]struct{})
	for _, it := range evt.Items {
		if it.FlashSaleUUID == nil || strings.TrimSpace(*it.FlashSaleUUID) == "" || it.Quantity <= 0 {
			continue
		}
		itemRow, matchErr := s.resolveFlashSaleItem(ctx, *it.FlashSaleUUID, it.ProductUUID, it.VariantUUID)
		if matchErr != nil {
			return matchErr
		}
		if itemRow != nil {
			seenItems[itemRow.ID] = struct{}{}
		}
	}
	if len(seenItems) == 0 {
		return nil
	}

	return s.withTx(ctx, func(q catalogsqlc.Querier) error {
		for itemID := range seenItems {
			released, relErr := q.ReleaseFlashSaleSale(ctx, catalogsqlc.ReleaseFlashSaleSaleParams{
				OrderUuid:       orderUUID,
				FlashSaleItemID: itemID,
			})
			if relErr != nil {
				if errors.Is(relErr, pgx.ErrNoRows) {
					continue
				}
				return relErr
			}
			if decErr := q.DecrementFlashSaleItemSoldCount(ctx, catalogsqlc.AdjustFlashSaleItemSoldCountParams{
				ID:    itemID,
				Delta: released.Qty,
			}); decErr != nil {
				return decErr
			}
		}
		return nil
	})
}

func (s *flashSaleService) RunLifecycleTick(ctx context.Context) error {
	activated, err := s.querier.TransitionScheduledToActive(ctx)
	if err != nil {
		return fmt.Errorf("transition scheduled flash sales: %w", err)
	}
	for _, sale := range activated {
		items, itemErr := s.querier.ListFlashSaleItemsBySaleID(ctx, sale.ID)
		if itemErr == nil {
			_ = s.warmCampaignRedis(ctx, sale, items, nil)
		}
	}

	ended, err := s.querier.TransitionActiveToEnded(ctx)
	if err != nil {
		return fmt.Errorf("transition ended flash sales: %w", err)
	}
	for _, sale := range ended {
		items, itemErr := s.querier.ListFlashSaleItemsBySaleID(ctx, sale.ID)
		if itemErr == nil {
			s.purgeItemMetaKeys(ctx, sale.Uuid.String(), items)
		}
	}

	purgeCandidates, err := s.querier.ListFlashSalesReadyForPurge(ctx, 20)
	if err != nil {
		return fmt.Errorf("list flash sales ready for purge: %w", err)
	}
	for _, sale := range purgeCandidates {
		items, itemErr := s.querier.ListFlashSaleItemsBySaleID(ctx, sale.ID)
		if itemErr == nil {
			s.purgeCampaignRedisFull(ctx, sale.Uuid.String(), items)
		}
	}
	return nil
}

func (s *flashSaleService) StartTicker(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()

		if err := s.RunLifecycleTick(ctx); err != nil {
			logger.Log.Warn().Err(err).Msg("Initial flash sale lifecycle tick failed")
		}

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := s.RunLifecycleTick(ctx); err != nil {
					logger.Log.Warn().Err(err).Msg("Flash sale lifecycle tick failed")
				}
			}
		}
	}()
}

// =============================================================================
// Helpers
// =============================================================================

type validatedFlashSaleItem struct {
	productUUID  uuid.UUID
	variantUUID  *uuid.UUID
	salePrice    float64
	quota        int32
	perUserLimit int32
}

func (s *flashSaleService) validateCampaignItems(
	ctx context.Context,
	excludeSaleID int32,
	startsAt, endsAt time.Time,
	inputs []catalogdto.FlashSaleItemInput,
) ([]validatedFlashSaleItem, error) {
	if len(inputs) == 0 {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "Flash sale must contain at least one item")
	}

	seenKeys := make(map[string]struct{}, len(inputs))
	productWideSeen := make(map[uuid.UUID]struct{}, len(inputs))
	productVariantSeen := make(map[uuid.UUID]struct{}, len(inputs))
	uniqueProdMap := make(map[uuid.UUID]struct{}, len(inputs))
	var uniqueVarUUIDs []uuid.UUID
	validated := make([]validatedFlashSaleItem, 0, len(inputs))

	for _, raw := range inputs {
		pUUID, err := uuid.Parse(strings.TrimSpace(raw.ProductUUID))
		if err != nil {
			return nil, utils.NewError(utils.ErrCodeBadRequest, "Invalid product_uuid: "+raw.ProductUUID)
		}
		var vUUID *uuid.UUID
		var vStr string
		if raw.VariantUUID != nil && strings.TrimSpace(*raw.VariantUUID) != "" {
			parsedV, vErr := uuid.Parse(strings.TrimSpace(*raw.VariantUUID))
			if vErr != nil {
				return nil, utils.NewError(utils.ErrCodeBadRequest, "Invalid variant_uuid: "+*raw.VariantUUID)
			}
			vUUID = &parsedV
			vStr = parsedV.String()
			uniqueVarUUIDs = append(uniqueVarUUIDs, parsedV)
		}

		key := fskeys.ItemKey(pUUID.String(), vStr)
		if _, dup := seenKeys[key]; dup {
			return nil, utils.NewError(utils.ErrCodeBadRequest, "Duplicate flash sale item: "+key)
		}
		if vUUID == nil {
			if _, hasVariant := productVariantSeen[pUUID]; hasVariant {
				return nil, utils.NewError(utils.ErrCodeBadRequest, "Cannot combine a product-wide item with variant-specific items for the same product")
			}
			productWideSeen[pUUID] = struct{}{}
		} else {
			if _, hasWide := productWideSeen[pUUID]; hasWide {
				return nil, utils.NewError(utils.ErrCodeBadRequest, "Cannot combine a product-wide item with variant-specific items for the same product")
			}
			productVariantSeen[pUUID] = struct{}{}
		}
		seenKeys[key] = struct{}{}
		uniqueProdMap[pUUID] = struct{}{}

		limit := raw.PerUserLimit
		if limit <= 0 {
			limit = 1
		}

		validated = append(validated, validatedFlashSaleItem{
			productUUID:  pUUID,
			variantUUID:  vUUID,
			salePrice:    raw.SalePrice,
			quota:        raw.Quota,
			perUserLimit: limit,
		})
	}

	prodUUIDs := make([]uuid.UUID, 0, len(uniqueProdMap))
	prodUUIDStrs := make([]string, 0, len(uniqueProdMap))
	for pu := range uniqueProdMap {
		prodUUIDs = append(prodUUIDs, pu)
		prodUUIDStrs = append(prodUUIDStrs, pu.String())
	}

	products, err := s.querier.GetProductsByUUIDs(ctx, prodUUIDs)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to validate flash sale products", err)
	}
	prodByUUID := make(map[uuid.UUID]catalogsqlc.GetProductsByUUIDsRow, len(products))
	for _, p := range products {
		prodByUUID[p.ProductUuid] = p
	}

	varByUUID := make(map[uuid.UUID]catalogsqlc.ProductVariant, len(uniqueVarUUIDs))
	if len(uniqueVarUUIDs) > 0 {
		variants, vErr := s.querier.GetVariantsByUUIDs(ctx, uniqueVarUUIDs)
		if vErr != nil {
			return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to validate flash sale variants", vErr)
		}
		for _, v := range variants {
			varByUUID[v.VariantUuid] = v
		}
	}

	itemLabel := func(pUUID uuid.UUID, vUUID *uuid.UUID) string {
		name := pUUID.String()
		if p, ok := prodByUUID[pUUID]; ok && strings.TrimSpace(p.ProductName) != "" {
			name = strings.TrimSpace(p.ProductName)
		}
		if vUUID != nil {
			if v, ok := varByUUID[*vUUID]; ok {
				vLabel := strings.TrimSpace(v.VariantTitle)
				if vLabel == "" {
					vLabel = strings.TrimSpace(v.VariantSku)
				}
				if vLabel != "" {
					return fmt.Sprintf("%s (%s)", name, vLabel)
				}
			}
		}
		return name
	}

	for _, it := range validated {
		prod, ok := prodByUUID[it.productUUID]
		if !ok {
			return nil, utils.NewError(utils.ErrCodeNotFound, "Product not found: "+it.productUUID.String())
		}
		origPrice := utils.NumericToFloat(prod.ProductPrice)
		if it.variantUUID != nil {
			v, vOK := varByUUID[*it.variantUUID]
			if !vOK || v.ProductID != prod.ProductID {
				return nil, utils.NewError(utils.ErrCodeNotFound, "Variant not found for product: "+itemLabel(it.productUUID, nil))
			}
			origPrice = utils.NumericToFloat(v.VariantPrice)
		}
		if it.salePrice >= origPrice {
			return nil, utils.NewError(utils.ErrCodeBadRequest, fmt.Sprintf("Flash sale price (%.2f) must be lower than original price (%.2f) for %q", it.salePrice, origPrice, itemLabel(it.productUUID, it.variantUUID)))
		}
	}

	// Validate quota <= available inventory stock via inventory gRPC.
	// Variant items check their own variant stock row when present, falling back
	// to base product stock only for legacy variants without a dedicated row.
	if s.inventoryClient != nil {
		stockRows, stockErr := s.inventoryClient.GetStock(ctx, prodUUIDStrs, nil)
		if stockErr != nil {
			return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "Unable to verify inventory stock for flash sale", stockErr)
		}
		availByProduct := make(map[string]int32, len(stockRows))
		for _, row := range stockRows {
			availByProduct[row.ProductUUID] = row.AvailableQuantity
		}

		availByVariant := make(map[string]int32, len(uniqueVarUUIDs))
		if len(uniqueVarUUIDs) > 0 {
			varUUIDStrs := make([]string, len(uniqueVarUUIDs))
			for i, vu := range uniqueVarUUIDs {
				varUUIDStrs[i] = vu.String()
			}
			varStockRows, vStockErr := s.inventoryClient.GetVariantStock(ctx, varUUIDStrs)
			if vStockErr != nil {
				return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "Unable to verify variant inventory stock for flash sale", vStockErr)
			}
			for _, row := range varStockRows {
				if row.VariantUUID != "" {
					availByVariant[row.VariantUUID] = row.AvailableQuantity
				}
			}
		}

		baseQuotaPerProduct := make(map[uuid.UUID]int32)
		for _, it := range validated {
			if it.variantUUID != nil {
				vStr := it.variantUUID.String()
				if vAvail, hasDedicatedRow := availByVariant[vStr]; hasDedicatedRow {
					if it.quota > vAvail {
						return nil, utils.NewError(utils.ErrCodeBadRequest, fmt.Sprintf("Flash sale quota (%d) exceeds available stock (%d) for %q", it.quota, vAvail, itemLabel(it.productUUID, it.variantUUID)))
					}
					continue
				}
			}
			baseQuotaPerProduct[it.productUUID] += it.quota
		}
		for pUUID, reqQuota := range baseQuotaPerProduct {
			avail := availByProduct[pUUID.String()]
			if reqQuota > avail {
				return nil, utils.NewError(utils.ErrCodeBadRequest, fmt.Sprintf("Flash sale quota (%d) exceeds available stock (%d) for %q", reqQuota, avail, itemLabel(pUUID, nil)))
			}
		}
	}

	// No overlap rule: product/variant may belong to at most one non-cancelled overlapping campaign.
	overlaps, err := s.querier.FindOverlappingFlashSaleItems(ctx, catalogsqlc.FindOverlappingFlashSaleItemsParams{
		ExcludeFlashSaleID: excludeSaleID,
		StartsAt:           startsAt,
		EndsAt:             endsAt,
		ProductUuids:       prodUUIDs,
	})
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to check flash sale schedule overlap", err)
	}
	for _, incoming := range validated {
		for _, existing := range overlaps {
			if existing.ProductUuid != incoming.productUUID {
				continue
			}
			if existing.VariantUuid == nil || incoming.variantUUID == nil || *existing.VariantUuid == *incoming.variantUUID {
				return nil, utils.NewError(utils.ErrCodeConflict, fmt.Sprintf("%q already belongs to an overlapping flash sale", itemLabel(incoming.productUUID, incoming.variantUUID)))
			}
		}
	}

	return validated, nil
}

func (s *flashSaleService) warmCampaignRedis(
	ctx context.Context,
	sale catalogsqlc.FlashSale,
	items []catalogsqlc.FlashSaleItem,
	remainingOverride map[int32]int32,
) error {
	if s.rdb == nil {
		return nil
	}
	saleUUID := sale.Uuid.String()
	for _, it := range items {
		var variantStr string
		if it.VariantUuid != nil {
			variantStr = it.VariantUuid.String()
		}
		itemKey := fskeys.ItemKey(it.ProductUuid.String(), variantStr)
		meta := fskeys.ItemMeta{
			SaleUUID:  saleUUID,
			ItemKey:   itemKey,
			Price:     utils.NumericToFloat(it.SalePrice),
			Limit:     it.PerUserLimit,
			StartUnix: sale.StartsAt.UTC().Unix(),
			EndUnix:   sale.EndsAt.UTC().Unix(),
		}
		if err := s.rdb.HSet(ctx, fskeys.KeyItemByItemKey(itemKey), meta.ToRedisHash()).Err(); err != nil {
			return utils.WrapError(utils.ErrCodeServiceUnavailable, "Failed to warm flash sale item in Redis", err)
		}

		rem := it.Quota - it.SoldCount
		if remainingOverride != nil {
			if ov, ok := remainingOverride[it.ID]; ok {
				rem = ov
			}
		}
		if rem < 0 {
			rem = 0
		}
		// Persistent (TTL=0) so volatile-lru never evicts active fs:* keys.
		if err := s.rdb.Set(ctx, fskeys.KeyStock(saleUUID, itemKey), rem, 0).Err(); err != nil {
			return utils.WrapError(utils.ErrCodeServiceUnavailable, "Failed to warm flash sale stock in Redis", err)
		}
	}
	return nil
}

func (s *flashSaleService) purgeItemMetaKeys(ctx context.Context, saleUUID string, items []catalogsqlc.FlashSaleItem) {
	if s.rdb == nil || len(items) == 0 {
		return
	}
	expectedOwner := strings.TrimSpace(saleUUID)
	keys := make([]string, 0, len(items))
	for _, it := range items {
		var vStr string
		if it.VariantUuid != nil {
			vStr = it.VariantUuid.String()
		}
		key := fskeys.KeyItem(it.ProductUuid.String(), vStr)
		if expectedOwner != "" {
			owner, err := s.rdb.HGet(ctx, key, "sale_uuid").Result()
			if err != nil || strings.TrimSpace(owner) != expectedOwner {
				// Skip keys already overwritten by a newer campaign on the same product/variant.
				continue
			}
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return
	}
	_ = s.rdb.Del(ctx, keys...).Err()
}

func (s *flashSaleService) purgeStockKeys(ctx context.Context, saleUUID string, items []catalogsqlc.FlashSaleItem) {
	if s.rdb == nil || len(items) == 0 {
		return
	}
	keys := make([]string, 0, len(items))
	for _, it := range items {
		var vStr string
		if it.VariantUuid != nil {
			vStr = it.VariantUuid.String()
		}
		keys = append(keys, fskeys.KeyStock(saleUUID, fskeys.ItemKey(it.ProductUuid.String(), vStr)))
	}
	_ = s.rdb.Del(ctx, keys...).Err()
}

func (s *flashSaleService) purgeCampaignRedisFull(ctx context.Context, saleUUID string, items []catalogsqlc.FlashSaleItem) {
	if s.rdb == nil {
		return
	}
	s.purgeItemMetaKeys(ctx, saleUUID, items)
	s.purgeStockKeys(ctx, saleUUID, items)

	// Scan and delete per-user counters for this expired campaign.
	pattern := "fs:user:" + saleUUID + ":*"
	var cursor uint64
	for {
		keys, next, err := s.rdb.Scan(ctx, cursor, pattern, 100).Result()
		if err != nil {
			break
		}
		if len(keys) > 0 {
			_ = s.rdb.Del(ctx, keys...).Err()
		}
		cursor = next
		if cursor == 0 {
			break
		}
	}
}

func (s *flashSaleService) resolveFlashSaleItem(
	ctx context.Context,
	saleUUIDStr string,
	productUUIDStr string,
	variantUUIDStr *string,
) (*catalogsqlc.FlashSaleItem, error) {
	saleUUID, err := uuid.Parse(strings.TrimSpace(saleUUIDStr))
	if err != nil {
		return nil, nil
	}
	prodUUID, err := uuid.Parse(strings.TrimSpace(productUUIDStr))
	if err != nil {
		return nil, nil
	}
	var varUUID *uuid.UUID
	if variantUUIDStr != nil && strings.TrimSpace(*variantUUIDStr) != "" {
		if parsed, vErr := uuid.Parse(strings.TrimSpace(*variantUUIDStr)); vErr == nil {
			varUUID = &parsed
		}
	}

	sale, err := s.querier.GetFlashSaleByUUID(ctx, saleUUID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	items, err := s.querier.ListFlashSaleItemsBySaleID(ctx, sale.ID)
	if err != nil {
		return nil, err
	}

	var productWideMatch *catalogsqlc.FlashSaleItem
	for i := range items {
		it := &items[i]
		if it.ProductUuid != prodUUID {
			continue
		}
		if varUUID != nil && it.VariantUuid != nil && *it.VariantUuid == *varUUID {
			return it, nil
		}
		if it.VariantUuid == nil {
			productWideMatch = it
		}
	}
	return productWideMatch, nil
}

func (s *flashSaleService) enrichFlashSaleItems(
	ctx context.Context,
	saleUUID string,
	items []catalogsqlc.FlashSaleItem,
) ([]catalogdto.ActiveFlashSaleItemDTO, error) {
	if len(items) == 0 {
		return []catalogdto.ActiveFlashSaleItemDTO{}, nil
	}

	prodSet := make(map[uuid.UUID]struct{}, len(items))
	var varUUIDs []uuid.UUID
	for _, it := range items {
		prodSet[it.ProductUuid] = struct{}{}
		if it.VariantUuid != nil {
			varUUIDs = append(varUUIDs, *it.VariantUuid)
		}
	}
	prodUUIDs := make([]uuid.UUID, 0, len(prodSet))
	for pu := range prodSet {
		prodUUIDs = append(prodUUIDs, pu)
	}

	prodRows, err := s.querier.GetProductsByUUIDs(ctx, prodUUIDs)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to load products for flash sale", err)
	}
	prodByUUID := make(map[uuid.UUID]catalogsqlc.GetProductsByUUIDsRow, len(prodRows))
	for _, p := range prodRows {
		prodByUUID[p.ProductUuid] = p
	}

	varByUUID := make(map[uuid.UUID]catalogsqlc.ProductVariant, len(varUUIDs))
	if len(varUUIDs) > 0 {
		if vars, vErr := s.querier.GetVariantsByUUIDs(ctx, varUUIDs); vErr == nil {
			for _, v := range vars {
				varByUUID[v.VariantUuid] = v
			}
		}
	}

	out := make([]catalogdto.ActiveFlashSaleItemDTO, 0, len(items))
	for _, it := range items {
		prod := prodByUUID[it.ProductUuid]
		name := prod.ProductName
		slug := prod.ProductSlug
		origPrice := utils.NumericToFloat(prod.ProductPrice)
		img := ""
		if prod.ProductImageUrl != nil {
			img = *prod.ProductImageUrl
		}
		var variantUUIDPtr *string
		var variantStr string
		if it.VariantUuid != nil {
			variantStr = it.VariantUuid.String()
			variantUUIDPtr = &variantStr
			if v, ok := varByUUID[*it.VariantUuid]; ok {
				name = prod.ProductName + " (" + v.VariantTitle + ")"
				origPrice = utils.NumericToFloat(v.VariantPrice)
				if v.VariantImageUrl != nil && *v.VariantImageUrl != "" {
					img = *v.VariantImageUrl
				}
			}
		}

		// Remaining from Redis fs:stock; fallback to quota - sold_count for display only.
		remaining := it.Quota - it.SoldCount
		if remaining < 0 {
			remaining = 0
		}
		if s.rdb != nil {
			itemKey := fskeys.ItemKey(it.ProductUuid.String(), variantStr)
			if raw, rErr := s.rdb.Get(ctx, fskeys.KeyStock(saleUUID, itemKey)).Result(); rErr == nil {
				if parsed, pErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 32); pErr == nil {
					if parsed < 0 {
						parsed = 0
					}
					remaining = int32(parsed)
				}
			}
		}

		out = append(out, catalogdto.ActiveFlashSaleItemDTO{
			ProductUUID:   it.ProductUuid.String(),
			VariantUUID:   variantUUIDPtr,
			ProductName:   name,
			Slug:          slug,
			ImageURL:      img,
			OriginalPrice: origPrice,
			SalePrice:     utils.NumericToFloat(it.SalePrice),
			Quota:         it.Quota,
			SoldCount:     it.SoldCount,
			Remaining:     remaining,
			PerUserLimit:  it.PerUserLimit,
		})
	}
	return out, nil
}

func mapFlashSaleDTO(sale catalogsqlc.FlashSale, items []catalogdto.ActiveFlashSaleItemDTO) catalogdto.FlashSaleDTO {
	return catalogdto.FlashSaleDTO{
		UUID:      sale.Uuid.String(),
		Title:     sale.Title,
		StartsAt:  sale.StartsAt.UTC(),
		EndsAt:    sale.EndsAt.UTC(),
		Status:    sale.Status,
		CreatedAt: sale.CreatedAt.UTC(),
		UpdatedAt: sale.UpdatedAt.UTC(),
		Items:     items,
	}
}
