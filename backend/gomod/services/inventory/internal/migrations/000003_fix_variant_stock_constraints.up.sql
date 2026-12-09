-- Fix unique constraints so a product can have multiple variant stock rows
-- and an order containing multiple variants of the same product does not
-- collide on product-level stock_movements idempotency indexes.

ALTER TABLE inventory_stocks
    DROP CONSTRAINT IF EXISTS inventory_stocks_product_uuid_key;

DROP INDEX IF EXISTS uq_stock_movements_idempotency_uuid;
CREATE UNIQUE INDEX IF NOT EXISTS uq_stock_movements_idempotency_uuid
    ON stock_movements (reference_type, reference_id, product_uuid)
    WHERE reference_id IS NOT NULL
      AND reference_type IS NOT NULL
      AND variant_uuid IS NULL;

DROP INDEX IF EXISTS uq_stock_movements_idempotency_id;
CREATE UNIQUE INDEX IF NOT EXISTS uq_stock_movements_idempotency_id
    ON stock_movements (reference_type, reference_id, product_id)
    WHERE reference_id IS NOT NULL
      AND reference_type IS NOT NULL
      AND product_id IS NOT NULL
      AND variant_uuid IS NULL;
