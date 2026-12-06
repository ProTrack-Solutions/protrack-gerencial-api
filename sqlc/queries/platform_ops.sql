-- Consultas do painel adm (grupo /platform, protrack-adm-web): empresas,
-- usuários, assinaturas, admins, avisos e auditoria de qualquer empresa.

-- ---------------------------------------------------------------------------
-- Empresas
-- ---------------------------------------------------------------------------

-- name: PlatformListCompanies :many
-- Página filtrada. plan_id filtra pelo plano da assinatura; no_subscription
-- traz só as empresas sem assinatura.
SELECT
    c.id, c.name, c.trade_name, c.document, c.document_type, c.email, c.phone, c.website,
    c.address_street, c.address_number, c.address_complement, c.address_neighborhood,
    c.address_city, c.address_state, c.address_zipcode, c.address_country,
    c.status::text AS status, c.timezone, c.external_company_id,
    c.created_by, c.updated_by, c.deleted_by, c.created_at, c.updated_at, c.deleted_at,
    COUNT(*) OVER() AS total_count
FROM companies c
LEFT JOIN LATERAL (
    SELECT s.id, s.plan_id FROM subscriptions s
    WHERE s.company_id = c.id
    ORDER BY s.created_at DESC
    LIMIT 1
) sub ON TRUE
WHERE c.deleted_at IS NULL
  AND (
    sqlc.narg('search')::text IS NULL
    OR c.name ILIKE '%' || sqlc.narg('search')::text || '%'
    OR c.trade_name ILIKE '%' || sqlc.narg('search')::text || '%'
    OR c.email ILIKE '%' || sqlc.narg('search')::text || '%'
    OR c.address_city ILIKE '%' || sqlc.narg('search')::text || '%'
    OR c.document ILIKE '%' || sqlc.narg('search')::text || '%'
    OR (
        regexp_replace(sqlc.narg('search')::text, '\D', '', 'g') <> ''
        AND c.document LIKE '%' || regexp_replace(sqlc.narg('search')::text, '\D', '', 'g') || '%'
    )
  )
  AND (sqlc.narg('status')::text IS NULL OR c.status::text = sqlc.narg('status')::text)
  AND (sqlc.narg('plan_id')::uuid IS NULL OR sub.plan_id = sqlc.narg('plan_id')::uuid)
  AND (NOT sqlc.arg('no_subscription')::bool OR sub.id IS NULL)
ORDER BY c.created_at DESC
LIMIT sqlc.arg('row_limit')::int OFFSET sqlc.arg('row_offset')::int;

-- name: PlatformGetCompany :one
SELECT
    c.id, c.name, c.trade_name, c.document, c.document_type, c.email, c.phone, c.website,
    c.address_street, c.address_number, c.address_complement, c.address_neighborhood,
    c.address_city, c.address_state, c.address_zipcode, c.address_country,
    c.status::text AS status, c.timezone, c.external_company_id,
    c.created_by, c.updated_by, c.deleted_by, c.created_at, c.updated_at, c.deleted_at
FROM companies c
WHERE c.id = $1 AND c.deleted_at IS NULL;

-- name: PlatformCountCompanies :one
SELECT COUNT(*) FROM companies WHERE deleted_at IS NULL;

-- name: PlatformUpdateCompany :execrows
UPDATE companies
SET name = $2,
    trade_name = $3,
    document = $4,
    document_type = $5,
    email = $6,
    phone = $7,
    website = $8,
    address_street = $9,
    address_number = $10,
    address_complement = $11,
    address_neighborhood = $12,
    address_city = $13,
    address_state = $14,
    address_zipcode = $15,
    address_country = $16,
    timezone = $17,
    updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: PlatformSetCompanyStatus :execrows
UPDATE companies
SET status = sqlc.arg('status')::text::status_enum, updated_at = NOW()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL;

-- name: PlatformDeleteCompany :execrows
UPDATE companies
SET deleted_at = NOW(), status = 'INACTIVE', updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: PlatformDeleteCompanyUsers :many
-- Remove os usuários junto com a empresa; devolve os ids para derrubar as sessões.
UPDATE users
SET deleted_at = NOW(), status = 'INACTIVE', updated_at = NOW()
WHERE company_id = $1 AND deleted_at IS NULL
RETURNING id;

-- name: PlatformCompanyUserIDs :many
SELECT id FROM users WHERE company_id = $1 AND deleted_at IS NULL;

-- name: PlatformCompanyDocumentInUse :one
SELECT EXISTS (SELECT 1 FROM companies WHERE document = $1 AND deleted_at IS NULL) AS document_in_use;

-- ---------------------------------------------------------------------------
-- Usuários
-- ---------------------------------------------------------------------------

-- name: PlatformListUsers :many
SELECT
    u.id, u.name, u.email, u.username, u.role, u.status::text AS status,
    u.company_id, u.department_id, u.last_login_at,
    u.created_by, u.updated_by, u.deleted_by, u.created_at, u.updated_at, u.deleted_at,
    COALESCE(d.name, '')::text AS department_name,
    COALESCE(NULLIF(c.trade_name, ''), c.name, '')::text AS company_name,
    COUNT(*) OVER() AS total_count
FROM users u
LEFT JOIN departments d ON d.id = u.department_id
LEFT JOIN companies c ON c.id = u.company_id
WHERE u.deleted_at IS NULL
  AND (
    sqlc.narg('search')::text IS NULL
    OR u.name ILIKE '%' || sqlc.narg('search')::text || '%'
    OR u.email ILIKE '%' || sqlc.narg('search')::text || '%'
    OR u.username ILIKE '%' || sqlc.narg('search')::text || '%'
    OR c.name ILIKE '%' || sqlc.narg('search')::text || '%'
    OR c.trade_name ILIKE '%' || sqlc.narg('search')::text || '%'
  )
  AND (sqlc.narg('status')::text IS NULL OR u.status::text = sqlc.narg('status')::text)
  AND (sqlc.narg('company_id')::uuid IS NULL OR u.company_id = sqlc.narg('company_id')::uuid)
ORDER BY u.created_at DESC
LIMIT sqlc.arg('row_limit')::int OFFSET sqlc.arg('row_offset')::int;

-- name: PlatformGetUser :one
SELECT
    u.id, u.name, u.email, u.username, u.role, u.status::text AS status,
    u.company_id, u.department_id, u.last_login_at,
    u.created_by, u.updated_by, u.deleted_by, u.created_at, u.updated_at, u.deleted_at,
    COALESCE(d.name, '')::text AS department_name,
    COALESCE(NULLIF(c.trade_name, ''), c.name, '')::text AS company_name
FROM users u
LEFT JOIN departments d ON d.id = u.department_id
LEFT JOIN companies c ON c.id = u.company_id
WHERE u.id = $1 AND u.deleted_at IS NULL;

-- name: PlatformCountUsers :one
SELECT COUNT(*) FROM users WHERE deleted_at IS NULL;

-- name: PlatformUserEmailInUse :one
SELECT EXISTS (
    SELECT 1 FROM users WHERE lower(email) = lower(sqlc.arg('email')::text) AND id <> sqlc.arg('id')
) AS in_use;

-- name: PlatformUsernameInUse :one
SELECT EXISTS (
    SELECT 1 FROM users WHERE lower(username) = lower(sqlc.arg('username')::text) AND id <> sqlc.arg('id')
) AS in_use;

-- name: PlatformUpdateUser :execrows
UPDATE users
SET name = $2, email = $3, username = $4, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: PlatformSetUserStatus :execrows
UPDATE users
SET status = sqlc.arg('status')::text::status_enum, updated_at = NOW()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL;

-- name: PlatformSetUserRole :execrows
UPDATE users
SET role = $2, updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: PlatformDeleteUser :execrows
UPDATE users
SET deleted_at = NOW(), status = 'INACTIVE', updated_at = NOW()
WHERE id = $1 AND deleted_at IS NULL;

-- name: PlatformCountActiveAdmins :one
-- Admins ativos da empresa, para não deixar a empresa sem nenhum.
SELECT COUNT(*) FROM users
WHERE company_id = $1 AND role = 'ADMIN' AND status = 'ACTIVE' AND deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- Assinaturas
-- ---------------------------------------------------------------------------

-- name: PlatformGetCompanySubscription :one
SELECT * FROM subscriptions
WHERE company_id = $1
ORDER BY created_at DESC
LIMIT 1;

-- name: PlatformListSubscriptions :many
SELECT
    s.id, s.company_id, s.plan_id, s.payment_method_id, s.external_subscription_id, s.status,
    s.current_period_start, s.current_period_end, s.canceled_at, s.created_at, s.updated_at,
    c.name AS company_name,
    COALESCE(c.trade_name, '')::text AS company_trade_name,
    COALESCE(c.document, '')::text AS company_document,
    p.name AS plan_name,
    p.price_cents AS plan_price_cents,
    p.billing_cycle AS plan_billing_cycle
FROM subscriptions s
JOIN companies c ON c.id = s.company_id AND c.deleted_at IS NULL
JOIN plans p ON p.id = s.plan_id
ORDER BY s.created_at DESC;

-- name: PlatformCreateManualSubscription :exec
INSERT INTO subscriptions (company_id, plan_id, status, current_period_start, current_period_end)
VALUES ($1, $2, 'manual', NOW(), $3);

-- name: PlatformSetSubscriptionPlan :exec
UPDATE subscriptions SET plan_id = $2, updated_at = NOW() WHERE id = $1;

-- name: PlatformSetSubscriptionPeriodEnd :exec
-- Estende o acesso; uma assinatura manual cancelada volta a valer.
UPDATE subscriptions
SET current_period_end = $2,
    status = CASE WHEN status = 'canceled' AND external_subscription_id IS NULL THEN 'manual' ELSE status END,
    canceled_at = CASE WHEN status = 'canceled' AND external_subscription_id IS NULL THEN NULL ELSE canceled_at END,
    updated_at = NOW()
WHERE id = $1;

-- name: PlatformCancelSubscriptionNow :exec
UPDATE subscriptions
SET status = 'canceled', canceled_at = NOW(), current_period_end = LEAST(current_period_end, NOW()), updated_at = NOW()
WHERE id = $1;

-- name: PlatformScheduleSubscriptionCancel :exec
-- Cancelamento no fim do período (assinatura manual): o acesso acaba em
-- current_period_end, que o login já respeita.
UPDATE subscriptions SET canceled_at = NOW(), updated_at = NOW() WHERE id = $1;

-- name: PlatformListCompanyInvoices :many
SELECT id, external_payment_id, amount_cents, status, paid_at, created_at
FROM invoice_history
WHERE company_id = $1
ORDER BY created_at DESC
LIMIT 24;

-- ---------------------------------------------------------------------------
-- Uso da empresa
-- ---------------------------------------------------------------------------

-- name: PlatformCompanyUsage :one
SELECT
    (SELECT COUNT(*) FROM users u WHERE u.company_id = sqlc.arg('company_id') AND u.deleted_at IS NULL)::bigint AS users,
    (SELECT COUNT(*) FROM products p WHERE p.company_id = sqlc.arg('company_id') AND p.deleted_at IS NULL)::bigint AS products,
    (SELECT COUNT(*) FROM customers cu WHERE cu.company_id = sqlc.arg('company_id') AND cu.deleted_at IS NULL)::bigint AS customers,
    (SELECT COUNT(*) FROM whatsapp_messages w
        WHERE w.company_id = sqlc.arg('company_id')
          AND w.created_at >= sqlc.arg('period_start')::timestamptz
          AND w.created_at < sqlc.arg('period_end')::timestamptz
          AND w.status IN ('sent', 'delivered', 'read'))::bigint AS whatsapp_messages,
    (SELECT COUNT(*) FROM sales s
        WHERE s.company_id = sqlc.arg('company_id') AND s.deleted_at IS NULL
          AND s.status IS DISTINCT FROM 'canceled'
          AND s.sale_at >= sqlc.arg('month_start')::timestamptz)::bigint AS sales_month,
    (SELECT COALESCE(SUM(s.total_amount), 0) FROM sales s
        WHERE s.company_id = sqlc.arg('company_id') AND s.deleted_at IS NULL
          AND s.status IS DISTINCT FROM 'canceled'
          AND s.sale_at >= sqlc.arg('month_start')::timestamptz)::float8 AS sales_month_amount,
    (SELECT MAX(s.sale_at) FROM sales s
        WHERE s.company_id = sqlc.arg('company_id') AND s.deleted_at IS NULL)::timestamptz AS last_sale_at;

-- ---------------------------------------------------------------------------
-- Admins da plataforma
-- ---------------------------------------------------------------------------

-- name: PlatformListAdmins :many
SELECT id, name, email, status::text AS status, created_at, updated_at
FROM platform_admins
WHERE deleted_at IS NULL
ORDER BY created_at ASC;

-- name: PlatformCreateAdmin :one
INSERT INTO platform_admins (name, email, password_hash)
VALUES ($1, $2, $3)
RETURNING id, name, email, status::text AS status, created_at, updated_at;

-- name: PlatformAdminEmailInUse :one
SELECT EXISTS (SELECT 1 FROM platform_admins WHERE lower(email) = lower($1)) AS in_use;

-- name: PlatformGetAdminStatus :one
SELECT status::text AS status FROM platform_admins WHERE id = $1 AND deleted_at IS NULL;

-- name: PlatformCountActivePlatformAdmins :one
SELECT COUNT(*) FROM platform_admins WHERE status = 'ACTIVE' AND deleted_at IS NULL;

-- name: PlatformSetAdminStatus :execrows
UPDATE platform_admins
SET status = sqlc.arg('status')::text::status_enum, updated_at = NOW()
WHERE id = sqlc.arg('id') AND deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- Avisos
-- ---------------------------------------------------------------------------

-- name: PlatformListAnnouncements :many
-- Avisos publicados pelo painel (created_by é um admin da plataforma). Um aviso
-- "para todas" é gravado como uma cópia por empresa no mesmo INSERT (mesmo
-- created_at): aqui as cópias voltam a ser uma linha só, com company_id nulo.
SELECT
    (array_agg(a.id ORDER BY a.id))[1]::uuid AS id,
    CASE WHEN COUNT(*) > 1 THEN NULL ELSE (array_agg(a.company_id))[1] END::uuid AS company_id,
    CASE WHEN COUNT(*) > 1 THEN 'Todas as empresas'
         ELSE (array_agg(COALESCE(NULLIF(c.trade_name, ''), c.name, '')))[1] END::text AS company_name,
    a.title, a.content, a.type::text AS type, bool_or(a.is_active) AS is_active,
    a.starts_at, a.expires_at, a.created_at
FROM announcements a
LEFT JOIN companies c ON c.id = a.company_id
WHERE a.deleted_at IS NULL
  AND a.created_by IN (SELECT pa.id FROM platform_admins pa)
GROUP BY a.created_by, a.title, a.content, a.type, a.starts_at, a.expires_at, a.created_at
ORDER BY a.created_at DESC
LIMIT 200;

-- name: PlatformCreateAnnouncement :one
INSERT INTO announcements (company_id, title, content, type, starts_at, expires_at, is_active, created_by)
VALUES (
    sqlc.arg('company_id'), sqlc.arg('title'), sqlc.arg('content'), sqlc.arg('type')::text::announcement_type,
    COALESCE(sqlc.narg('starts_at')::timestamptz, NOW()), sqlc.narg('expires_at'), TRUE, sqlc.arg('created_by')
)
RETURNING id;

-- name: PlatformCreateAnnouncementForAll :one
-- Uma cópia para cada empresa ativa; devolve o id da primeira.
WITH inserted AS (
    INSERT INTO announcements (company_id, title, content, type, starts_at, expires_at, is_active, created_by)
    SELECT c.id, sqlc.arg('title'), sqlc.arg('content'), sqlc.arg('type')::text::announcement_type,
           COALESCE(sqlc.narg('starts_at')::timestamptz, NOW()), sqlc.narg('expires_at'), TRUE, sqlc.arg('created_by')
    FROM companies c
    WHERE c.deleted_at IS NULL
    RETURNING id
)
SELECT (array_agg(id ORDER BY id))[1]::uuid FROM inserted;

-- name: PlatformDeleteAnnouncement :execrows
-- Remove o aviso e, se ele foi publicado para todas, as outras cópias.
UPDATE announcements a
SET is_active = FALSE, deleted_at = NOW(), deleted_by = sqlc.arg('deleted_by'), updated_at = NOW()
FROM announcements ref
WHERE ref.id = sqlc.arg('id')
  AND a.deleted_at IS NULL
  AND a.created_by IS NOT DISTINCT FROM ref.created_by
  AND a.title = ref.title AND a.content = ref.content AND a.type = ref.type
  AND a.created_at = ref.created_at;

-- ---------------------------------------------------------------------------
-- Auditoria
-- ---------------------------------------------------------------------------

-- name: PlatformInsertAuditLog :exec
INSERT INTO platform_audit_logs (actor_id, action, path, target_id, payload, status_code, ip)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: PlatformListAuditLog :many
SELECT
    l.id, l.actor_id, COALESCE(pa.name, '')::text AS actor_name, COALESCE(pa.email, '')::text AS actor_email,
    l.action, l.path, l.target_id, l.payload, l.status_code, l.ip, l.created_at
FROM platform_audit_logs l
LEFT JOIN platform_admins pa ON pa.id = l.actor_id
WHERE (sqlc.narg('target_id')::uuid IS NULL OR l.target_id = sqlc.narg('target_id')::uuid)
  AND (sqlc.narg('actor_id')::uuid IS NULL OR l.actor_id = sqlc.narg('actor_id')::uuid)
  AND (sqlc.narg('before')::timestamptz IS NULL OR l.created_at < sqlc.narg('before')::timestamptz)
ORDER BY l.created_at DESC
LIMIT sqlc.arg('row_limit')::int;
