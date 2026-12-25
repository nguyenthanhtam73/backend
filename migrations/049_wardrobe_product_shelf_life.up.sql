-- Optional shelf-life and usage fields on wardrobe products. All nullable with
-- no default, so existing rows are not rewritten.
-- Schema is also applied via GORM AutoMigrate in repository.AutoMigrate.

ALTER TABLE skincare_products
    ADD COLUMN IF NOT EXISTS pao_months INTEGER,
    ADD COLUMN IF NOT EXISTS expires_at DATE,
    ADD COLUMN IF NOT EXISTS usage_time VARCHAR(16),
    ADD COLUMN IF NOT EXISTS usage_tip TEXT;
