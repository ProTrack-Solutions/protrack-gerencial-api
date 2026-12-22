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
