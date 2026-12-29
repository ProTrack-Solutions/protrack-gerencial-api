-- +goose Up
ALTER TABLE companies
    ADD COLUMN is_whatsapp     BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN is_excess_usage BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE companies
    DROP COLUMN IF EXISTS is_whatsapp,
    DROP COLUMN IF EXISTS is_excess_usage;
