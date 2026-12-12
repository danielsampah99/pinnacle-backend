-- name: CreateBank :one
INSERT INTO banks (name, prefix, swift_code, created_by)
VALUES ($1, $2, $3, $4)
RETURNING id;

-- name: GetBankByID :one
SELECT b.id,
       b.name,
       b.prefix,
       b.swift_code,
       b.created_at,
       b.created_by,
       creator.display_name AS created_by_name,
       b.updated_at,
       b.updated_by,
       updater.display_name AS updated_by_name
FROM banks AS b
         LEFT JOIN users AS creator ON creator.id = b.created_by
         LEFT JOIN users AS updater ON updater.id = b.updated_by
WHERE b.id = $1
  AND b.deleted_at IS NULL;

-- name: ListActiveBanks :many
SELECT b.id,
       b.name,
       b.prefix,
       b.swift_code,
       count(bb.id)::bigint AS active_branch_count
FROM banks AS b
         LEFT JOIN bank_branches AS bb ON bb.bank_id = b.id AND bb.deleted_at IS NULL
WHERE b.deleted_at IS NULL
GROUP BY b.id
ORDER BY b.name;

-- name: ListInfiniteActiveBanks :many
SELECT b.id,
       b.name,
       b.prefix,
       b.swift_code,
       count(bb.id)::bigint AS active_branch_count
FROM banks AS b
         LEFT JOIN bank_branches AS bb ON bb.bank_id = b.id AND bb.deleted_at IS NULL
WHERE b.deleted_at IS NULL
  AND (sqlc.narg('cursor_id')::uuid IS NULL OR b.id > sqlc.narg('cursor_id')::uuid)
GROUP BY b.id
ORDER BY b.id
LIMIT 101;

-- name: ListActiveBankBranches :many
SELECT bb.id, bb.bank_id, bb.name
FROM bank_branches AS bb
         JOIN banks AS b ON b.id = bb.bank_id AND b.deleted_at IS NULL
WHERE bb.bank_id = $1
  AND bb.deleted_at IS NULL
ORDER BY bb.name, bb.id;

-- name: ListInfiniteActiveBankBranches :many
SELECT bb.id, bb.bank_id, bb.name
FROM bank_branches AS bb
         JOIN banks AS b ON b.id = bb.bank_id AND b.deleted_at IS NULL
WHERE bb.bank_id = $1
  AND bb.deleted_at IS NULL
  AND (sqlc.narg('cursor_id')::uuid IS NULL OR bb.id > sqlc.narg('cursor_id')::uuid)
ORDER BY bb.id
LIMIT 101;

-- name: CreateBankBranch :one
INSERT INTO bank_branches (bank_id, name, created_by)
SELECT $1, $2, $3
FROM banks
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id as bank_branch_id, bank_id;

-- name: GetBankBranchByID :one
SELECT bb.id,
       bb.bank_id,
       bb.name,
       bb.created_at,
       bb.created_by,
       creator.display_name AS created_by_name,
       bb.updated_at,
       bb.updated_by,
       updater.display_name AS updated_by_name
FROM bank_branches AS bb
         JOIN banks AS b ON b.id = bb.bank_id AND b.deleted_at IS NULL
         LEFT JOIN users AS creator ON creator.id = bb.created_by
         LEFT JOIN users AS updater ON updater.id = bb.updated_by
WHERE bb.bank_id = $1
  AND bb.id = $2
  AND bb.deleted_at IS NULL;

-- name: UpdateBankBranch :one
UPDATE bank_branches AS bb
SET name       = $3,
    updated_at = now(),
    updated_by = $4
WHERE bb.bank_id = $1
  AND bb.id = $2
  AND bb.deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM banks WHERE banks.id = bb.bank_id AND banks.deleted_at IS NULL)
RETURNING id;

-- name: DeleteBankBranch :one
UPDATE bank_branches AS bb
SET deleted_at = now(),
    deleted_by = $3
WHERE bb.bank_id = $1
  AND bb.id = $2
  AND bb.deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM banks WHERE banks.id = bb.bank_id AND banks.deleted_at IS NULL)
RETURNING id;

-- name: UpdateBank :one
UPDATE banks
SET name       = $2,
    prefix     = $3,
    swift_code = $4,
    updated_at = now(),
    updated_by = $5
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;

-- name: DeleteBank :one
UPDATE banks
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;