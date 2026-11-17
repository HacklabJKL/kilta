-- name: MemberByIdentity :one
SELECT member_id FROM member_identity WHERE issuer = ? AND subject = ?;

-- name: LinkIdentity :exec
-- Linking is always a person's decision, never a match on name or email:
-- getting it wrong shows someone another person's finances.
INSERT INTO member_identity (member_id, issuer, subject, claim_name, claim_email, claim_username, linked_by)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: IdentitiesOfMember :many
SELECT * FROM member_identity WHERE member_id = ? ORDER BY linked_at;

-- name: HasRole :one
-- A role granted here rather than at the identity provider: a local override.
SELECT EXISTS (SELECT 1 FROM member_role WHERE member_id = ? AND role = ?);

-- name: GrantRole :exec
INSERT INTO member_role (member_id, role) VALUES (?, ?) ON CONFLICT DO NOTHING;
