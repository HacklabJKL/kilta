-- name: RecordDirectoryChange :exec
-- Every change made at the identity provider from here, with the person
-- behind it. The provider's own log only shows the service account.
INSERT INTO directory_change (actor, action, target_user, target_label, detail)
VALUES (?, ?, ?, ?, ?);

-- name: RecentDirectoryChanges :many
SELECT * FROM directory_change ORDER BY id DESC LIMIT ?;

-- name: UnlinkIdentity :one
-- Only the link: the account at the provider is left as it is.
DELETE FROM member_identity WHERE id = @id AND member_id = @member_id RETURNING *;

-- name: LinkedMembers :many
-- Which member each sign-in at an issuer is linked to.
SELECT member_identity.subject, member.id AS member_id, member.first_names, member.last_name
FROM member_identity JOIN member ON member.id = member_identity.member_id
WHERE member_identity.issuer = ?;
