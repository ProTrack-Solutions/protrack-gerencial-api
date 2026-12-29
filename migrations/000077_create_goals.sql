-- +goose Up
-- Metas de vendas definidas pelo ADMIN da empresa. O realizado não é gravado:
-- a API calcula a partir das vendas (sales) e devoluções (sale_returns).
-- user_id NULL = meta geral da empresa; preenchido = meta do vendedor.
-- O período fica em datas locais (fuso da empresa), com o fim incluído. Hoje a
-- API só cria metas mensais (primeiro ao último dia do mês).
CREATE TYPE goal_metric AS ENUM ('revenue', 'sales_count');

CREATE TABLE IF NOT EXISTS goals (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id UUID NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    user_id UUID NULL REFERENCES users(id) ON DELETE CASCADE,
    metric goal_metric NOT NULL,
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    target_value NUMERIC(14, 2) NOT NULL CHECK (target_value > 0),
    notes TEXT NULL,
    created_by UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    updated_by UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT chk_goals_period CHECK (period_end >= period_start)
);

-- Uma meta por (tipo, escopo/usuário, período)
CREATE UNIQUE INDEX IF NOT EXISTS uq_goals_company_metric_user_period
    ON goals (company_id, metric, COALESCE(user_id, '00000000-0000-0000-0000-000000000000'::uuid), period_start);

CREATE INDEX IF NOT EXISTS idx_goals_company_period ON goals (company_id, period_start);
CREATE INDEX IF NOT EXISTS idx_goals_user_period ON goals (user_id, period_start) WHERE user_id IS NOT NULL;

-- +goose Down
DROP TABLE IF EXISTS goals;
DROP TYPE IF EXISTS goal_metric;
