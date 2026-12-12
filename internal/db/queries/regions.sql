-- name: CreateRegion :one
INSERT INTO regions (name, created_by)
VALUES ($1, $2)
RETURNING id;

-- name: GetRegionByID :one
SELECT r.id,
       r.name,
       r.created_at,
       r.created_by,
       creator.display_name AS created_by_name,
       r.updated_at,
       r.updated_by,
       updater.display_name AS updated_by_name
FROM regions AS r
         LEFT JOIN users AS creator ON creator.id = r.created_by
         LEFT JOIN users AS updater ON updater.id = r.updated_by
WHERE r.id = $1
  AND r.deleted_at IS NULL;

-- name: ListActiveRegions :many
SELECT r.id,
       r.name,
       count(d.id)::bigint AS active_district_count
FROM regions AS r
         LEFT JOIN districts AS d ON d.region_id = r.id AND d.deleted_at IS NULL
WHERE r.deleted_at IS NULL
GROUP BY r.id;

-- name: ListInfiniteActiveRegions :many
SELECT r.id,
       r.name,
       count(d.id)::bigint AS active_district_count
FROM regions AS r
         LEFT JOIN districts AS d ON d.region_id = r.id AND d.deleted_at IS NULL
WHERE r.deleted_at IS NULL
  AND (sqlc.narg('cursor_id')::uuid IS NULL OR r.id > sqlc.narg('cursor_id')::uuid)
GROUP BY r.id
ORDER BY r.id
LIMIT 101;

-- name: CreateDistrict :one
INSERT INTO districts (region_id, name, created_by)
SELECT $1, $2, $3
FROM regions
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;

-- name: GetDistrictByID :one
SELECT d.id,
       d.region_id,
       d.name,
       d.created_at,
       d.created_by,
       creator.display_name AS created_by_name,
       d.updated_at,
       d.updated_by,
       updater.display_name AS updated_by_name
FROM districts AS d
         JOIN regions AS r ON r.id = d.region_id AND r.deleted_at IS NULL
         LEFT JOIN users AS creator ON creator.id = d.created_by
         LEFT JOIN users AS updater ON updater.id = d.updated_by
WHERE d.region_id = $1
  AND d.id = $2
  AND d.deleted_at IS NULL;

-- name: ListActiveDistrictsByRegionID :many
SELECT d.id,
       d.name
FROM districts AS d
         JOIN regions AS r ON r.id = d.region_id AND r.deleted_at IS NULL
WHERE d.region_id = $1
  AND d.deleted_at IS NULL
ORDER BY d.name, d.id;

-- name: ListInfiniteActiveDistrictsByRegionID :many
SELECT d.id,
       d.name
FROM districts AS d
         JOIN regions AS r ON r.id = d.region_id AND r.deleted_at IS NULL
WHERE d.region_id = $1
  AND d.deleted_at IS NULL
  AND (sqlc.narg('cursor_id')::uuid IS NULL OR d.id > sqlc.narg('cursor_id')::uuid)
ORDER BY d.id
LIMIT 101;

-- name: UpdateRegion :one
UPDATE regions
SET name       = $2,
    updated_at = now(),
    updated_by = $3
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;

-- name: DeleteRegion :one
UPDATE regions
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;

-- name: UpdateDistrict :one
UPDATE districts AS d
SET name       = $3,
    updated_at = now(),
    updated_by = $4
WHERE d.region_id = $1
  AND d.id = $2
  AND d.deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM regions WHERE regions.id = d.region_id AND regions.deleted_at IS NULL)
RETURNING d.id;

-- name: DeleteDistrict :one
UPDATE districts AS d
SET deleted_at = now(),
    deleted_by = $3
WHERE d.region_id = $1
  AND d.id = $2
  AND d.deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM regions WHERE regions.id = d.region_id AND regions.deleted_at IS NULL)
RETURNING d.id;