-- name: GetActiveAgencyTypeReference :one
SELECT id, name
FROM agency_types
WHERE id = $1
  AND deleted_at IS NULL;


-- name: CreateAgency :one
INSERT INTO agencies (first_name,
                      last_name,
                      agent_code,
                      address,
                      phone_number,
                      post_code,
                      street,
                      country,
                      is_commission_payable,
                      agent_type,
                      corporate,
                      override_date,
                      birth_date,
                      license_number,
                      email,
                      old_agent_number,
                      commission_start_date,
                      created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
RETURNING id;


-- name: GetAgencyByID :one
SELECT a.id,
       a.first_name,
       a.last_name,
       a.agent_code,
       a.address,
       a.phone_number,
       a.post_code,
       a.street,
       a.country,
       a.agent_status,
       a.is_commission_payable,
       at.id                 AS agency_type_id,
       at.name               AS agency_type_name,
       a.corporate,
       a.override_date,
       a.birth_date,
       a.license_number,
       a.email,
       a.old_agent_number,
       a.commission_start_date,
       a.created_at,
       a.created_by,
       creator.display_name  AS created_by_name,
       a.updated_at,
       a.updated_by,
       updater.display_name  AS updated_by_name,
       a.approved_at,
       a.approved_by,
       approver.display_name AS approved_by_name
FROM agencies AS a
         LEFT JOIN agency_types AS at ON at.id = a.agent_type
         LEFT JOIN users AS creator ON creator.id = a.created_by
         LEFT JOIN users AS updater ON updater.id = a.updated_by
         LEFT JOIN users AS approver ON approver.id = a.approved_by
WHERE a.id = $1
  AND a.deleted_at IS NULL;


-- name: ListActiveAgencies :many
SELECT a.id,
       a.first_name,
       a.last_name,
       a.agent_code,
       a.address,
       a.phone_number,
       a.post_code,
       a.street,
       a.country,
       a.agent_status,
       a.is_commission_payable,
       at.id                 AS agency_type_id,
       at.name               AS agency_type_name,
       a.corporate,
       a.override_date,
       a.birth_date,
       a.license_number,
       a.email,
       a.old_agent_number,
       a.commission_start_date,
       a.created_at,
       a.created_by,
       creator.display_name  AS created_by_name,
       a.approved_at,
       a.approved_by,
       approver.display_name AS approved_by_name
FROM agencies AS a
         LEFT JOIN agency_types AS at ON at.id = a.agent_type
         LEFT JOIN users AS creator ON creator.id = a.created_by
         LEFT JOIN users AS approver ON approver.id = a.approved_by
WHERE a.deleted_at IS NULL
  AND (sqlc.narg('cursor_id')::uuid IS NULL OR a.id > sqlc.narg('cursor_id')::uuid)
ORDER BY a.id
LIMIT sqlc.narg('limit')::int;


-- name: UpdateAgency :one
UPDATE agencies
SET first_name            = $2,
    last_name             = $3,
    agent_code            = $4,
    address               = $5,
    phone_number          = $6,
    post_code             = $7,
    street                = $8,
    country               = $9,
    is_commission_payable = $10,
    agent_type            = $11,
    corporate             = $12,
    override_date         = $13,
    birth_date            = $14,
    license_number        = $15,
    email                 = $16,
    old_agent_number      = $17,
    commission_start_date = $18,
    updated_at            = now(),
    updated_by            = $19
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteAgency :one
UPDATE agencies
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;