-- +goose Up
-- LGPD: prova do aceite dos Termos de Uso e da Política de Privacidade.
-- Uma linha por documento aceito; uma nova versão do texto gera um novo aceite.
CREATE TABLE IF NOT EXISTS legal_acceptances (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    company_id UUID NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    document VARCHAR(30) NOT NULL,          -- 'terms' | 'privacy'
    version VARCHAR(20) NOT NULL,           -- versão do texto, ex.: '2026-12-07'
    ip VARCHAR(64) NOT NULL DEFAULT '',
    user_agent VARCHAR(255) NOT NULL DEFAULT '',
    accepted_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_legal_acceptances_user ON legal_acceptances (user_id, accepted_at DESC);

-- Marca quando os dados pessoais foram anonimizados após o prazo de retenção.
ALTER TABLE users ADD COLUMN IF NOT EXISTS anonymized_at TIMESTAMPTZ NULL;
ALTER TABLE customers ADD COLUMN IF NOT EXISTS anonymized_at TIMESTAMPTZ NULL;
ALTER TABLE companies ADD COLUMN IF NOT EXISTS anonymized_at TIMESTAMPTZ NULL;

-- +goose Down
ALTER TABLE companies DROP COLUMN IF EXISTS anonymized_at;
ALTER TABLE customers DROP COLUMN IF EXISTS anonymized_at;
ALTER TABLE users DROP COLUMN IF EXISTS anonymized_at;
DROP TABLE IF EXISTS legal_acceptances;
