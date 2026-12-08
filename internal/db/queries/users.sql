-- name: CreateUser :one
INSERT INTO users (
    email,
    password_hash,
    display_name,
    branch_id,
    department_id,
    must_change_password
)
VALUES ($1, $2, $3, $4, $5, true)
RETURNING id, email, display_name, branch_id, department_id, must_change_password, created_at, updated_at;

-- name: GetActiveUserByID :one
SELECT id, email, display_name, branch_id, department_id, must_change_password, created_at, updated_at
FROM users
WHERE id = $1 AND deleted_at IS NULL;