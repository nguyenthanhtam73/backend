ALTER TABLE skincare_products
    DROP COLUMN IF EXISTS usage_tip,
    DROP COLUMN IF EXISTS usage_time,
    DROP COLUMN IF EXISTS expires_at,
    DROP COLUMN IF EXISTS pao_months;
