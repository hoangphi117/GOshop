DROP TABLE IF EXISTS flash_sale_sales;
DROP TABLE IF EXISTS flash_sale_items;
DROP TRIGGER IF EXISTS set_flash_sales_updated_at ON flash_sales;
DROP FUNCTION IF EXISTS update_flash_sales_updated_at();
DROP TABLE IF EXISTS flash_sales;
