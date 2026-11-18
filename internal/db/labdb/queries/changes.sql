-- Changes to members made by the board: details, status, fees, and the
-- version and history that go with them. See labdb/changes.go.

-- name: MemberIDs :many
SELECT id FROM member ORDER BY id;

-- MemberVersion, BumpMemberVersion and RecordMemberChange are written as in
-- the door-access branch (queries/access.sql), so whichever lands second
-- deletes its copy.

-- name: MemberVersion :one
SELECT version FROM member WHERE id = ?;

-- name: BumpMemberVersion :one
UPDATE member SET version = version + 1 WHERE id = ? RETURNING version;

-- name: UpdateMemberDetails :exec
-- Every detail at once: the caller reads the member, applies what was asked
-- for and writes the result. The reference is not here; it never changes.
UPDATE member SET first_names = ?, last_name = ?, nick = ?, email = ?, phone = ?,
                  language = ?, municipality = ?, birth_year = ?, joined_on = ?, notes = ?
WHERE id = ?;

-- name: SetJoinedOn :exec
UPDATE member SET joined_on = ? WHERE id = ?;

-- name: RecordMemberChange :exec
INSERT INTO member_change (actor, member_id, action, detail) VALUES (?, ?, ?, ?);

-- name: MemberHistory :many
SELECT * FROM member_change WHERE member_id = ? ORDER BY id;

-- name: LatestInterval :one
SELECT * FROM membership_interval WHERE member_id = ?
ORDER BY started_on DESC, id DESC LIMIT 1;

-- name: UpdateInterval :exec
UPDATE membership_interval SET ended_on = ?, reason = ? WHERE id = ?;

-- name: LastChargedPeriod :one
-- The latest period of a recurring charge that has been posted, or NULL.
SELECT CAST(MAX(period) AS DATE_TEXT) AS period FROM journal_entry
WHERE recurring_charge_id = CAST(@recurring_charge_id AS INTEGER);

-- name: EndRecurringCharge :exec
UPDATE recurring_charge SET ends_on = ? WHERE id = ?;

-- name: ChangeRecurringCharge :exec
-- Only for a charge that has posted nothing yet: posted charges never change.
UPDATE recurring_charge SET amount_cents = ?, every_months = ?, note = ? WHERE id = ?;

-- name: EntryTouchesMember :one
SELECT EXISTS (SELECT 1 FROM journal_line
               WHERE entry_id = @entry_id AND member_id = CAST(@member_id AS INTEGER)) AS touches;

-- name: ReversalsOfMember :many
-- The member's entries that undo another, and which one each undoes, so a
-- page can show what is already reversed.
SELECT DISTINCT e.id, e.reverses_id
FROM journal_entry e JOIN journal_line l ON l.entry_id = e.id
WHERE l.member_id = CAST(@member_id AS INTEGER) AND e.reverses_id IS NOT NULL;

-- name: AccountByCode :one
SELECT * FROM account WHERE code = ?;

-- name: GetInvoice :one
SELECT * FROM invoice WHERE id = ?;
