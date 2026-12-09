-- name: GetActiveUserByEmail :one
SELECT id, email, password_hash, display_name, must_change_password
FROM users
WHERE lower(email) = lower($1)
  AND deleted_at IS NULL;

-- name: CreateAuthLoginAudit :exec
INSERT INTO auth_login_audits (
    user_id,
    email,
    outcome,
    failure_reason,
    ip_address,
    user_agent
)
VALUES (
    sqlc.narg('user_id'),
    sqlc.narg('email')::text,
    sqlc.arg('outcome'),
    sqlc.narg('failure_reason'),
    NULLIF(sqlc.arg('ip_address')::text, '')::inet,
    sqlc.narg('user_agent')
);

-- name: GetActiveUserPasswordByID :one
SELECT password_hash
FROM users
WHERE id = $1
  AND deleted_at IS NULL;

-- name: ChangeUserPassword :one
WITH updated_user AS (
    UPDATE users
        SET password_hash = sqlc.arg('new_password_hash'),
            must_change_password = false,
            updated_at = now()
        WHERE id = sqlc.arg('user_id')
            AND password_hash = sqlc.arg('current_password_hash')
            AND deleted_at IS NULL
            AND EXISTS (SELECT 1
                        FROM user_sessions
                        WHERE user_sessions.token_hash = sqlc.arg('session_token_hash')
                          AND user_sessions.user_id = sqlc.arg('user_id')
                          AND user_sessions.revoked_at IS NULL
                          AND user_sessions.expires_at > now())
        RETURNING id),
     revoked_sessions AS (
         UPDATE user_sessions
             SET revoked_at = now()
             WHERE user_id IN (SELECT id FROM updated_user)
                 AND token_hash <> sqlc.arg('session_token_hash')
                 AND revoked_at IS NULL
             RETURNING token_hash)
SELECT id
FROM updated_user;

-- name: CreateUserSession :exec
INSERT INTO user_sessions (token_hash, user_id, expires_at)
VALUES ($1, $2, $3);

-- name: GetActiveUserSession :one
SELECT u.id, u.email, u.display_name, u.must_change_password, s.expires_at
FROM user_sessions AS s
         JOIN users AS u ON u.id = s.user_id
WHERE s.token_hash = $1
  AND s.revoked_at IS NULL
  AND s.expires_at > now()
  AND u.deleted_at IS NULL;

-- name: DeleteExpiredOrRevokedUserSessions :execrows
DELETE
FROM user_sessions
WHERE expires_at <= now()
   OR revoked_at IS NOT NULL;

-- name: RevokeUserSession :exec
UPDATE user_sessions
SET revoked_at = now()
WHERE token_hash = $1
  AND revoked_at IS NULL;