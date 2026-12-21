ALTER TABLE products
ADD COLUMN IF NOT EXISTS product_sales_count INT DEFAULT 0 NOT NULL;

CREATE INDEX IF NOT EXISTS idx_products_sales_count
ON products(product_deleted_at, product_status, product_sales_count DESC);

CREATE TABLE IF NOT EXISTS product_sales_ledger (
    order_uuid  UUID NOT NULL,
    product_id  INT NOT NULL REFERENCES products(product_id) ON DELETE CASCADE,
    quantity    INT NOT NULL CHECK (quantity > 0),
    status      TEXT NOT NULL DEFAULT 'sold' CHECK (status IN ('sold', 'cancelled')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (order_uuid, product_id)
);
