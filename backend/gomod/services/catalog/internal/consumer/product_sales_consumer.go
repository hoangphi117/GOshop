package consumer

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"goshop/contracts/events"
	"goshop/shared/pkg/cache"
)

// ProductSalesTracker maintains denormalized products.product_sales_count
// synchronized with order.created and order.cancelled events (idempotent by PK).
type ProductSalesTracker struct {
	pool  *pgxpool.Pool
	cache cache.RedisCacheService
}

func NewProductSalesTracker(pool *pgxpool.Pool, cacheSvc cache.RedisCacheService) *ProductSalesTracker {
	return &ProductSalesTracker{pool: pool, cache: cacheSvc}
}

func (t *ProductSalesTracker) ApplyOrderCreated(ctx context.Context, evt events.OrderCreatedEvent) error {
	if t == nil || t.pool == nil || len(evt.Items) == 0 {
		return nil
	}
	orderUUID, err := uuid.Parse(strings.TrimSpace(evt.OrderUUID))
	if err != nil {
		return nil
	}

	qtyByProductID := make(map[int32]int32)
	for _, it := range evt.Items {
		if it.Quantity <= 0 {
			continue
		}
		pid := it.ProductID
		if pid <= 0 && strings.TrimSpace(it.ProductUUID) != "" {
			if pUUID, parseErr := uuid.Parse(strings.TrimSpace(it.ProductUUID)); parseErr == nil {
				_ = t.pool.QueryRow(ctx, `SELECT product_id FROM products WHERE product_uuid = $1`, pUUID).Scan(&pid)
			}
		}
		if pid > 0 {
			qtyByProductID[pid] += it.Quantity
		}
	}
	if len(qtyByProductID) == 0 {
		return nil
	}

	tx, err := t.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	updated := false
	for pid, qty := range qtyByProductID {
		var insertedQty int32
		err := tx.QueryRow(ctx, `
			INSERT INTO product_sales_ledger (order_uuid, product_id, quantity, status)
			VALUES ($1, $2, $3, 'sold')
			ON CONFLICT (order_uuid, product_id) DO NOTHING
			RETURNING quantity
		`, orderUUID, pid, qty).Scan(&insertedQty)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE products
			SET product_sales_count = product_sales_count + $1
			WHERE product_id = $2
		`, insertedQty, pid); err != nil {
			return err
		}
		updated = true
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if updated && t.cache != nil {
		_ = t.cache.Clear("catalog:products:*")
	}
	return nil
}

func (t *ProductSalesTracker) ApplyOrderCancelled(ctx context.Context, evt events.OrderCancelledEvent) error {
	if t == nil || t.pool == nil || len(evt.Items) == 0 {
		return nil
	}
	orderUUID, err := uuid.Parse(strings.TrimSpace(evt.OrderUUID))
	if err != nil {
		return nil
	}

	seen := make(map[int32]struct{})
	for _, it := range evt.Items {
		pid := it.ProductID
		if pid <= 0 && strings.TrimSpace(it.ProductUUID) != "" {
			if pUUID, parseErr := uuid.Parse(strings.TrimSpace(it.ProductUUID)); parseErr == nil {
				_ = t.pool.QueryRow(ctx, `SELECT product_id FROM products WHERE product_uuid = $1`, pUUID).Scan(&pid)
			}
		}
		if pid > 0 {
			seen[pid] = struct{}{}
		}
	}
	if len(seen) == 0 {
		return nil
	}

	tx, err := t.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	updated := false
	for pid := range seen {
		var releasedQty int32
		err := tx.QueryRow(ctx, `
			UPDATE product_sales_ledger
			SET status = 'cancelled', updated_at = now()
			WHERE order_uuid = $1 AND product_id = $2 AND status = 'sold'
			RETURNING quantity
		`, orderUUID, pid).Scan(&releasedQty)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE products
			SET product_sales_count = GREATEST(0, product_sales_count - $1)
			WHERE product_id = $2
		`, releasedQty, pid); err != nil {
			return err
		}
		updated = true
	}

	if err := tx.Commit(ctx); err != nil {
		return err
	}
	if updated && t.cache != nil {
		_ = t.cache.Clear("catalog:products:*")
	}
	return nil
}
