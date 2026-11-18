-- name: CreateLab :one
INSERT INTO lab (slug, name, default_language, time_zone) VALUES (?, ?, ?, ?) RETURNING *;

-- name: AddHost :exec
INSERT INTO lab_host (host, lab_id) VALUES (lower(@host), @lab_id);

-- name: SetOIDC :exec
UPDATE lab SET oidc_issuer = @issuer, oidc_client_id = @client_id, oidc_client_secret = @client_secret,
               oidc_scopes = @scopes, board_roles = @board_roles, api_clients = @api_clients
WHERE id = @id;

-- name: ListLabs :many
SELECT * FROM lab ORDER BY slug;

-- name: GetLabBySlug :one
SELECT * FROM lab WHERE slug = ?;

-- name: LabForHost :one
SELECT lab.* FROM lab JOIN lab_host ON lab_host.lab_id = lab.id WHERE lab_host.host = ?;

-- name: HostsOfLab :many
SELECT host FROM lab_host WHERE lab_id = ? ORDER BY host;

-- name: SetDirectory :exec
UPDATE lab SET directory_client_id = @client_id, directory_client_secret = @client_secret,
               directory_member_groups = @member_groups, directory_board_groups = @board_groups,
               directory_admin_roles = @admin_roles, directory_invite_seconds = @invite_seconds
WHERE id = @id;
-- name: SetDoorRoles :exec
UPDATE lab SET door_roles = @door_roles WHERE id = @id;
