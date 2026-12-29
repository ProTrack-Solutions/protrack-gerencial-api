-- +goose Up
-- Modelo de etiqueta de cada empresa: folha, posição dos campos e logo.
-- Sem linha aqui a empresa usa o modelo padrão (label/domain.DefaultConfig).
CREATE TABLE IF NOT EXISTS label_templates (
    company_id UUID PRIMARY KEY REFERENCES companies(id) ON DELETE CASCADE,
    config JSONB NOT NULL,
    logo BYTEA NULL,                        -- sempre PNG, reencodado pela API
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE IF EXISTS label_templates;
