-- name: CreateLegalAcceptance :exec
INSERT INTO legal_acceptances (user_id, company_id, document, version, ip, user_agent)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListLegalAcceptancesByUser :many
SELECT document, version, ip, user_agent, accepted_at
FROM legal_acceptances
WHERE user_id = $1
ORDER BY accepted_at DESC;

-- name: GetUserPersonalData :one
-- Dados pessoais do próprio usuário, para a exportação (LGPD art. 18, II e V).
SELECT u.id, u.name, u.email, u.username, u.role, u.status, u.last_login_at,
       u.created_at, u.updated_at,
       c.id AS company_id, c.name AS company_name, c.trade_name AS company_trade_name,
       c.document AS company_document, c.email AS company_email, c.phone AS company_phone,
       c.website AS company_website, c.address_street, c.address_number,
       c.address_complement, c.address_neighborhood, c.address_city, c.address_state,
       c.address_zipcode, c.address_country, c.created_at AS company_created_at
FROM users u
JOIN companies c ON c.id = u.company_id
WHERE u.id = $1
    AND u.deleted_at IS NULL;

-- name: AnonymizeDeletedUsers :execrows
-- Usuários excluídos há mais tempo que o prazo de retenção perdem os dados
-- pessoais. A linha fica para não quebrar o histórico (created_by etc.).
UPDATE users
SET name = 'Usuário removido',
    email = 'anon-' || id::text || '@anonimizado.invalid',
    username = NULL,
    password_hash = '!',
    anonymized_at = NOW(),
    updated_at = NOW()
WHERE anonymized_at IS NULL
    AND (
        (deleted_at IS NOT NULL AND deleted_at < sqlc.arg(cutoff)::timestamptz)
        -- usuários de empresa excluída, mesmo que não tenham sido excluídos um a um
        OR company_id IN (
            SELECT co.id FROM companies co
            WHERE co.deleted_at IS NOT NULL AND co.deleted_at < sqlc.arg(cutoff)::timestamptz
        )
    );

-- name: AnonymizeCustomersOfDeletedCompanies :execrows
-- Fim do contrato: os clientes finais da empresa excluída deixam de ser
-- identificáveis. Vendas e valores ficam (obrigação fiscal da empresa).
UPDATE customers cu
SET full_name = 'Cliente removido',
    birth_date = DATE '1900-01-01',
    cpf = left(replace(cu.id::text, '-', ''), 14),
    rg = NULL,
    marital_status = NULL,
    gender = 'NOT_SAY',
    whatsapp = NULL,
    mobile_phone = NULL,
    home_phone = NULL,
    email = 'anon-' || cu.id::text || '@anonimizado.invalid',
    address_street = NULL,
    address_number = NULL,
    address_complement = NULL,
    address_neighborhood = NULL,
    address_city = NULL,
    address_state = NULL,
    address_zipcode = NULL,
    anonymized_at = NOW(),
    updated_at = NOW()
FROM companies co
WHERE co.id = cu.company_id
    AND co.deleted_at IS NOT NULL
    AND co.deleted_at < sqlc.arg(cutoff)::timestamptz
    AND cu.anonymized_at IS NULL;

-- name: AnonymizeDeletedCompanies :execrows
-- Mantém razão social e CNPJ (dados fiscais, não pessoais) e apaga os
-- contatos, que em MEI/empresa individual costumam ser do próprio dono.
UPDATE companies
SET email = NULL,
    phone = NULL,
    website = NULL,
    address_street = NULL,
    address_number = NULL,
    address_complement = NULL,
    address_neighborhood = NULL,
    address_zipcode = NULL,
    anonymized_at = NOW(),
    updated_at = NOW()
WHERE deleted_at IS NOT NULL
    AND deleted_at < sqlc.arg(cutoff)::timestamptz
    AND anonymized_at IS NULL;
