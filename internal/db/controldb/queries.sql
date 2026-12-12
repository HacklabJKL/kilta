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

-- name: SetLabGeneral :exec
UPDATE lab SET name = @name, default_language = @default_language, time_zone = @time_zone WHERE id = @id;

-- name: SetCredentialKinds :exec
UPDATE lab SET credential_kinds = @credential_kinds WHERE id = @id;

-- name: SetRoles :exec
-- Who is who at the provider: the board, the API's clients, the door. The
-- provider itself and the client's secret are set with kilta lab signin.
UPDATE lab SET board_roles = @board_roles, api_clients = @api_clients, door_roles = @door_roles WHERE id = @id;

-- name: SetDirectoryPolicy :exec
-- Which groups the board and directory administrators manage; the client
-- and its secret are set with kilta lab directory.
UPDATE lab SET directory_member_groups = @member_groups, directory_board_groups = @board_groups,
               directory_admin_roles = @admin_roles, directory_invite_seconds = @invite_seconds
WHERE id = @id;

-- name: RecordSettingChange :exec
INSERT INTO lab_setting_change (lab_id, actor, setting, old_value, new_value) VALUES (?, ?, ?, ?, ?);

-- name: SettingChanges :many
SELECT * FROM lab_setting_change WHERE lab_id = ? ORDER BY id DESC LIMIT ?;
