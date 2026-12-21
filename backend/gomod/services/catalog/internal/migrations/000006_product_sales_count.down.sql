DROP TABLE IF EXISTS product_sales_ledger;
DROP INDEX IF EXISTS idx_products_sales_count;
ALTER TABLE products DROP COLUMN IF EXISTS product_sales_count;
