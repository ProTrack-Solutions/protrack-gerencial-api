-- +goose Up
ALTER TABLE products
    DROP CONSTRAINT IF EXISTS uq_product_name_per_company;

-- +goose Down
ALTER TABLE products
    ADD CONSTRAINT uq_product_name_per_company UNIQUE (company_id, name);
