-- name: ListCompanyAutomations :many
SELECT * FROM whatsapp_automations
WHERE company_id = $1
ORDER BY trigger_type;

-- name: GetCompanyAutomation :one
SELECT * FROM whatsapp_automations
WHERE company_id = $1 AND trigger_type = $2;

-- name: UpsertCompanyAutomation :one
INSERT INTO whatsapp_automations (
    company_id, trigger_type, template_id, static_values, send_hour, days_offset,
    is_active, created_by, updated_by
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $8
)
ON CONFLICT (company_id, trigger_type) DO UPDATE SET
    template_id = EXCLUDED.template_id,
    static_values = EXCLUDED.static_values,
    send_hour = EXCLUDED.send_hour,
    days_offset = EXCLUDED.days_offset,
    is_active = EXCLUDED.is_active,
    updated_by = EXCLUDED.updated_by,
    updated_at = now()
RETURNING *;

-- name: SetCompanyAutomationActive :one
UPDATE whatsapp_automations SET
    is_active = $3,
    updated_by = $4,
    updated_at = now()
WHERE company_id = $1 AND trigger_type = $2
RETURNING *;

-- name: ListDueBirthdayAutomations :many
-- Automações de aniversário ativas cuja hora de envio já chegou no fuso da
-- empresa. Usa <= para recuperar execuções perdidas (servidor fora do ar na
-- hora marcada); a trava de dispatches impede repetir. Devolve a data local.
SELECT
    a.id, a.company_id, a.template_id, a.static_values,
    c.name AS company_name,
    COALESCE(c.phone, '')::varchar AS company_phone,
    (now() AT TIME ZONE COALESCE(NULLIF(c.timezone, ''), 'America/Sao_Paulo'))::date AS local_date
FROM whatsapp_automations a
JOIN companies c ON c.id = a.company_id
WHERE a.trigger_type = 'birthday'
  AND a.is_active = true
  AND c.deleted_at IS NULL
  AND EXTRACT(HOUR FROM now() AT TIME ZONE COALESCE(NULLIF(c.timezone, ''), 'America/Sao_Paulo'))::int >= a.send_hour;

-- name: ListBirthdayCustomers :many
-- Aniversariantes do dia com WhatsApp e opt-in. Quem nasceu em 29/02 entra
-- em 28/02 nos anos não bissextos (is_feb_28_non_leap = true).
SELECT id, full_name, COALESCE(NULLIF(whatsapp, ''), mobile_phone)::varchar AS phone
FROM customers
WHERE company_id = $1
  AND deleted_at IS NULL
  AND whatsapp_marketing_opt_in = true
  AND whatsapp_opt_out_at IS NULL
  AND COALESCE(NULLIF(whatsapp, ''), NULLIF(mobile_phone, '')) IS NOT NULL
  AND (
    (EXTRACT(MONTH FROM birth_date) = sqlc.arg('month')::int AND EXTRACT(DAY FROM birth_date) = sqlc.arg('day')::int)
    OR (sqlc.arg('is_feb_28_non_leap')::bool AND EXTRACT(MONTH FROM birth_date) = 2 AND EXTRACT(DAY FROM birth_date) = 29)
  );

-- name: CountBirthdayCustomersInMonth :one
-- Preview: aniversariantes do mês aptos a receber (com WhatsApp e opt-in) e total.
SELECT
    COUNT(*) FILTER (
        WHERE whatsapp_marketing_opt_in = true
          AND whatsapp_opt_out_at IS NULL
          AND COALESCE(NULLIF(whatsapp, ''), NULLIF(mobile_phone, '')) IS NOT NULL
    ) AS eligible,
    COUNT(*) AS total
FROM customers
WHERE company_id = $1
  AND deleted_at IS NULL
  AND EXTRACT(MONTH FROM birth_date) = sqlc.arg('month')::int;

-- name: CreateAutomationDispatch :one
-- ON CONFLICT DO NOTHING: sem linha de volta = já enviado nesta ocorrência.
INSERT INTO whatsapp_automation_dispatches (
    automation_id, company_id, customer_id, occurrence_date
) VALUES (
    $1, $2, $3, $4
)
ON CONFLICT (automation_id, customer_id, occurrence_date) DO NOTHING
RETURNING *;

-- name: FinishAutomationDispatch :exec
UPDATE whatsapp_automation_dispatches SET
    status = $2,
    whatsapp_message_id = $3,
    error = $4,
    updated_at = now()
WHERE id = $1;

-- name: SetCustomerWhatsappOptIn :one
-- Registra o consentimento (ou a retirada) para mensagens de marketing.
UPDATE customers SET
    whatsapp_marketing_opt_in = sqlc.arg('opt_in')::bool,
    whatsapp_opt_in_at = CASE WHEN sqlc.arg('opt_in')::bool THEN now() ELSE whatsapp_opt_in_at END,
    whatsapp_opt_out_at = CASE WHEN sqlc.arg('opt_in')::bool THEN NULL ELSE now() END,
    updated_by = sqlc.arg('updated_by'),
    updated_at = now()
WHERE id = sqlc.arg('id')
  AND company_id = sqlc.arg('company_id')
  AND deleted_at IS NULL
RETURNING id, whatsapp_marketing_opt_in, whatsapp_opt_in_at, whatsapp_opt_out_at;
