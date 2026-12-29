-- +goose Up
-- Regime tributário (MVP: só Simples Nacional; enum pronto pra estender depois)
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'fiscal_regime_enum') THEN
        CREATE TYPE fiscal_regime_enum AS ENUM (
            'simples_nacional'
        );
    END IF;
END $$;
-- +goose StatementEnd

-- Modelo do documento fiscal
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'fiscal_invoice_type_enum') THEN
        CREATE TYPE fiscal_invoice_type_enum AS ENUM (
            'nfe',
            'nfce'
        );
    END IF;
END $$;
-- +goose StatementEnd

-- Status do documento fiscal
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'fiscal_invoice_status_enum') THEN
        CREATE TYPE fiscal_invoice_status_enum AS ENUM (
            'draft',
            'processing',
            'authorized',
            'rejected',
            'cancelled',
            'cancel_processing'
        );
    END IF;
END $$;
-- +goose StatementEnd

-- Tipo de evento registrado na trilha de auditoria do documento fiscal
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'fiscal_invoice_event_type_enum') THEN
        CREATE TYPE fiscal_invoice_event_type_enum AS ENUM (
            'created',
            'sent_to_provider',
            'authorized',
            'rejected',
            'cancel_requested',
            'cancelled',
            'cancel_rejected',
            'webhook_received',
            'error'
        );
    END IF;
END $$;
-- +goose StatementEnd

-- Status do certificado digital junto ao provedor
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_type WHERE typname = 'certificate_status_enum') THEN
        CREATE TYPE certificate_status_enum AS ENUM (
            'pending',
            'active',
            'expired',
            'invalid',
            'revoked'
        );
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TYPE IF EXISTS certificate_status_enum;
DROP TYPE IF EXISTS fiscal_invoice_event_type_enum;
DROP TYPE IF EXISTS fiscal_invoice_status_enum;
DROP TYPE IF EXISTS fiscal_invoice_type_enum;
DROP TYPE IF EXISTS fiscal_regime_enum;
