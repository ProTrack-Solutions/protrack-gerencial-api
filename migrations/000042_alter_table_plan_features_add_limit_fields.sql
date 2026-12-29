-- +goose Up
ALTER TABLE plan_features
    ADD COLUMN feature_key VARCHAR(100) NOT NULL DEFAULT 'unknown',
    ADD COLUMN limit_value INT;

-- +goose Down
ALTER TABLE plan_features
    DROP COLUMN IF EXISTS feature_key VARCHAR(100) NOT NULL,
    DROP COLUMN IF EXISTS limit_value INT;
