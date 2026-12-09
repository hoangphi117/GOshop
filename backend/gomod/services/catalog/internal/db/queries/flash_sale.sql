-- =============================================================================
-- FLASH SALES
-- =============================================================================

-- name: CreateFlashSale :one
INSERT INTO flash_sales (
    title,
    starts_at,
    ends_at,
    status
) VALUES ($1, $2, $3, $4)
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at;

-- name: GetFlashSaleByUUID :one
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE uuid = $1;

-- name: GetFlashSaleByID :one
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE id = $1;

-- name: GetActiveFlashSale :one
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE status IN ('scheduled', 'active')
  AND starts_at <= now()
  AND ends_at > now()
ORDER BY starts_at ASC, id ASC
LIMIT 1;

-- name: ListFlashSales :many
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE ($1::text = '' OR status = $1)
ORDER BY starts_at DESC, id DESC
LIMIT $2 OFFSET $3;

-- name: CountFlashSales :one
SELECT COUNT(*)
FROM flash_sales
WHERE ($1::text = '' OR status = $1);

-- name: UpdateFlashSale :one
UPDATE flash_sales
SET title = $2,
    starts_at = $3,
    ends_at = $4,
    updated_at = now()
WHERE uuid = $1 AND status = 'scheduled'
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at;

-- name: UpdateFlashSaleStatus :one
UPDATE flash_sales
SET status = $2,
    updated_at = now()
WHERE uuid = $1
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at;

-- name: DeleteFlashSale :execrows
DELETE FROM flash_sales
WHERE uuid = $1 AND status = 'scheduled';

-- name: TransitionScheduledToActive :many
UPDATE flash_sales
SET status = 'active',
    updated_at = now()
WHERE status = 'scheduled'
  AND starts_at <= now()
  AND ends_at > now()
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at;

-- name: TransitionActiveToEnded :many
UPDATE flash_sales
SET status = 'ended',
    updated_at = now()
WHERE status IN ('scheduled', 'active')
  AND ends_at <= now()
RETURNING id, uuid, title, starts_at, ends_at, status, created_at, updated_at;

-- name: ListFlashSalesReadyForPurge :many
SELECT id, uuid, title, starts_at, ends_at, status, created_at, updated_at
FROM flash_sales
WHERE status IN ('ended', 'cancelled')
  AND ends_at <= now() - INTERVAL '24 hours'
ORDER BY ends_at ASC
LIMIT $1;

-- =============================================================================
-- FLASH SALE ITEMS
-- =============================================================================

-- name: CreateFlashSaleItem :one
INSERT INTO flash_sale_items (
    flash_sale_id,
    product_uuid,
    variant_uuid,
    sale_price,
    quota,
    per_user_limit
) VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, flash_sale_id, product_uuid, variant_uuid, sale_price, quota, sold_count, per_user_limit;

-- name: ListFlashSaleItemsBySaleID :many
SELECT id, flash_sale_id, product_uuid, variant_uuid, sale_price, quota, sold_count, per_user_limit
FROM flash_sale_items
WHERE flash_sale_id = $1
ORDER BY id ASC;

-- name: DeleteFlashSaleItemsBySaleID :exec
DELETE FROM flash_sale_items
WHERE flash_sale_id = $1;

-- name: FindOverlappingFlashSaleItems :many
SELECT i.id, i.flash_sale_id, i.product_uuid, i.variant_uuid, i.sale_price, i.quota, i.sold_count, i.per_user_limit
FROM flash_sale_items i
JOIN flash_sales fs ON fs.id = i.flash_sale_id
WHERE fs.status <> 'cancelled'
  AND ($1::int = 0 OR fs.id <> $1)
  AND fs.starts_at < $3
  AND fs.ends_at > $2
  AND i.product_uuid = ANY($4::uuid[]);

-- name: CountFlashSaleSalesBySaleID :one
SELECT COUNT(*)
FROM flash_sale_sales s
JOIN flash_sale_items i ON i.id = s.flash_sale_item_id
WHERE i.flash_sale_id = $1;

-- =============================================================================
-- FLASH SALE SALES LEDGER (IDEMPOTENT SOLD_COUNT)
-- =============================================================================

-- name: InsertFlashSaleSaleSold :one
INSERT INTO flash_sale_sales (
    order_uuid,
    flash_sale_item_id,
    qty,
    state
) VALUES ($1, $2, $3, 'sold')
ON CONFLICT (order_uuid, flash_sale_item_id) DO NOTHING
RETURNING order_uuid, flash_sale_item_id, qty, state, created_at, updated_at;

-- name: ReleaseFlashSaleSale :one
UPDATE flash_sale_sales
SET state = 'released',
    updated_at = now()
WHERE order_uuid = $1
  AND flash_sale_item_id = $2
  AND state = 'sold'
RETURNING order_uuid, flash_sale_item_id, qty, state, created_at, updated_at;

-- name: IncrementFlashSaleItemSoldCount :exec
UPDATE flash_sale_items
SET sold_count = sold_count + $2
WHERE id = $1;

-- name: DecrementFlashSaleItemSoldCount :exec
UPDATE flash_sale_items
SET sold_count = GREATEST(0, sold_count - $2)
WHERE id = $1;

-- name: ListFlashSaleItemSoldSumsBySaleID :many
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
ORDER BY i.id ASC;
