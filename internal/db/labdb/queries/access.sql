-- name: CredentialsOfMember :many
SELECT * FROM access_token WHERE member_id = ? ORDER BY id;

-- name: CredentialByValue :one
-- Whoever holds a credential, active or not: (kind, value) is unique.
SELECT * FROM access_token WHERE kind = ? AND value = ?;

-- name: AddCredential :one
INSERT INTO access_token (member_id, kind, value, label) VALUES (?, ?, ?, ?) RETURNING id;

-- name: SetCredentialActive :exec
UPDATE access_token SET active = @active, label = @label WHERE id = @id;

-- name: CapabilitiesOfMember :many
SELECT * FROM member_capability WHERE member_id = ? ORDER BY granted_on, id;

-- name: GrantCapability :one
INSERT INTO member_capability (member_id, capability, granted_on) VALUES (?, ?, ?) RETURNING id;

-- name: RevokeCapability :exec
UPDATE member_capability SET revoked_on = @revoked_on WHERE id = @id;

-- name: MemberVersion :one
SELECT version FROM member WHERE id = ?;

-- name: BumpMemberVersion :one
UPDATE member SET version = version + 1 WHERE id = ? RETURNING version;

-- name: RecordMemberChange :exec
INSERT INTO member_change (actor, member_id, action, detail) VALUES (?, ?, ?, ?);
