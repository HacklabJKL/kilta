-- name: CredentialsOfMember :many
SELECT * FROM access_token WHERE member_id = ? ORDER BY id;

-- name: CredentialByValue :one
-- Whoever holds a credential, active or not: (kind, value) is unique.
SELECT * FROM access_token WHERE kind = ? AND value = ?;

-- name: AddCredential :one
INSERT INTO access_token (member_id, kind, value, label, active, pending) VALUES (?, ?, ?, ?, ?, ?) RETURNING id;

-- name: SetCredentialState :exec
UPDATE access_token SET active = @active, pending = @pending, label = @label WHERE id = @id;

-- name: DeletePendingCredential :exec
DELETE FROM access_token WHERE id = ? AND pending = 1;

-- name: PendingCredentials :many
-- Credentials members sent in that wait for the board, oldest first.
SELECT access_token.member_id, member.first_names, member.last_name, COUNT(*) AS count
FROM access_token JOIN member ON member.id = access_token.member_id
WHERE access_token.pending = 1
GROUP BY access_token.member_id
ORDER BY MIN(access_token.id);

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
