-- +goose Up
CREATE TABLE modules (
    code VARCHAR PRIMARY KEY,  -- 'financeiro', 'vendas', 'cadastro', 'estoque'...
    name VARCHAR NOT NULL
);

-- +goose Down
DROP TABLE ID NOT EXISTS modules;
