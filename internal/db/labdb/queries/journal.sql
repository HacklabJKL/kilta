-- name: CreateEntry :one
-- No row comes back when the entry already exists: a period already charged,
-- or a transaction already imported. Both are normal on a re-run.
INSERT INTO journal_entry
  (entry_date, description, recurring_charge_id, period, source, source_id,
   reference, counterparty, message, reverses_id, relates_to_id, created_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING
RETURNING id;

-- name: AddLine :exec
INSERT INTO journal_line (entry_id, account_id, member_id, invoice_id, debit_cents, credit_cents, description)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetEntry :one
SELECT * FROM journal_entry WHERE id = ?;

-- name: LinesOfEntry :many
SELECT * FROM journal_line WHERE entry_id = ? ORDER BY id;

-- name: ChargedPeriods :many
SELECT e.recurring_charge_id, e.period
FROM journal_entry e JOIN recurring_charge r ON r.id = e.recurring_charge_id
WHERE r.member_id = ?;

-- name: StatementOfMember :many
-- A member's lines on the receivables account, oldest first, with what each
-- belongs to so a page can name it: the entry it undoes or is about, if
-- any, and the role of the account on the other side ('bank' for a payment,
-- 'credit_losses' for a write-off; empty when that account has no role, or
-- when the other side is another member's receivable, whose member is then
-- other_member_id).
SELECT e.id AS entry_id, e.entry_date, e.description, e.recurring_charge_id, e.period,
       e.reverses_id, e.relates_to_id, r.name AS charge_name, r.every_months,
       l.debit_cents, l.credit_cents, l.invoice_id, l.description AS line_description,
       CAST(COALESCE((SELECT o.role FROM journal_line ol JOIN account o ON o.id = ol.account_id
                      WHERE ol.entry_id = e.id AND ol.member_id IS NULL
                      ORDER BY ol.id LIMIT 1), '') AS TEXT) AS counter_role,
       CAST(COALESCE((SELECT om.member_id FROM journal_line om
                      WHERE om.entry_id = e.id AND om.member_id <> l.member_id
                      LIMIT 1), 0) AS INTEGER) AS other_member_id
FROM journal_line l
JOIN journal_entry e ON e.id = l.entry_id
JOIN account a ON a.id = l.account_id AND a.role = 'receivables'
LEFT JOIN recurring_charge r ON r.id = e.recurring_charge_id
WHERE l.member_id = CAST(@member_id AS INTEGER)
ORDER BY e.entry_date, e.id, l.id;

-- name: UnbalancedEntries :many
-- Entries whose debits and credits differ, or that have fewer than two
-- lines. Always empty unless something wrote around ledger.Entry.
SELECT e.id FROM journal_entry e LEFT JOIN journal_line l ON l.entry_id = e.id
GROUP BY e.id
HAVING COUNT(l.id) < 2 OR SUM(l.debit_cents) <> SUM(l.credit_cents);

-- name: SuspenseEntries :many
-- Payments in the suspense account that nobody has matched yet, with what
-- the bank said about them. labdb.ResolveSuspense marks one matched.
SELECT e.id, e.entry_date, e.reference, e.counterparty, e.message, l.credit_cents
FROM journal_line l
JOIN journal_entry e ON e.id = l.entry_id
JOIN account a ON a.id = l.account_id AND a.role = 'suspense'
WHERE l.credit_cents > 0
  AND NOT EXISTS (SELECT 1 FROM journal_entry x
                  WHERE x.source = 'kilta-suspense' AND x.source_id = CAST(e.id AS TEXT))
ORDER BY e.entry_date, e.id;
