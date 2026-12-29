-- +goose Up
ALTER TABLE companies
    ADD COLUMN inscricao_estadual VARCHAR(20),
    ADD COLUMN inscricao_estadual_isento BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN cnae VARCHAR(10),
    ADD COLUMN regime_tributario fiscal_regime_enum;

-- +goose Down
ALTER TABLE companies
    DROP COLUMN IF EXISTS regime_tributario,
    DROP COLUMN IF EXISTS cnae,
    DROP COLUMN IF EXISTS inscricao_estadual_isento,
    DROP COLUMN IF EXISTS inscricao_estadual;
