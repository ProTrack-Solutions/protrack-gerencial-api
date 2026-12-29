-- +goose Up
CREATE TYPE unit_of_measure AS ENUM ('UN', 'KG', 'G', 'L', 'ML');

ALTER TABLE products
    ADD COLUMN unit unit_of_measure NOT NULL DEFAULT 'UN',
    ADD COLUMN sell_in_bulk BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE products
    ALTER COLUMN quantity DROP NOT NULL,
    ALTER COLUMN quantity DROP DEFAULT;

ALTER TABLE products
    ADD CONSTRAINT chk_quantity_required_when_not_bulk
    CHECK (sell_in_bulk = TRUE OR quantity IS NOT NULL);

-- +goose Down
ALTER TABLE products
    DROP CONSTRAINT IF EXISTS chk_quantity_required_when_not_bulk;

UPDATE products SET quantity = 0 WHERE quantity IS NULL;

ALTER TABLE products
    ALTER COLUMN quantity SET DEFAULT 0,
    ALTER COLUMN quantity SET NOT NULL;

ALTER TABLE products
    DROP COLUMN IF EXISTS sell_in_bulk,
    DROP COLUMN IF EXISTS unit;

DROP TYPE IF EXISTS unit_of_measure;
