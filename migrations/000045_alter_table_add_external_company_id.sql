-- +goose Up
ALTER TABLE companies
    ADD COLUMN external_company_id VARCHAR(100) NOT NULL DEFAULT 'unknown';

-- +goose Down
ALTER TABLE companies
    DROP COLUMN IF EXISTS external_company_id VARCHAR(100) NOT NULL DEFAULT 'unknown';
