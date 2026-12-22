-- Catálogo de templates da ProTrack (company_id IS NULL), gerido pelo painel adm.

-- name: ListPlatformTemplates :many
SELECT * FROM whatsapp_templates
WHERE company_id IS NULL
ORDER BY is_active DESC, display_name, meta_template_name;

-- name: GetPlatformTemplate :one
SELECT * FROM whatsapp_templates
WHERE id = $1 AND company_id IS NULL;

-- name: CreatePlatformTemplate :one
INSERT INTO whatsapp_templates (
    meta_template_name, category, language_code, body_text, variables,
    is_platform_shared_eligible, meta_approval_status, display_name, description,
    header_text, header_variable, footer_text, allowed_triggers, meta_template_id
) VALUES (
    $1, $2, $3, $4, $5, true, $6, $7, $8, $9, $10, $11, $12, $13
)
RETURNING *;

-- name: UpdatePlatformTemplateInfo :one
-- Só metadados internos: o conteúdo aprovado pela Meta não muda por aqui.
UPDATE whatsapp_templates SET
    display_name = $2,
    description = $3,
    allowed_triggers = $4,
    updated_at = now()
WHERE id = $1 AND company_id IS NULL
RETURNING *;

-- name: SetPlatformTemplateActive :one
UPDATE whatsapp_templates SET
    is_active = $2,
    updated_at = now()
WHERE id = $1 AND company_id IS NULL
RETURNING *;

-- name: UpdateTemplateMetaStatus :one
-- Status vindo da Meta (sincronização manual ou webhook).
UPDATE whatsapp_templates SET
    meta_approval_status = $2,
    rejection_reason = $3,
    category = COALESCE(sqlc.narg('category')::whatsapp_message_category, category),
    meta_template_id = COALESCE(sqlc.narg('meta_template_id')::varchar, meta_template_id),
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: GetTemplateByMetaID :one
SELECT * FROM whatsapp_templates
WHERE meta_template_id = $1
LIMIT 1;

-- name: GetTemplateByID :one
SELECT * FROM whatsapp_templates
WHERE id = $1;

-- name: ListUsableTemplatesForCompany :many
-- Templates aprovados e ativos que a empresa pode escolher numa automação:
-- o catálogo da ProTrack e, se tiver, os templates próprios dela.
SELECT * FROM whatsapp_templates
WHERE is_active = true
  AND meta_approval_status = 'approved'
  AND (company_id IS NULL OR company_id = $1)
ORDER BY company_id NULLS FIRST, display_name, meta_template_name;
