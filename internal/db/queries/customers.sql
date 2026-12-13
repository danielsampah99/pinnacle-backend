-- name: CreateCustomer :one
INSERT INTO customers (first_name,
                       last_name,
                       customer_number,
                       address,
                       phone_number,
                       birth_date,
                       age,
                       created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;


-- name: GetCustomerByID :one
SELECT c.id,
       c.first_name,
       c.last_name,
       c.customer_number,
       c.address,
       c.phone_number,
       c.birth_date,
       c.age,
       c.created_at,
       creator.display_name AS created_by_name
FROM customers AS c
         LEFT JOIN users AS creator ON creator.id = c.created_by
WHERE c.id = $1
  AND c.deleted_at IS NULL;


-- name: ListActiveCustomers :many
SELECT c.id,
       c.first_name,
       c.last_name,
       c.customer_number,
       c.address,
       c.phone_number,
       c.birth_date,
       c.age,
       c.created_at,
       creator.display_name AS created_by_name
FROM customers AS c
         LEFT JOIN users AS creator ON creator.id = c.created_by
WHERE c.deleted_at IS NULL
  AND (sqlc.narg('cursor_id')::uuid IS NULL OR c.id > sqlc.narg('cursor_id')::uuid)
ORDER BY c.id
LIMIT sqlc.narg('limit')::int;


-- name: UpdateCustomer :one
UPDATE customers
SET first_name      = $2,
    last_name       = $3,
    customer_number = $4,
    address         = $5,
    phone_number    = $6,
    birth_date      = $7,
    age             = $8,
    updated_at      = now(),
    updated_by      = $9
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;


-- name: DeleteCustomer :one
UPDATE customers
SET deleted_at = now(),
    deleted_by = $2
WHERE id = $1
  AND deleted_at IS NULL
RETURNING id;