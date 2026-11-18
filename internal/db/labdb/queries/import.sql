-- Queries for importing members from another system (internal/importer).
-- Their names start with Import, so they cannot clash with the everyday queries.

-- name: ImportCreateMember :exec
-- A member brought over with the id they had, so the reference derived from
-- it stays the same.
INSERT INTO member (id, reference, first_names, last_name, nick, email, language,
                    municipality, joined_on, notes)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ImportMemberExists :one
SELECT EXISTS (SELECT 1 FROM member WHERE id = ?);

-- name: ImportReferenceHolder :one
-- Who has a reference, as their own or as one from before; 0 if nobody.
SELECT CAST(COALESCE(
  (SELECT id FROM member WHERE reference = @reference),
  (SELECT member_id FROM payment_alias WHERE kind = 'reference' AND value = @reference),
  0) AS INTEGER);

-- name: ImportTokenHolder :one
-- Who has a credential; 0 if nobody.
SELECT CAST(COALESCE(
  (SELECT member_id FROM access_token WHERE kind = @kind AND value = @value), 0) AS INTEGER);

-- name: ImportWasImported :one
-- Whether a member was created by an import of this kind.
SELECT EXISTS (SELECT 1 FROM member_change WHERE member_id = @member_id AND action = @action);

-- name: ImportSourcedEntries :many
-- A member's journal entries from one source, with what each did to their
-- receivable (positive: credited) and whether it was a recurring charge.
SELECT e.source_id,
       CAST(e.recurring_charge_id IS NOT NULL AS INTEGER) AS is_charge,
       CAST(COALESCE(SUM(l.credit_cents) - SUM(l.debit_cents), 0) AS CENTS_INTEGER) AS amount_cents
FROM journal_entry e
JOIN journal_line l ON l.entry_id = e.id
JOIN account a ON a.id = l.account_id AND a.role = 'receivables'
WHERE e.source = @source AND l.member_id = @member_id
GROUP BY e.id
ORDER BY e.source_id;

-- name: ImportReceivableTotals :one
-- How many lines a member has on the receivables account, and their balance.
SELECT COUNT(*) AS lines,
       CAST(COALESCE(SUM(l.credit_cents) - SUM(l.debit_cents), 0) AS CENTS_INTEGER) AS balance_cents
FROM journal_line l
JOIN account a ON a.id = l.account_id AND a.role = 'receivables'
WHERE l.member_id = ?;

-- name: ImportAddAccessToken :exec
INSERT INTO access_token (member_id, kind, value, label) VALUES (?, ?, ?, ?);

-- name: ImportGrantCapability :exec
INSERT INTO member_capability (member_id, capability, granted_on, revoked_on) VALUES (?, ?, ?, ?);

-- name: ImportAddPaymentAlias :exec
INSERT INTO payment_alias (member_id, kind, value, note) VALUES (?, ?, ?, ?);

-- name: ImportRecordChange :exec
INSERT INTO member_change (actor, member_id, action, detail) VALUES (?, ?, ?, ?);
