-- Add flash sale reference column to orders.order_items (Phase 2.2)
SET search_path TO orders, public;

ALTER TABLE orders.order_items
    ADD COLUMN IF NOT EXISTS order_item_flash_sale_uuid UUID;

CREATE INDEX IF NOT EXISTS idx_order_items_flash_sale_uuid
    ON orders.order_items (order_item_flash_sale_uuid)
    WHERE order_item_flash_sale_uuid IS NOT NULL;
