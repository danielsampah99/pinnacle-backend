-- name: CreateBranch :one
INSERT INTO branches (code, name, description, created_by, is_head_office)
VALUES ($1, $2, $3, $4, $5)
RETURNING id;

-- name: GetBranchByID :one
SELECT b.id,
       b.code,
       b.name,
       b.description,
       b.is_head_office,
       b.created_at,
       b.created_by,
       creator.display_name AS created_by_name,
       b.updated_at,
       b.updated_by,
       updater.display_name AS updated_by_name
FROM branches AS b
         LEFT JOIN users AS creator ON creator.id = b.created_by
         LEFT JOIN users AS updater ON updater.id = b.updated_by
WHERE b.id = $1
  AND b.deleted_at IS NULL;


-- name: ListActiveBranches :many
SELECT id, code, name, description, is_head_office
FROM branches
WHERE deleted_at IS NULL
  AND (sqlc.narg('is_head_office')::boolean IS NULL OR is_head_office = sqlc.narg('is_head_office')::boolean)
ORDER BY name, code;


-- name: ListInfiniteActiveBranches :many
SELECT id, code, name, description, is_head_office
FROM branches
WHERE deleted_at IS NULL
  AND (sqlc.narg('is_head_office')::boolean IS NULL OR is_head_office = sqlc.narg('is_head_office')::boolean)
  AND (sqlc.narg('cursor_id')::uuid IS NULL OR id > sqlc.narg('cursor_id')::uuid)
ORDER BY id
LIMIT 100;


-- name: UpdateBranch :one
UPDATE branches
SET code           = $2,
    name           = $3,
    description    = $4,
    is_head_office = $5,
    updated_at     = now(),
    updated_by     = $6
WHERE branches.id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteBranch :exec
UPDATE branches
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL;


-- name: CreateDepartment :one
INSERT INTO departments (code, name, description, created_by)
VALUES ($1, $2, $3, $4)
RETURNING id;


-- name: GetDepartmentByID :one
SELECT d.id,
       d.code,
       d.name,
       d.description,
       d.created_at,
       d.created_by,
       creator.display_name AS created_by_name,
       d.updated_at,
       d.updated_by,
       updater.display_name AS updated_by_name
FROM departments AS d
         LEFT JOIN users AS creator ON creator.id = d.created_by
         LEFT JOIN users AS updater ON updater.id = d.updated_by
WHERE d.id = $1
  AND d.deleted_at IS NULL;


-- name: ListActiveDepartments :many
SELECT id, code, name, description
FROM departments
WHERE deleted_at IS NULL
ORDER BY name, created_at desc;


-- name: ListInfiniteActiveDepartments :many
SELECT id, code, name, description
FROM departments
WHERE deleted_at IS NULL
  AND (sqlc.narg('cursor_id')::uuid IS NULL OR id > sqlc.narg('cursor_id')::uuid)
ORDER BY name, created_at
LIMIT 100;


-- name: UpdateDepartment :one
UPDATE departments
SET code        = $2,
    name        = $3,
    description = $4,
    updated_at  = now(),
    updated_by  = $5
WHERE departments.id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteDepartment :exec
UPDATE departments
SET deleted_at = now(),
    deleted_by = $1
WHERE id = $2
  AND deleted_at IS NULL;