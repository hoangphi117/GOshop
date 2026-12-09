// Hand-written to match sqlc v1.31.1 conventions.
// Source: flash_sale.sql

package sqlc

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func scanFlashSale(row pgx.Row) (FlashSale, error) {
	var fs FlashSale
	err := row.Scan(
		&fs.ID,
		&fs.Uuid,
		&fs.Title,
		&fs.StartsAt,
		&fs.EndsAt,
		&fs.Status,
		&fs.CreatedAt,
		&fs.UpdatedAt,
	)
	return fs, err
}

func scanFlashSaleItems(rows pgx.Rows) ([]FlashSaleItem, error) {
	items := []FlashSaleItem{}
	for rows.Next() {
		var it FlashSaleItem
		var vUUID pgtype.UUID
		if err := rows.Scan(
			&it.ID,
			&it.FlashSaleID,
			&it.ProductUuid,
			&vUUID,
			&it.SalePrice,
			&it.Quota,
			&it.SoldCount,
			&it.PerUserLimit,
		); err != nil {
			return nil, err
		}
		if vUUID.Valid {
			u := uuid.UUID(vUUID.Bytes)
			it.VariantUuid = &u
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func scanFlashSales(rows pgx.Rows) ([]FlashSale, error) {
	items := []FlashSale{}
	for rows.Next() {
		fs, err := scanFlashSale(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, fs)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func toNullableUUID(u *uuid.UUID) pgtype.UUID {
	if u == nil || *u == uuid.Nil {
		return pgtype.UUID{Valid: false}
	}
	return pgtype.UUID{Bytes: *u, Valid: true}
}

// =============================================================================
// FLASH SALES
// =============================================================================

const createFlashSale = `-- name: CreateFlashSale :one
INSERT INTO flash_sales (
    title,
    starts_at,
    ends_at,
    status
) VALUES ($1, $2, $3, $4)
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at
`

type CreateFlashSaleParams struct {
	Title    string    `json:"title"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Status   string    `json:"status"`
}

func (q *Queries) CreateFlashSale(ctx context.Context, arg CreateFlashSaleParams) (FlashSale, error) {
	row := q.db.QueryRow(ctx, createFlashSale, arg.Title, arg.StartsAt, arg.EndsAt, arg.Status)
	return scanFlashSale(row)
}

const getFlashSaleByUUID = `-- name: GetFlashSaleByUUID :one
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE uuid = $1
`

func (q *Queries) GetFlashSaleByUUID(ctx context.Context, saleUUID uuid.UUID) (FlashSale, error) {
	return scanFlashSale(q.db.QueryRow(ctx, getFlashSaleByUUID, saleUUID))
}

const getFlashSaleByID = `-- name: GetFlashSaleByID :one
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE id = $1
`

func (q *Queries) GetFlashSaleByID(ctx context.Context, id int32) (FlashSale, error) {
	return scanFlashSale(q.db.QueryRow(ctx, getFlashSaleByID, id))
}

const getActiveFlashSale = `-- name: GetActiveFlashSale :one
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE status IN ('scheduled', 'active')
  AND starts_at <= now()
  AND ends_at > now()
ORDER BY starts_at ASC, id ASC
LIMIT 1
`

func (q *Queries) GetActiveFlashSale(ctx context.Context) (FlashSale, error) {
	return scanFlashSale(q.db.QueryRow(ctx, getActiveFlashSale))
}

const listFlashSales = `-- name: ListFlashSales :many
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE ($1::text = '' OR status = $1)
ORDER BY starts_at DESC, id DESC
LIMIT $2 OFFSET $3
`

type ListFlashSalesParams struct {
	Status string `json:"status"`
	Limit  int32  `json:"limit"`
	Offset int32  `json:"offset"`
}

func (q *Queries) ListFlashSales(ctx context.Context, arg ListFlashSalesParams) ([]FlashSale, error) {
	rows, err := q.db.Query(ctx, listFlashSales, arg.Status, arg.Limit, arg.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFlashSales(rows)
}

const countFlashSales = `-- name: CountFlashSales :one
SELECT COUNT(*)
FROM flash_sales
WHERE ($1::text = '' OR status = $1)
`

func (q *Queries) CountFlashSales(ctx context.Context, status string) (int64, error) {
	var count int64
	err := q.db.QueryRow(ctx, countFlashSales, status).Scan(&count)
	return count, err
}

const updateFlashSale = `-- name: UpdateFlashSale :one
UPDATE flash_sales
SET title = $2,
    starts_at = $3,
    ends_at = $4,
    updated_at = now()
WHERE uuid = $1 AND status = 'scheduled'
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at
`

type UpdateFlashSaleParams struct {
	Uuid     uuid.UUID `json:"uuid"`
	Title    string    `json:"title"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

func (q *Queries) UpdateFlashSale(ctx context.Context, arg UpdateFlashSaleParams) (FlashSale, error) {
	row := q.db.QueryRow(ctx, updateFlashSale, arg.Uuid, arg.Title, arg.StartsAt, arg.EndsAt)
	return scanFlashSale(row)
}

const updateFlashSaleStatus = `-- name: UpdateFlashSaleStatus :one
UPDATE flash_sales
SET status = $2,
    updated_at = now()
WHERE uuid = $1
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at
`

type UpdateFlashSaleStatusParams struct {
	Uuid   uuid.UUID `json:"uuid"`
	Status string    `json:"status"`
}

func (q *Queries) UpdateFlashSaleStatus(ctx context.Context, arg UpdateFlashSaleStatusParams) (FlashSale, error) {
	row := q.db.QueryRow(ctx, updateFlashSaleStatus, arg.Uuid, arg.Status)
	return scanFlashSale(row)
}

const deleteFlashSale = `-- name: DeleteFlashSale :execrows
DELETE FROM flash_sales
WHERE uuid = $1 AND status = 'scheduled'
`

func (q *Queries) DeleteFlashSale(ctx context.Context, saleUUID uuid.UUID) (int64, error) {
	res, err := q.db.Exec(ctx, deleteFlashSale, saleUUID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected(), nil
}

const transitionScheduledToActive = `-- name: TransitionScheduledToActive :many
UPDATE flash_sales
SET status = 'active',
    updated_at = now()
WHERE status = 'scheduled'
  AND starts_at <= now()
  AND ends_at > now()
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at
`

func (q *Queries) TransitionScheduledToActive(ctx context.Context) ([]FlashSale, error) {
	rows, err := q.db.Query(ctx, transitionScheduledToActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFlashSales(rows)
}

const transitionActiveToEnded = `-- name: TransitionActiveToEnded :many
UPDATE flash_sales
SET status = 'ended',
    updated_at = now()
WHERE status IN ('scheduled', 'active')
  AND ends_at <= now()
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at
`

func (q *Queries) TransitionActiveToEnded(ctx context.Context) ([]FlashSale, error) {
	rows, err := q.db.Query(ctx, transitionActiveToEnded)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFlashSales(rows)
}

const listFlashSalesReadyForPurge = `-- name: ListFlashSalesReadyForPurge :many
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE status IN ('ended', 'cancelled')
  AND ends_at <= now() - INTERVAL '24 hours'
ORDER BY ends_at ASC
LIMIT $1
`

func (q *Queries) ListFlashSalesReadyForPurge(ctx context.Context, limit int32) ([]FlashSale, error) {
	rows, err := q.db.Query(ctx, listFlashSalesReadyForPurge, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFlashSales(rows)
}

// =============================================================================
// FLASH SALE ITEMS
// =============================================================================

const createFlashSaleItem = `-- name: CreateFlashSaleItem :one
INSERT INTO flash_sale_items (
    flash_sale_id,
    product_uuid,
    variant_uuid,
    sale_price,
    quota,
    per_user_limit
) VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, flash_sale_id, product_uuid, variant_uuid, sale_price, quota, sold_count, per_user_limit
`

type CreateFlashSaleItemParams struct {
	FlashSaleID  int32          `json:"flash_sale_id"`
	ProductUuid  uuid.UUID      `json:"product_uuid"`
	VariantUuid  *uuid.UUID     `json:"variant_uuid"`
	SalePrice    pgtype.Numeric `json:"sale_price"`
	Quota        int32          `json:"quota"`
	PerUserLimit int32          `json:"per_user_limit"`
}

func (q *Queries) CreateFlashSaleItem(ctx context.Context, arg CreateFlashSaleItemParams) (FlashSaleItem, error) {
	row := q.db.QueryRow(ctx, createFlashSaleItem,
		arg.FlashSaleID,
		arg.ProductUuid,
		toNullableUUID(arg.VariantUuid),
		arg.SalePrice,
		arg.Quota,
		arg.PerUserLimit,
	)
	var it FlashSaleItem
	var vUUID pgtype.UUID
	err := row.Scan(
		&it.ID,
		&it.FlashSaleID,
		&it.ProductUuid,
		&vUUID,
		&it.SalePrice,
		&it.Quota,
		&it.SoldCount,
		&it.PerUserLimit,
	)
	if vUUID.Valid {
		u := uuid.UUID(vUUID.Bytes)
		it.VariantUuid = &u
	}
	return it, err
}

const listFlashSaleItemsBySaleID = `-- name: ListFlashSaleItemsBySaleID :many
SELECT id, flash_sale_id, product_uuid, variant_uuid, sale_price, quota, sold_count, per_user_limit
FROM flash_sale_items
WHERE flash_sale_id = $1
ORDER BY id ASC
`

func (q *Queries) ListFlashSaleItemsBySaleID(ctx context.Context, flashSaleID int32) ([]FlashSaleItem, error) {
	rows, err := q.db.Query(ctx, listFlashSaleItemsBySaleID, flashSaleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFlashSaleItems(rows)
}

const deleteFlashSaleItemsBySaleID = `-- name: DeleteFlashSaleItemsBySaleID :exec
DELETE FROM flash_sale_items
WHERE flash_sale_id = $1
`

func (q *Queries) DeleteFlashSaleItemsBySaleID(ctx context.Context, flashSaleID int32) error {
	_, err := q.db.Exec(ctx, deleteFlashSaleItemsBySaleID, flashSaleID)
	return err
}

const findOverlappingFlashSaleItems = `-- name: FindOverlappingFlashSaleItems :many
SELECT i.id, i.flash_sale_id, i.product_uuid, i.variant_uuid, i.sale_price, i.quota, i.sold_count, i.per_user_limit
FROM flash_sale_items i
JOIN flash_sales fs ON fs.id = i.flash_sale_id
WHERE fs.status <> 'cancelled'
  AND ($1::int = 0 OR fs.id <> $1)
  AND fs.starts_at < $3
  AND fs.ends_at > $2
  AND i.product_uuid = ANY($4::uuid[])
`

type FindOverlappingFlashSaleItemsParams struct {
	ExcludeFlashSaleID int32       `json:"exclude_flash_sale_id"`
	StartsAt           time.Time   `json:"starts_at"`
	EndsAt             time.Time   `json:"ends_at"`
	ProductUuids       []uuid.UUID `json:"product_uuids"`
}

func (q *Queries) FindOverlappingFlashSaleItems(ctx context.Context, arg FindOverlappingFlashSaleItemsParams) ([]FlashSaleItem, error) {
	rows, err := q.db.Query(ctx, findOverlappingFlashSaleItems,
		arg.ExcludeFlashSaleID,
		arg.StartsAt,
		arg.EndsAt,
		arg.ProductUuids,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFlashSaleItems(rows)
}

const countFlashSaleSalesBySaleID = `-- name: CountFlashSaleSalesBySaleID :one
SELECT COUNT(*)
FROM flash_sale_sales s
JOIN flash_sale_items i ON i.id = s.flash_sale_item_id
WHERE i.flash_sale_id = $1
`

func (q *Queries) CountFlashSaleSalesBySaleID(ctx context.Context, flashSaleID int32) (int64, error) {
	var count int64
	err := q.db.QueryRow(ctx, countFlashSaleSalesBySaleID, flashSaleID).Scan(&count)
	return count, err
}

// =============================================================================
// FLASH SALE SALES LEDGER
// =============================================================================

const insertFlashSaleSaleSold = `-- name: InsertFlashSaleSaleSold :one
INSERT INTO flash_sale_sales (
    order_uuid,
    flash_sale_item_id,
    qty,
    state
) VALUES ($1, $2, $3, 'sold')
ON CONFLICT (order_uuid, flash_sale_item_id) DO NOTHING
RETURNING order_uuid, flash_sale_item_id, qty, state, created_at, updated_at
`

type InsertFlashSaleSaleSoldParams struct {
	OrderUuid       uuid.UUID `json:"order_uuid"`
	FlashSaleItemID int32     `json:"flash_sale_item_id"`
	Qty             int32     `json:"qty"`
}

func (q *Queries) InsertFlashSaleSaleSold(ctx context.Context, arg InsertFlashSaleSaleSoldParams) (FlashSaleSale, error) {
	row := q.db.QueryRow(ctx, insertFlashSaleSaleSold, arg.OrderUuid, arg.FlashSaleItemID, arg.Qty)
	var s FlashSaleSale
	err := row.Scan(&s.OrderUuid, &s.FlashSaleItemID, &s.Qty, &s.State, &s.CreatedAt, &s.UpdatedAt)
	return s, err
}

const releaseFlashSaleSale = `-- name: ReleaseFlashSaleSale :one
UPDATE flash_sale_sales
SET state = 'released',
    updated_at = now()
WHERE order_uuid = $1
  AND flash_sale_item_id = $2
  AND state = 'sold'
RETURNING order_uuid, flash_sale_item_id, qty, state, created_at, updated_at
`

type ReleaseFlashSaleSaleParams struct {
	OrderUuid       uuid.UUID `json:"order_uuid"`
	FlashSaleItemID int32     `json:"flash_sale_item_id"`
}

func (q *Queries) ReleaseFlashSaleSale(ctx context.Context, arg ReleaseFlashSaleSaleParams) (FlashSaleSale, error) {
	row := q.db.QueryRow(ctx, releaseFlashSaleSale, arg.OrderUuid, arg.FlashSaleItemID)
	var s FlashSaleSale
	err := row.Scan(&s.OrderUuid, &s.FlashSaleItemID, &s.Qty, &s.State, &s.CreatedAt, &s.UpdatedAt)
	return s, err
}

const incrementFlashSaleItemSoldCount = `-- name: IncrementFlashSaleItemSoldCount :exec
UPDATE flash_sale_items
SET sold_count = sold_count + $2
WHERE id = $1
`

type AdjustFlashSaleItemSoldCountParams struct {
	ID    int32 `json:"id"`
	Delta int32 `json:"delta"`
}

func (q *Queries) IncrementFlashSaleItemSoldCount(ctx context.Context, arg AdjustFlashSaleItemSoldCountParams) error {
	_, err := q.db.Exec(ctx, incrementFlashSaleItemSoldCount, arg.ID, arg.Delta)
	return err
}

const decrementFlashSaleItemSoldCount = `-- name: DecrementFlashSaleItemSoldCount :exec
UPDATE flash_sale_items
SET sold_count = GREATEST(0, sold_count - $2)
WHERE id = $1
`

func (q *Queries) DecrementFlashSaleItemSoldCount(ctx context.Context, arg AdjustFlashSaleItemSoldCountParams) error {
	_, err := q.db.Exec(ctx, decrementFlashSaleItemSoldCount, arg.ID, arg.Delta)
	return err
}

const listFlashSaleItemSoldSumsBySaleID = `-- name: ListFlashSaleItemSoldSumsBySaleID :many
SELECT i.id,
       i.flash_sale_id,
       i.product_uuid,
       i.variant_uuid,
       i.sale_price,
       i.quota,
       COALESCE(SUM(CASE WHEN s.state = 'sold' THEN s.qty ELSE 0 END), 0)::int AS ledger_sold_count,
       i.per_user_limit
FROM flash_sale_items i
LEFT JOIN flash_sale_sales s ON s.flash_sale_item_id = i.id
WHERE i.flash_sale_id = $1
GROUP BY i.id
ORDER BY i.id ASC
`

func (q *Queries) ListFlashSaleItemSoldSumsBySaleID(ctx context.Context, flashSaleID int32) ([]FlashSaleItem, error) {
	rows, err := q.db.Query(ctx, listFlashSaleItemSoldSumsBySaleID, flashSaleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanFlashSaleItems(rows)
}
