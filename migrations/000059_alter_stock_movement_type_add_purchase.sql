-- +goose Up
-- Entradas por compra e seus estornos ganham tipo próprio no kardex.
-- Fica numa migration separada: valor novo de enum só pode ser usado depois do commit.
ALTER TYPE stock_movement_type ADD VALUE IF NOT EXISTS 'PURCHASE';
ALTER TYPE stock_movement_type ADD VALUE IF NOT EXISTS 'PURCHASE_REVERSAL';

-- +goose Down
-- O Postgres não remove valores de enum; as movimentações de compra viram ENTRY/ADJUSTMENT
UPDATE stock_movements SET type = 'ENTRY' WHERE type = 'PURCHASE';
UPDATE stock_movements SET type = 'ADJUSTMENT' WHERE type = 'PURCHASE_REVERSAL';
