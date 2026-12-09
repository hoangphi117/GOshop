DROP INDEX IF EXISTS uq_stock_movements_idempotency_uuid;
CREATE UNIQUE INDEX IF NOT EXISTS uq_stock_movements_idempotency_uuid
    ON stock_movements (reference_type, reference_id, product_uuid)
    WHERE reference_id IS NOT NULL AND reference_type IS NOT NULL;

DROP INDEX IF EXISTS uq_stock_movements_idempotency_id;
CREATE UNIQUE INDEX IF NOT EXISTS uq_stock_movements_idempotency_id
    ON stock_movements (reference_type, reference_id, product_id)
    WHERE reference_id IS NOT NULL AND reference_type IS NOT NULL AND product_id IS NOT NULL;
