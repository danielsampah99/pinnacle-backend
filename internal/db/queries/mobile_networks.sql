-- name: CreateMobileNetwork :one
INSERT INTO mobile_networks (name, description, created_by)
VALUES ($1, $2, $3)
RETURNING id;


-- name: GetMobileNetworkByID :one
SELECT mn.id,
       mn.name,
       mn.description,
       mn.created_at,
       mn.created_by,
       creator.display_name AS created_by_name,
       mn.updated_at,
       mn.updated_by,
       updater.display_name AS updated_by_name
FROM mobile_networks AS mn
         LEFT JOIN users AS creator ON creator.id = mn.created_by
         LEFT JOIN users AS updater ON updater.id = mn.updated_by
WHERE mn.id = $1
  AND mn.deleted_at IS NULL;


-- name: ListActiveMobileNetworks :many
SELECT id, name, description
FROM mobile_networks
WHERE deleted_at IS NULL
ORDER BY name, id;


-- name: UpdateMobileNetwork :one
UPDATE mobile_networks
SET name        = $2,
    description = $3,
    updated_at  = now(),
    updated_by  = $4
WHERE mobile_networks.id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteMobileNetwork :one
UPDATE mobile_networks
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;