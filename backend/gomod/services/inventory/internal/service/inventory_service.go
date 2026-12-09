package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"goshop/contracts/events"
	"goshop/services/inventory/internal/db/sqlc"
	"goshop/services/inventory/internal/dto"
	"goshop/services/inventory/internal/repository"
	"goshop/shared/pkg/logger"
	"goshop/shared/pkg/messaging"
	"goshop/shared/pkg/utils"
)

type InventoryService interface {
	LockAndDeductStockWithRef(ctx context.Context, items []dto.DeductItem, refID string, refType string, actorID *int32, actorUUID *string, note *string) (map[string]dto.ItemStockDTO, error)
	RestoreStockWithRef(ctx context.Context, items []dto.RestoreItem, refID string, refType string, actorID *int32, actorUUID *string, note *string) error
	GetStock(ctx context.Context, productUUIDs []string, productIDs []int32) ([]dto.ItemStockDTO, error)
	GetVariantStock(ctx context.Context, variantUUIDs []string) ([]dto.ItemStockDTO, error)
	ListLowStockProducts(ctx context.Context, threshold, limit int32) ([]dto.ItemStockDTO, int64, error)
	AdjustStock(ctx context.Context, actorUUID *uuid.UUID, actorName *string, input dto.AdjustStockInput) (*dto.StockMovementDTO, error)
	ListStockMovements(ctx context.Context, params dto.GetStockMovementsParam) ([]dto.StockMovementDTO, int64, error)
}

// TxBeginner abstracts pgxpool.Pool.Begin so unit tests can run without a live DB.
type TxBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

type inventoryService struct {
	repo   repository.InventoryRepository
	dbPool TxBeginner
	broker messaging.Broker
}

func NewInventoryService(repo repository.InventoryRepository, dbPool TxBeginner, rmq ...messaging.Broker) InventoryService {
	var r messaging.Broker
	if len(rmq) > 0 {
		r = rmq[0]
	}
	return &inventoryService{
		repo:   repo,
		dbPool: dbPool,
		broker: r,
	}
}

type legacyRestoreRefKey struct{}

// WithLegacyRestoreRefID attaches a fallback reference ID (e.g. legacy OrderNumber)
// checked by RestoreStockWithRef when the primary refID (OrderUUID) has no deduction movement,
// preventing premature zero-quantity tombstones on orders created before the saga switch.
func WithLegacyRestoreRefID(ctx context.Context, legacyRefID string) context.Context {
	if ctx == nil || legacyRefID == "" {
		return ctx
	}
	return context.WithValue(ctx, legacyRestoreRefKey{}, legacyRefID)
}

// LegacyRestoreRefIDFromContext extracts an optional fallback reference ID from ctx.
func LegacyRestoreRefIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(legacyRestoreRefKey{}).(string)
	return v
}

func toPgUUID(u *uuid.UUID) pgtype.UUID {
	if u == nil || *u == uuid.Nil {
		return pgtype.UUID{Valid: false}
	}
	return pgtype.UUID{Bytes: *u, Valid: true}
}

func fromPgUUID(u pgtype.UUID) *string {
	if !u.Valid {
		return nil
	}
	parsed, err := uuid.FromBytes(u.Bytes[:])
	if err != nil {
		return nil
	}
	str := parsed.String()
	return &str
}

type stockItemKey struct {
	productUUID uuid.UUID
	variantUUID *uuid.UUID
}

func (k stockItemKey) mapKey() string {
	if k.variantUUID != nil {
		return k.productUUID.String() + ":" + k.variantUUID.String()
	}
	return k.productUUID.String()
}

// resolveVariantScope checks whether a variant has its own inventory_stocks row.
// Legacy variants without a dedicated row seamlessly fall back to product-level stock.
func (s *inventoryService) resolveVariantScope(ctx context.Context, productUUID uuid.UUID, rawVariantUUID *string) (*uuid.UUID, error) {
	if rawVariantUUID == nil || *rawVariantUUID == "" {
		return nil, nil
	}
	vUUID, err := uuid.Parse(*rawVariantUUID)
	if err != nil {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "Invalid variant UUID: "+*rawVariantUUID)
	}
	_, err = s.repo.GetStockByVariantUUID(ctx, productUUID, vUUID)
	if err == nil {
		return &vUUID, nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to check variant stock row", err)
}

func (s *inventoryService) getMovementByRef(ctx context.Context, refType, refID string, productUUID uuid.UUID, variantUUID *uuid.UUID) (sqlc.StockMovement, error) {
	if variantUUID != nil {
		return s.repo.GetMovementByRefAndVariantUUID(ctx, refType, refID, *variantUUID)
	}
	return s.repo.GetMovementByRefAndProductUUID(ctx, refType, refID, productUUID)
}

func (s *inventoryService) LockAndDeductStockWithRef(
	ctx context.Context,
	items []dto.DeductItem,
	refID string,
	refType string,
	actorID *int32,
	actorUUID *string,
	note *string,
) (map[string]dto.ItemStockDTO, error) {
	if len(items) == 0 {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "Item list cannot be empty")
	}

	type consolidatedEntry struct {
		key      stockItemKey
		quantity int32
	}

	// Resolve variant scope and consolidate duplicate (product, variant) pairs.
	consolidatedMap := make(map[string]*consolidatedEntry)
	for _, item := range items {
		if item.Quantity <= 0 {
			return nil, utils.NewError(utils.ErrCodeBadRequest, "Quantity must be greater than zero")
		}
		parsedProductUUID, err := uuid.Parse(item.ProductUUID)
		if err != nil {
			return nil, utils.NewError(utils.ErrCodeBadRequest, "Invalid product UUID: "+item.ProductUUID)
		}
		effectiveVariant, err := s.resolveVariantScope(ctx, parsedProductUUID, item.VariantUUID)
		if err != nil {
			return nil, err
		}
		k := stockItemKey{productUUID: parsedProductUUID, variantUUID: effectiveVariant}
		mk := k.mapKey()
		if existing, ok := consolidatedMap[mk]; ok {
			existing.quantity += item.Quantity
		} else {
			consolidatedMap[mk] = &consolidatedEntry{key: k, quantity: item.Quantity}
		}
	}

	sortedItems := make([]consolidatedEntry, 0, len(consolidatedMap))
	for _, entry := range consolidatedMap {
		sortedItems = append(sortedItems, *entry)
	}
	// Sort deterministically by composite key to prevent deadlocks.
	sort.Slice(sortedItems, func(i, j int) bool {
		return sortedItems[i].key.mapKey() < sortedItems[j].key.mapKey()
	})

	var defaultRefID *string
	if refID != "" {
		defaultRefID = &refID
	}
	var defaultRefType *string
	if refType != "" {
		defaultRefType = &refType
	}

	var parsedActorUUID *uuid.UUID
	if actorUUID != nil && *actorUUID != "" {
		if u, err := uuid.Parse(*actorUUID); err == nil {
			parsedActorUUID = &u
		}
	}

	resultMap := make(map[string]dto.ItemStockDTO, len(sortedItems))

	// 1. Idempotency check: if reference already recorded, skip deduction without taking transaction
	if refID != "" && refType != "" {
		allAlreadyDeducted := true
		for _, item := range sortedItems {
			// Tombstone check: if cancellation/release arrived before reserve
			tombstone, tErr := s.getMovementByRef(ctx, "order_cancelled", refID, item.key.productUUID, item.key.variantUUID)
			if tErr == nil && tombstone.MovementID > 0 {
				logger.Log.Warn().Str("ref_id", refID).Str("stock_key", item.key.mapKey()).Msg("Reservation rejected: cancellation tombstone found")
				return nil, utils.NewError(utils.ErrCodeConflict, "Reservation rejected: order cancelled prior to stock deduction (tombstone hit)")
			}

			existingMovement, err := s.getMovementByRef(ctx, refType, refID, item.key.productUUID, item.key.variantUUID)
			if err == nil && existingMovement.MovementID > 0 {
				var stockRow sqlc.InventoryStock
				var sErr error
				if item.key.variantUUID != nil {
					stockRow, sErr = s.repo.GetStockByVariantUUID(ctx, item.key.productUUID, *item.key.variantUUID)
				} else {
					stockRow, sErr = s.repo.GetStockByUUID(ctx, item.key.productUUID)
				}
				if sErr == nil {
					pID := int32(0)
					if stockRow.ProductID != nil {
						pID = *stockRow.ProductID
					}
					resultMap[item.key.mapKey()] = dto.ItemStockDTO{
						ProductID:         pID,
						ProductUUID:       stockRow.ProductUuid.String(),
						VariantUUID:       fromPgUUID(stockRow.VariantUuid),
						Quantity:          stockRow.Quantity,
						ReservedQuantity:  stockRow.ReservedQuantity,
						AvailableQuantity: stockRow.Quantity - stockRow.ReservedQuantity,
					}
				}
			} else {
				allAlreadyDeducted = false
				break
			}
		}
		if allAlreadyDeducted && len(resultMap) == len(sortedItems) {
			logger.Log.Info().Msgf("Idempotent stock deduction hit for ref %s", refID)
			return resultMap, nil
		}
		// Reset resultMap if not completely idempotent
		resultMap = make(map[string]dto.ItemStockDTO, len(sortedItems))
	}

	tx, err := s.dbPool.Begin(ctx)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to start database transaction", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	for _, item := range sortedItems {
		var updatedStockRow sqlc.InventoryStock
		if item.key.variantUUID != nil {
			updatedStockRow, err = s.repo.DeductVariantStockByUUID(ctx, tx, item.key.productUUID, *item.key.variantUUID, item.quantity)
		} else {
			updatedStockRow, err = s.repo.DeductStockByUUID(ctx, tx, item.key.productUUID, item.quantity)
		}
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, utils.NewError(utils.ErrCodeBadRequest, fmt.Sprintf("insufficient stock for product: %s", item.key.mapKey()))
			}
			return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to deduct stock for product: "+item.key.mapKey(), err)
		}

		// Record stock movement on tx
		_, err = s.repo.CreateStockMovement(ctx, tx, sqlc.CreateStockMovementParams{
			ProductID:      updatedStockRow.ProductID,
			ProductUuid:    item.key.productUUID,
			VariantUuid:    toPgUUID(item.key.variantUUID),
			ChangeType:     "ORDER_PLACED",
			QuantityChange: -item.quantity,
			StockBefore:    updatedStockRow.Quantity + item.quantity,
			StockAfter:     updatedStockRow.Quantity,
			ReferenceID:    defaultRefID,
			ReferenceType:  defaultRefType,
			ActorID:        actorID,
			ActorUuid:      toPgUUID(parsedActorUUID),
			ActorName:      nil,
			Note:           note,
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return nil, utils.NewError(utils.ErrCodeConflict, fmt.Sprintf("Stock already deducted for reference %s and product %s", refID, item.key.mapKey()))
			}
			return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to record stock movement", err)
		}

		pID := int32(0)
		if updatedStockRow.ProductID != nil {
			pID = *updatedStockRow.ProductID
		}
		resultMap[item.key.mapKey()] = dto.ItemStockDTO{
			ProductID:         pID,
			ProductUUID:       updatedStockRow.ProductUuid.String(),
			VariantUUID:       fromPgUUID(updatedStockRow.VariantUuid),
			Quantity:          updatedStockRow.Quantity,
			ReservedQuantity:  updatedStockRow.ReservedQuantity,
			AvailableQuantity: updatedStockRow.Quantity - updatedStockRow.ReservedQuantity,
		}

		// Low stock alert via broker. The catalog owns the product name, so
		// the alert carries identifiers and the notification resolves them.
		if s.broker != nil && updatedStockRow.Quantity <= 5 {
			payload := map[string]any{
				"product_id":   pID,
				"product_uuid": updatedStockRow.ProductUuid.String(),
				"stock":        updatedStockRow.Quantity,
			}
			if item.key.variantUUID != nil {
				payload["variant_uuid"] = item.key.variantUUID.String()
			}
			if err := s.broker.PublishTopic(ctx, events.RoutingKeyInventoryStockLow, payload); err != nil {
				logger.Log.Warn().Err(err).Msg("Failed to publish stock low event")
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to commit stock deduction", err)
	}

	return resultMap, nil
}

func (s *inventoryService) RestoreStockWithRef(
	ctx context.Context,
	items []dto.RestoreItem,
	refID string,
	refType string,
	actorID *int32,
	actorUUID *string,
	note *string,
) error {
	if len(items) == 0 {
		return nil
	}

	type restoreEntry struct {
		key      stockItemKey
		quantity int32
	}

	// Consolidate duplicates
	consolidatedUUIDMap := make(map[string]*restoreEntry)
	consolidatedIDMap := make(map[int32]int32)

	for _, item := range items {
		if item.Quantity <= 0 {
			continue
		}
		if item.ProductUUID != "" {
			parsedUUID, err := uuid.Parse(item.ProductUUID)
			if err != nil {
				continue
			}
			effectiveVariant, err := s.resolveVariantScope(ctx, parsedUUID, item.VariantUUID)
			if err != nil {
				return err
			}
			k := stockItemKey{productUUID: parsedUUID, variantUUID: effectiveVariant}
			mk := k.mapKey()
			if existing, ok := consolidatedUUIDMap[mk]; ok {
				existing.quantity += item.Quantity
			} else {
				consolidatedUUIDMap[mk] = &restoreEntry{key: k, quantity: item.Quantity}
			}
		} else if item.ProductID > 0 {
			consolidatedIDMap[item.ProductID] += item.Quantity
		}
	}

	sortedRestoreEntries := make([]restoreEntry, 0, len(consolidatedUUIDMap))
	for _, entry := range consolidatedUUIDMap {
		sortedRestoreEntries = append(sortedRestoreEntries, *entry)
	}
	sort.Slice(sortedRestoreEntries, func(i, j int) bool {
		return sortedRestoreEntries[i].key.mapKey() < sortedRestoreEntries[j].key.mapKey()
	})

	var defaultRefID *string
	if refID != "" {
		defaultRefID = &refID
	}
	var defaultRefType *string
	if refType != "" {
		defaultRefType = &refType
	}

	var parsedActorUUID *uuid.UUID
	if actorUUID != nil && *actorUUID != "" {
		if u, err := uuid.Parse(*actorUUID); err == nil {
			parsedActorUUID = &u
		}
	}

	changeType := "ORDER_CANCELLED"
	if refType == "order_return" || refType == "return" {
		changeType = "ORDER_RETURNED"
	}

	tx, err := s.dbPool.Begin(ctx)
	if err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "Failed to begin transaction", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	legacyRefID := LegacyRestoreRefIDFromContext(ctx)

	// 1. Process items with ProductUUID (and optional VariantUUID)
	for _, entry := range sortedRestoreEntries {
		parsedUUID := entry.key.productUUID
		variantUUID := entry.key.variantUUID
		stockKey := entry.key.mapKey()
		qty := entry.quantity

		// Idempotency check (primary ref, tombstone ref_type, and legacy fallback ref)
		if refID != "" && refType != "" {
			existing, err := s.getMovementByRef(ctx, refType, refID, parsedUUID, variantUUID)
			if err == nil && existing.MovementID > 0 {
				logger.Log.Info().Msgf("Idempotent restore hit for ref %s stock %s", refID, stockKey)
				continue
			}
			if refType != "order_cancelled" {
				tombExisting, tErr := s.getMovementByRef(ctx, "order_cancelled", refID, parsedUUID, variantUUID)
				if tErr == nil && tombExisting.MovementID > 0 {
					logger.Log.Info().Msgf("Idempotent tombstone hit for ref %s stock %s", refID, stockKey)
					continue
				}
			}
			if legacyRefID != "" && legacyRefID != refID {
				legExisting, lErr := s.getMovementByRef(ctx, refType, legacyRefID, parsedUUID, variantUUID)
				if lErr == nil && legExisting.MovementID > 0 {
					logger.Log.Info().Msgf("Idempotent restore hit for legacy ref %s stock %s", legacyRefID, stockKey)
					continue
				}
				if refType != "order_cancelled" {
					legTomb, ltErr := s.getMovementByRef(ctx, "order_cancelled", legacyRefID, parsedUUID, variantUUID)
					if ltErr == nil && legTomb.MovementID > 0 {
						logger.Log.Info().Msgf("Idempotent tombstone hit for legacy ref %s stock %s", legacyRefID, stockKey)
						continue
					}
				}
			}
		}

		// Verify prior deduction movement exists before restoring to prevent phantom stock inflation
		if (refType == "order" || refType == "order_cancelled" || refType == "order_cancel") && refID != "" {
			deducted, dErr := s.getMovementByRef(ctx, "order", refID, parsedUUID, variantUUID)
			if (dErr != nil || deducted.MovementID == 0) && legacyRefID != "" && legacyRefID != refID {
				deducted, dErr = s.getMovementByRef(ctx, "order", legacyRefID, parsedUUID, variantUUID)
			}
			if dErr != nil || deducted.MovementID == 0 {
				logger.Log.Info().Msgf("No prior deduction found for ref %s stock %s, recording cancellation tombstone", refID, stockKey)
				tombType := "order_cancelled"
				tombNote := "Cancellation tombstone: release before reserve"
				_, _ = s.repo.CreateStockMovement(ctx, tx, sqlc.CreateStockMovementParams{
					ProductID:      nil,
					ProductUuid:    parsedUUID,
					VariantUuid:    toPgUUID(variantUUID),
					ChangeType:     "ORDER_CANCELLED",
					QuantityChange: 0,
					StockBefore:    0,
					StockAfter:     0,
					ReferenceID:    defaultRefID,
					ReferenceType:  &tombType,
					ActorID:        actorID,
					ActorUuid:      toPgUUID(parsedActorUUID),
					ActorName:      nil,
					Note:           &tombNote,
				})
				continue
			}
		}

		var updatedStock sqlc.InventoryStock
		if variantUUID != nil {
			updatedStock, err = s.repo.RestoreVariantStockByUUID(ctx, tx, parsedUUID, *variantUUID, qty)
		} else {
			updatedStock, err = s.repo.RestoreStockByUUID(ctx, tx, parsedUUID, qty)
		}
		if err != nil {
			return utils.WrapError(utils.ErrCodeInternal, "Failed to restore stock for product: "+stockKey, err)
		}

		_, err = s.repo.CreateStockMovement(ctx, tx, sqlc.CreateStockMovementParams{
			ProductID:      updatedStock.ProductID,
			ProductUuid:    parsedUUID,
			VariantUuid:    toPgUUID(variantUUID),
			ChangeType:     changeType,
			QuantityChange: qty,
			StockBefore:    updatedStock.Quantity - qty,
			StockAfter:     updatedStock.Quantity,
			ReferenceID:    defaultRefID,
			ReferenceType:  defaultRefType,
			ActorID:        actorID,
			ActorUuid:      toPgUUID(parsedActorUUID),
			ActorName:      nil,
			Note:           note,
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				// Idempotency constraint hit
				continue
			}
			return utils.WrapError(utils.ErrCodeInternal, "Failed to record restoration movement", err)
		}
	}

	// 2. Process items with ProductID
	for pID, qty := range consolidatedIDMap {
		// Idempotency check (primary ref, tombstone ref_type, and legacy fallback ref)
		if refID != "" && refType != "" {
			existing, err := s.repo.GetMovementByRefAndProductID(ctx, refType, refID, pID)
			if err == nil && existing.MovementID > 0 {
				continue
			}
			if refType != "order_cancelled" {
				tombExisting, tErr := s.repo.GetMovementByRefAndProductID(ctx, "order_cancelled", refID, pID)
				if tErr == nil && tombExisting.MovementID > 0 {
					continue
				}
			}
			if legacyRefID != "" && legacyRefID != refID {
				legExisting, lErr := s.repo.GetMovementByRefAndProductID(ctx, refType, legacyRefID, pID)
				if lErr == nil && legExisting.MovementID > 0 {
					continue
				}
				if refType != "order_cancelled" {
					legTomb, ltErr := s.repo.GetMovementByRefAndProductID(ctx, "order_cancelled", legacyRefID, pID)
					if ltErr == nil && legTomb.MovementID > 0 {
						continue
					}
				}
			}
		}

		// Verify prior deduction movement exists before restoring to prevent phantom stock inflation
		if (refType == "order" || refType == "order_cancelled" || refType == "order_cancel") && refID != "" {
			deducted, dErr := s.repo.GetMovementByRefAndProductID(ctx, "order", refID, pID)
			if (dErr != nil || deducted.MovementID == 0) && legacyRefID != "" && legacyRefID != refID {
				deducted, dErr = s.repo.GetMovementByRefAndProductID(ctx, "order", legacyRefID, pID)
			}
			if dErr != nil || deducted.MovementID == 0 {
				logger.Log.Info().Msgf("No prior deduction found for ref %s product ID %d, recording cancellation tombstone", refID, pID)
				tombType := "order_cancelled"
				tombNote := "Cancellation tombstone: release before reserve"
				_, _ = s.repo.CreateStockMovement(ctx, tx, sqlc.CreateStockMovementParams{
					ProductID:      &pID,
					ProductUuid:    uuid.Nil,
					ChangeType:     "ORDER_CANCELLED",
					QuantityChange: 0,
					StockBefore:    0,
					StockAfter:     0,
					ReferenceID:    defaultRefID,
					ReferenceType:  &tombType,
					ActorID:        actorID,
					ActorUuid:      toPgUUID(parsedActorUUID),
					ActorName:      nil,
					Note:           &tombNote,
				})
				continue
			}
		}

		updatedStock, err := s.repo.RestoreStockByID(ctx, tx, pID, qty)
		if err != nil {
			return utils.WrapError(utils.ErrCodeInternal, fmt.Sprintf("Failed to restore stock for product ID: %d", pID), err)
		}

		_, err = s.repo.CreateStockMovement(ctx, tx, sqlc.CreateStockMovementParams{
			ProductID:      &pID,
			ProductUuid:    updatedStock.ProductUuid,
			ChangeType:     changeType,
			QuantityChange: qty,
			StockBefore:    updatedStock.Quantity - qty,
			StockAfter:     updatedStock.Quantity,
			ReferenceID:    defaultRefID,
			ReferenceType:  defaultRefType,
			ActorID:        actorID,
			ActorUuid:      toPgUUID(parsedActorUUID),
			ActorName:      nil,
			Note:           note,
		})
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				continue
			}
			return utils.WrapError(utils.ErrCodeInternal, "Failed to record restoration movement", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return utils.WrapError(utils.ErrCodeInternal, "Failed to commit stock restoration", err)
	}

	return nil
}

func (s *inventoryService) GetStock(ctx context.Context, productUUIDs []string, productIDs []int32) ([]dto.ItemStockDTO, error) {
	result := make([]dto.ItemStockDTO, 0)
	visited := make(map[string]bool)

	if len(productUUIDs) > 0 {
		uuids := make([]uuid.UUID, 0, len(productUUIDs))
		for _, uStr := range productUUIDs {
			if u, err := uuid.Parse(uStr); err == nil {
				uuids = append(uuids, u)
			}
		}
		if len(uuids) > 0 {
			rows, err := s.repo.GetStockByUUIDs(ctx, uuids)
			if err != nil {
				return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to get stock by UUIDs", err)
			}
			for _, r := range rows {
				pID := int32(0)
				if r.ProductID != nil {
					pID = *r.ProductID
				}
				visited[r.ProductUuid.String()] = true
				result = append(result, dto.ItemStockDTO{
					ProductID:         pID,
					ProductUUID:       r.ProductUuid.String(),
					Quantity:          r.Quantity,
					ReservedQuantity:  r.ReservedQuantity,
					AvailableQuantity: r.Quantity - r.ReservedQuantity,
				})
			}
		}
	}

	if len(productIDs) > 0 {
		rows, err := s.repo.GetStockByProductIDs(ctx, productIDs)
		if err != nil {
			return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to get stock by product IDs", err)
		}
		for _, r := range rows {
			if visited[r.ProductUuid.String()] {
				continue
			}
			pID := int32(0)
			if r.ProductID != nil {
				pID = *r.ProductID
			}
			result = append(result, dto.ItemStockDTO{
				ProductID:         pID,
				ProductUUID:       r.ProductUuid.String(),
				Quantity:          r.Quantity,
				ReservedQuantity:  r.ReservedQuantity,
				AvailableQuantity: r.Quantity - r.ReservedQuantity,
			})
		}
	}

	return result, nil
}

func (s *inventoryService) GetVariantStock(ctx context.Context, variantUUIDs []string) ([]dto.ItemStockDTO, error) {
	if len(variantUUIDs) == 0 {
		return nil, nil
	}
	uuids := make([]uuid.UUID, 0, len(variantUUIDs))
	for _, uStr := range variantUUIDs {
		if u, err := uuid.Parse(uStr); err == nil {
			uuids = append(uuids, u)
		}
	}
	if len(uuids) == 0 {
		return nil, nil
	}
	rows, err := s.repo.GetStockByVariantUUIDs(ctx, uuids)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to get stock by variant UUIDs", err)
	}
	result := make([]dto.ItemStockDTO, 0, len(rows))
	for _, r := range rows {
		pID := int32(0)
		if r.ProductID != nil {
			pID = *r.ProductID
		}
		result = append(result, dto.ItemStockDTO{
			ProductID:         pID,
			ProductUUID:       r.ProductUuid.String(),
			VariantUUID:       fromPgUUID(r.VariantUuid),
			Quantity:          r.Quantity,
			ReservedQuantity:  r.ReservedQuantity,
			AvailableQuantity: r.Quantity - r.ReservedQuantity,
		})
	}
	return result, nil
}

// ListLowStockProducts returns the products with the lowest available stock
// (available = quantity - reserved) at or below the threshold, plus the total
// number of products matching the threshold. Consumed by analytics alerts.
func (s *inventoryService) ListLowStockProducts(ctx context.Context, threshold, limit int32) ([]dto.ItemStockDTO, int64, error) {
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.repo.ListLowStockProducts(ctx, threshold, limit)
	if err != nil {
		return nil, 0, utils.WrapError(utils.ErrCodeInternal, "Failed to list low stock products", err)
	}
	total, err := s.repo.CountLowStockProducts(ctx, threshold)
	if err != nil {
		return nil, 0, utils.WrapError(utils.ErrCodeInternal, "Failed to count low stock products", err)
	}

	items := make([]dto.ItemStockDTO, 0, len(rows))
	for _, r := range rows {
		pID := int32(0)
		if r.ProductID != nil {
			pID = *r.ProductID
		}
		items = append(items, dto.ItemStockDTO{
			ProductID:         pID,
			ProductUUID:       r.ProductUuid.String(),
			Quantity:          0,
			ReservedQuantity:  0,
			AvailableQuantity: r.AvailableQuantity,
		})
	}
	return items, total, nil
}

func (s *inventoryService) AdjustStock(
	ctx context.Context,
	actorUUID *uuid.UUID,
	actorName *string,
	input dto.AdjustStockInput,
) (*dto.StockMovementDTO, error) {
	productUUID, err := uuid.Parse(input.ProductUUID)
	if err != nil {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "Invalid product UUID format")
	}

	var variantUUID *uuid.UUID
	if input.VariantUUID != nil && *input.VariantUUID != "" {
		parsedV, vErr := uuid.Parse(*input.VariantUUID)
		if vErr != nil {
			return nil, utils.NewError(utils.ErrCodeBadRequest, "Invalid variant UUID format")
		}
		variantUUID = &parsedV
	}

	if input.TargetQuantity == nil && input.QuantityChange == 0 {
		return nil, utils.NewError(utils.ErrCodeBadRequest, "Either target_quantity or non-zero quantity_change is required")
	}

	// Idempotency: a caller-supplied reference means a retry must not apply the
	// delta twice. Return the movement already recorded for that reference.
	// Only INITIAL_STOCK honours it; other change types keep the manual path.
	refID := ""
	if input.ChangeType == "INITIAL_STOCK" && input.ReferenceID != nil && *input.ReferenceID != "" {
		refID = *input.ReferenceID
		if existing, gErr := s.getMovementByRef(ctx, "INITIAL_STOCK", refID, productUUID, variantUUID); gErr == nil && existing.MovementID > 0 {
			logger.Log.Info().Str("reference_id", refID).Str("product_uuid", productUUID.String()).Msg("Idempotent stock adjustment hit")
			return s.movementToDTO(ctx, &existing), nil
		}
	}

	tx, err := s.dbPool.Begin(ctx)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to start transaction", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var stockRow sqlc.InventoryStock
	if variantUUID != nil {
		stockRow, err = s.repo.GetStockByVariantUUID(ctx, productUUID, *variantUUID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				createdRow, createErr := s.repo.UpsertVariantStockMetadata(ctx, tx, sqlc.UpsertVariantStockMetadataParams{
					ProductUuid: productUUID,
					VariantUuid: toPgUUID(variantUUID),
					ProductID:   input.ProductID,
					Quantity:    0,
				})
				if createErr != nil {
					return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to initialize variant stock row", createErr)
				}
				stockRow = createdRow
			} else {
				return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to fetch variant stock", err)
			}
		}
	} else {
		stockRow, err = s.repo.GetStockByUUID(ctx, productUUID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				createdRow, createErr := s.repo.UpsertStockMetadata(ctx, tx, sqlc.UpsertStockMetadataParams{
					ProductUuid: productUUID,
					ProductID:   input.ProductID,
					Quantity:    0,
				})
				if createErr != nil {
					return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to initialize product stock row", createErr)
				}
				stockRow = createdRow
			} else {
				return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to fetch stock", err)
			}
		}
	}

	currentStock := stockRow.Quantity
	// Absolute-set path: one UPDATE decides the final value inside this
	// transaction, so two concurrent admins cannot lose each other's change.
	if input.TargetQuantity != nil {
		var updatedRow sqlc.InventoryStock
		var aErr error
		if variantUUID != nil {
			updatedRow, aErr = s.repo.SetVariantStockQuantity(ctx, tx, productUUID, *variantUUID, *input.TargetQuantity)
		} else {
			updatedRow, aErr = s.repo.SetStockQuantity(ctx, tx, productUUID, *input.TargetQuantity)
		}
		if aErr != nil {
			var pgErr *pgconn.PgError
			if errors.As(aErr, &pgErr) && pgErr.Code == "23514" {
				return nil, utils.NewError(utils.ErrCodeBadRequest, "target quantity cannot be negative")
			}
			return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to set stock", aErr)
		}
		change := updatedRow.Quantity - currentStock
		if change == 0 {
			if commitErr := tx.Commit(ctx); commitErr != nil {
				return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to commit stock initialization", commitErr)
			}
			return s.movementToDTO(ctx, &sqlc.StockMovement{
				ProductID:     stockRow.ProductID,
				ProductUuid:   productUUID,
				VariantUuid:   toPgUUID(variantUUID),
				ChangeType:    input.ChangeType,
				ReferenceType: ptr("manual"),
				StockBefore:   currentStock,
				StockAfter:    currentStock,
			}), nil
		}
		return s.recordAdjustment(ctx, tx, stockRow, productUUID, variantUUID, currentStock, updatedRow.Quantity, actorUUID, actorName, input, refID)
	}

	newStock := currentStock + input.QuantityChange
	if newStock < 0 {
		return nil, utils.NewError(
			utils.ErrCodeBadRequest,
			fmt.Sprintf("Cannot adjust stock below zero (current: %d, adjustment: %d)", currentStock, input.QuantityChange),
		)
	}

	var updatedRow sqlc.InventoryStock
	if variantUUID != nil {
		updatedRow, err = s.repo.AdjustVariantStockByUUID(ctx, tx, productUUID, *variantUUID, input.QuantityChange)
	} else {
		updatedRow, err = s.repo.AdjustStockByUUID(ctx, tx, productUUID, input.QuantityChange)
	}
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to adjust stock", err)
	}
	return s.recordAdjustment(ctx, tx, stockRow, productUUID, variantUUID, currentStock, updatedRow.Quantity, actorUUID, actorName, input, refID)
}

// ptr is a local helper so literal pointers stay readable inline.
func ptr[T any](v T) *T { return &v }

// recordAdjustment writes the movement row, commits, and emits the low-stock
// alert. Shared by the delta and absolute-set paths so both produce identical
// side effects.
func (s *inventoryService) recordAdjustment(
	ctx context.Context,
	tx pgx.Tx,
	stockRow sqlc.InventoryStock,
	productUUID uuid.UUID,
	variantUUID *uuid.UUID,
	currentStock int32,
	newStock int32,
	actorUUID *uuid.UUID,
	actorName *string,
	input dto.AdjustStockInput,
	refID string,
) (*dto.StockMovementDTO, error) {
	refType := "manual"
	var referenceID *string
	if refID != "" {
		refType = "INITIAL_STOCK"
		referenceID = &refID
	}
	movement, err := s.repo.CreateStockMovement(ctx, tx, sqlc.CreateStockMovementParams{
		ProductID:      stockRow.ProductID,
		ProductUuid:    productUUID,
		VariantUuid:    toPgUUID(variantUUID),
		ChangeType:     input.ChangeType,
		QuantityChange: newStock - currentStock,
		StockBefore:    currentStock,
		StockAfter:     newStock,
		ReferenceID:    referenceID,
		ReferenceType:  &refType,
		ActorID:        nil,
		ActorUuid:      toPgUUID(actorUUID),
		ActorName:      actorName,
		Note:           input.Note,
	})
	if err != nil {
		// Concurrent retry already recorded this reference: treat as success.
		var pgErr *pgconn.PgError
		if refID != "" && errors.As(err, &pgErr) && pgErr.Code == "23505" {
			logger.Log.Info().Str("reference_id", refID).Msg("Stock adjustment race lost; returning existing movement")
			if existing, gErr := s.getMovementByRef(ctx, refType, refID, productUUID, variantUUID); gErr == nil && existing.MovementID > 0 {
				return s.movementToDTO(ctx, &existing), nil
			}
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to record adjustment movement", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to commit adjustment", err)
	}

	// Trigger low stock alert if inventory drops to or below threshold.
	// The catalog owns the product name; the alert carries identifiers.
	if s.broker != nil && newStock <= 5 {
		pID := int32(0)
		if stockRow.ProductID != nil {
			pID = *stockRow.ProductID
		}
		payload := map[string]any{
			"product_id":   pID,
			"product_uuid": productUUID.String(),
			"stock":        newStock,
		}
		if variantUUID != nil {
			payload["variant_uuid"] = variantUUID.String()
		}
		if err := s.broker.PublishTopic(ctx, events.RoutingKeyInventoryStockLow, payload); err != nil {
			logger.Log.Warn().Err(err).Msg("Failed to publish stock low event")
		}
	}

	return s.movementToDTO(ctx, &movement), nil
}

// movementToDTO builds the response from a recorded movement. The movement row
// is the whole contract: product name/SKU/image belong to the catalog.
func (s *inventoryService) movementToDTO(_ context.Context, m *sqlc.StockMovement) *dto.StockMovementDTO {
	return &dto.StockMovementDTO{
		MovementID:     m.MovementID,
		MovementUUID:   m.MovementUuid.String(),
		ProductID:      m.ProductID,
		ProductUUID:    m.ProductUuid.String(),
		VariantUUID:    fromPgUUID(m.VariantUuid),
		ChangeType:     m.ChangeType,
		QuantityChange: m.QuantityChange,
		StockBefore:    m.StockBefore,
		StockAfter:     m.StockAfter,
		ReferenceID:    m.ReferenceID,
		ReferenceType:  m.ReferenceType,
		ActorID:        m.ActorID,
		ActorUUID:      fromPgUUID(m.ActorUuid),
		ActorName:      m.ActorName,
		Note:           m.Note,
		CreatedAt:      m.CreatedAt,
	}
}

func (s *inventoryService) ListStockMovements(ctx context.Context, params dto.GetStockMovementsParam) ([]dto.StockMovementDTO, int64, error) {
	page := params.Page
	if page < 1 {
		page = 1
	}
	limit := params.Limit
	if limit < 1 || limit > 100 {
		limit = 10
	}
	offset := int32((page - 1) * limit)

	var productUUIDParam pgtype.UUID
	if params.ProductUUID != nil && *params.ProductUUID != "" {
		if parsed, err := uuid.Parse(*params.ProductUUID); err == nil {
			productUUIDParam = pgtype.UUID{Bytes: parsed, Valid: true}
		}
	}

	var variantUUIDParam pgtype.UUID
	if params.VariantUUID != nil && *params.VariantUUID != "" {
		if parsed, err := uuid.Parse(*params.VariantUUID); err == nil {
			variantUUIDParam = pgtype.UUID{Bytes: parsed, Valid: true}
		}
	}

	var fromDateParam pgtype.Timestamptz
	if params.FromDate != nil && *params.FromDate != "" {
		if t, err := time.Parse(time.RFC3339, *params.FromDate); err == nil {
			fromDateParam = pgtype.Timestamptz{Time: t, Valid: true}
		} else if t, err := time.Parse("2006-01-02", *params.FromDate); err == nil {
			fromDateParam = pgtype.Timestamptz{Time: t, Valid: true}
		}
	}

	var toDateParam pgtype.Timestamptz
	if params.ToDate != nil && *params.ToDate != "" {
		if t, err := time.Parse(time.RFC3339, *params.ToDate); err == nil {
			toDateParam = pgtype.Timestamptz{Time: t, Valid: true}
		} else if t, err := time.Parse("2006-01-02", *params.ToDate); err == nil {
			toDateParam = pgtype.Timestamptz{Time: t.Add(24*time.Hour - time.Nanosecond), Valid: true}
		}
	}

	count, err := s.repo.CountStockMovements(ctx, sqlc.CountStockMovementsParams{
		ProductUuid: productUUIDParam,
		VariantUuid: variantUUIDParam,
		ChangeType:  params.ChangeType,
		FromDate:    fromDateParam,
		ToDate:      toDateParam,
		Search:      params.Search,
	})
	if err != nil {
		return nil, 0, utils.WrapError(utils.ErrCodeInternal, "Failed to count stock movements", err)
	}

	rows, err := s.repo.ListStockMovements(ctx, sqlc.ListStockMovementsParams{
		ProductUuid: productUUIDParam,
		VariantUuid: variantUUIDParam,
		ChangeType:  params.ChangeType,
		FromDate:    fromDateParam,
		ToDate:      toDateParam,
		Search:      params.Search,
		Limit:       int32(limit),
		Offset:      offset,
	})
	if err != nil {
		return nil, 0, utils.WrapError(utils.ErrCodeInternal, "Failed to list stock movements", err)
	}

	dtos := make([]dto.StockMovementDTO, len(rows))
	for i, r := range rows {
		dtos[i] = dto.StockMovementDTO{
			MovementID:     r.MovementID,
			MovementUUID:   r.MovementUuid.String(),
			ProductID:      r.ProductID,
			ProductUUID:    r.ProductUuid.String(),
			VariantUUID:    fromPgUUID(r.VariantUuid),
			ChangeType:     r.ChangeType,
			QuantityChange: r.QuantityChange,
			StockBefore:    r.StockBefore,
			StockAfter:     r.StockAfter,
			ReferenceID:    r.ReferenceID,
			ReferenceType:  r.ReferenceType,
			ActorID:        r.ActorID,
			ActorUUID:      fromPgUUID(r.ActorUuid),
			ActorName:      r.ActorName,
			Note:           r.Note,
			CreatedAt:      r.CreatedAt,
		}
	}

	return dtos, count, nil
}
