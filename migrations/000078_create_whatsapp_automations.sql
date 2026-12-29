-- +goose Up
-- Catálogo de templates por finalidade + disparos automáticos (aniversário etc.).
-- Plano completo em docs/whatsapp-automacoes.md.

-- Templates: company_id NULL = catálogo da ProTrack (WABA compartilhado);
-- preenchido = template próprio da empresa (WABA dela, fase 2).
ALTER TABLE whatsapp_templates
    ADD COLUMN company_id       UUID NULL REFERENCES companies(id) ON DELETE CASCADE,
    ADD COLUMN display_name     VARCHAR(120) NOT NULL DEFAULT '',
    ADD COLUMN description      TEXT NOT NULL DEFAULT '',
    ADD COLUMN header_text      VARCHAR(60) NULL,
    -- Chave da variável do cabeçalho ({{1}} do header), ex.: company_name
    ADD COLUMN header_variable  VARCHAR(40) NULL,
    ADD COLUMN footer_text      VARCHAR(60) NULL,
    -- Gatilhos em que o template pode ser usado: birthday, sale_overdue, due_reminder
    ADD COLUMN allowed_triggers TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN meta_template_id VARCHAR(64) NULL,
    ADD COLUMN rejection_reason TEXT NULL,
    ADD COLUMN is_active        BOOLEAN NOT NULL DEFAULT true;

-- O mesmo nome pode existir no WABA da ProTrack e no WABA de cada empresa.
ALTER TABLE whatsapp_templates DROP CONSTRAINT IF EXISTS whatsapp_templates_meta_template_name_language_code_key;
CREATE UNIQUE INDEX uq_whatsapp_templates_platform
    ON whatsapp_templates (meta_template_name, language_code)
    WHERE company_id IS NULL;
CREATE UNIQUE INDEX uq_whatsapp_templates_company
    ON whatsapp_templates (company_id, meta_template_name, language_code)
    WHERE company_id IS NOT NULL;
CREATE INDEX idx_whatsapp_templates_meta_template_id ON whatsapp_templates (meta_template_id);

-- Uma automação por gatilho por empresa.
CREATE TABLE whatsapp_automations (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    company_id    UUID NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    trigger_type  VARCHAR(32) NOT NULL CHECK (trigger_type IN ('birthday', 'sale_overdue', 'due_reminder')),
    template_id   UUID NOT NULL REFERENCES whatsapp_templates(id) ON DELETE RESTRICT,
    -- Valores digitados pela empresa para variáveis fixas, ex.: {"custom_text": "10% de desconto"}
    static_values JSONB NOT NULL DEFAULT '{}',
    -- Hora do envio no fuso da empresa
    send_hour     SMALLINT NOT NULL DEFAULT 9 CHECK (send_hour BETWEEN 0 AND 23),
    -- Dias de antecedência (lembrete de vencimento); 0 = no dia
    days_offset   SMALLINT NOT NULL DEFAULT 0 CHECK (days_offset BETWEEN 0 AND 30),
    is_active     BOOLEAN NOT NULL DEFAULT true,
    created_by    UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    updated_by    UUID NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (company_id, trigger_type)
);

-- Cada envio de automação. O UNIQUE é a trava de idempotência: o job pode
-- rodar de novo no mesmo dia sem repetir mensagem.
CREATE TABLE whatsapp_automation_dispatches (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    automation_id       UUID NOT NULL REFERENCES whatsapp_automations(id) ON DELETE CASCADE,
    company_id          UUID NOT NULL REFERENCES companies(id) ON DELETE CASCADE,
    customer_id         UUID NOT NULL REFERENCES customers(id) ON DELETE CASCADE,
    occurrence_date     DATE NOT NULL,
    whatsapp_message_id UUID NULL REFERENCES whatsapp_messages(id) ON DELETE SET NULL,
    status              VARCHAR(16) NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'sent', 'failed', 'skipped')),
    error               TEXT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (automation_id, customer_id, occurrence_date)
);
CREATE INDEX idx_whatsapp_automation_dispatches_company ON whatsapp_automation_dispatches (company_id, created_at DESC);

-- Consentimento para mensagens de marketing (política da Meta + LGPD).
ALTER TABLE customers
    ADD COLUMN whatsapp_marketing_opt_in BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN whatsapp_opt_in_at        TIMESTAMPTZ NULL,
    ADD COLUMN whatsapp_opt_out_at       TIMESTAMPTZ NULL;

-- Busca de aniversariantes do dia por empresa.
CREATE INDEX idx_customers_birthday
    ON customers (company_id, EXTRACT(MONTH FROM birth_date), EXTRACT(DAY FROM birth_date))
    WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_customers_birthday;

ALTER TABLE customers
    DROP COLUMN IF EXISTS whatsapp_opt_out_at,
    DROP COLUMN IF EXISTS whatsapp_opt_in_at,
    DROP COLUMN IF EXISTS whatsapp_marketing_opt_in;

DROP TABLE IF EXISTS whatsapp_automation_dispatches;
DROP TABLE IF EXISTS whatsapp_automations;

DROP INDEX IF EXISTS idx_whatsapp_templates_meta_template_id;
DROP INDEX IF EXISTS uq_whatsapp_templates_company;
DROP INDEX IF EXISTS uq_whatsapp_templates_platform;
DELETE FROM whatsapp_templates WHERE company_id IS NOT NULL;
ALTER TABLE whatsapp_templates
    ADD CONSTRAINT whatsapp_templates_meta_template_name_language_code_key UNIQUE (meta_template_name, language_code);

ALTER TABLE whatsapp_templates
    DROP COLUMN IF EXISTS is_active,
    DROP COLUMN IF EXISTS rejection_reason,
    DROP COLUMN IF EXISTS meta_template_id,
    DROP COLUMN IF EXISTS allowed_triggers,
    DROP COLUMN IF EXISTS footer_text,
    DROP COLUMN IF EXISTS header_variable,
    DROP COLUMN IF EXISTS header_text,
    DROP COLUMN IF EXISTS description,
    DROP COLUMN IF EXISTS display_name,
    DROP COLUMN IF EXISTS company_id;
