-- name: CreateMember :one
-- A NULL id lets SQLite pick the next one.
INSERT INTO member (id, first_names, last_name, nick, email, phone, language,
                    municipality, birth_year, joined_on, notes)
VALUES (sqlc.narg('id'), @first_names, @last_name, @nick, @email, @phone, @language,
        @municipality, @birth_year, @joined_on, @notes)
RETURNING id;

-- name: MemberIDTaken :one
SELECT EXISTS (SELECT 1 FROM member WHERE id = ?) AS taken;

-- name: ReferenceHolder :one
-- Who holds a reference, as their own or as an alias; 0 if nobody.
SELECT CAST(COALESCE((SELECT id FROM member WHERE reference = @reference),
                     (SELECT member_id FROM payment_alias WHERE kind = 'reference' AND value = @reference),
                     0) AS INTEGER) AS member_id;

-- name: AddReferenceAlias :exec
INSERT INTO payment_alias (member_id, kind, value, note) VALUES (?, 'reference', ?, ?);

-- name: SetMemberReference :exec
UPDATE member SET reference = ? WHERE id = ?;

-- name: GetMember :one
SELECT * FROM member WHERE id = ?;

-- name: ListMembers :many
-- Every member with their balance and the latest period they were charged
-- for (NULL if never). The balance is credits minus debits on their
-- receivables lines, so negative means they owe; it is summed here and never
-- stored. The casts tell sqlc which Go type each computed column has.
SELECT
  m.id, m.reference, m.first_names, m.last_name, m.nick,
  CAST(COALESCE((SELECT SUM(l.credit_cents) - SUM(l.debit_cents)
                 FROM journal_line l JOIN account a ON a.id = l.account_id AND a.role = 'receivables'
                 WHERE l.member_id = m.id), 0) AS CENTS_INTEGER) AS balance_cents,
  CAST((SELECT MAX(e.period) FROM journal_entry e JOIN subscription s ON s.id = e.subscription_id
        WHERE s.member_id = m.id) AS DATE_TEXT) AS last_charged_period
FROM member m
ORDER BY COALESCE(m.last_name, m.first_names), m.first_names, m.id;

-- name: MemberByReference :one
-- The member whose own reference, or a reference from before, this is.
SELECT id FROM member WHERE reference = @reference
UNION
SELECT member_id FROM payment_alias WHERE kind = 'reference' AND value = @reference
LIMIT 1;

-- name: AddInterval :exec
INSERT INTO membership_interval (member_id, started_on, ended_on, reason) VALUES (?, ?, ?, ?);

-- name: IntervalsOfMember :many
SELECT started_on, ended_on, reason FROM membership_interval
WHERE member_id = ? ORDER BY started_on;

-- name: AllIntervals :many
SELECT member_id, started_on, ended_on, reason FROM membership_interval
ORDER BY member_id, started_on;

-- name: AddSubscription :one
INSERT INTO subscription (member_id, plan_id, starts_on, ends_on, note)
VALUES (?, ?, ?, ?, ?)
RETURNING id;

-- name: SubscriptionsOfMember :many
SELECT * FROM subscription_detail WHERE member_id = ? ORDER BY starts_on, id;

-- name: AllSubscriptions :many
SELECT * FROM subscription_detail ORDER BY member_id, starts_on, id;

-- name: ReducedRatesOfMember :many
SELECT * FROM reduced_rate WHERE member_id = ? ORDER BY started_on, id;

-- name: AllReducedRates :many
SELECT * FROM reduced_rate ORDER BY member_id, started_on, id;

-- name: AddReducedRate :one
INSERT INTO reduced_rate (member_id, started_on, ended_on, reason) VALUES (?, ?, ?, ?) RETURNING id;

-- name: EndReducedRate :exec
UPDATE reduced_rate SET ended_on = ? WHERE id = ?;

-- name: DeleteReducedRate :exec
DELETE FROM reduced_rate WHERE id = ?;

-- name: ReferenceAliases :many
SELECT value FROM payment_alias WHERE member_id = ? AND kind = 'reference' ORDER BY id;
