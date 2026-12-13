-- name: CreateAgencyType :one
INSERT INTO agency_types (name, code, created_by)
VALUES ($1, $2, $3)
RETURNING id;


-- name: GetAgencyTypeByID :one
SELECT at.id,
       at.name,
       at.code,
       at.created_at,
       at.created_by,
       creator.display_name AS created_by_name,
       at.updated_at,
       at.updated_by,
       updater.display_name AS updated_by_name
FROM agency_types AS at
         LEFT JOIN users AS creator ON creator.id = at.created_by
         LEFT JOIN users AS updater ON updater.id = at.updated_by
WHERE at.id = $1
  AND at.deleted_at IS NULL;


-- name: ListActiveAgencyTypes :many
SELECT id, name, code
FROM agency_types
WHERE deleted_at IS NULL
ORDER BY name, id;

-- name: UpdateAgencyType :one
UPDATE agency_types
SET name       = $2,
    code       = $3,
    updated_at = now(),
    updated_by = $4
WHERE agency_types.id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteAgencyType :one
UPDATE agency_types
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;