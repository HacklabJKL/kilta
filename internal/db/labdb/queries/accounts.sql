-- name: CreateAccount :one
INSERT INTO account (code, name, type, role) VALUES (?, ?, ?, ?) RETURNING id;

-- name: ListAccounts :many
SELECT * FROM account ORDER BY code;

-- name: GetAccount :one
SELECT * FROM account WHERE id = ?;

-- name: CountAccounts :one
SELECT COUNT(*) FROM account;
