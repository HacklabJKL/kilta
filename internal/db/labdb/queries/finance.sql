-- Queries for the bank account as a whole (internal/finance). Their names
-- start with Finance, so they cannot clash with the everyday queries.

-- name: FinanceSetting :one
SELECT * FROM bank_setting WHERE id = 1;

-- name: FinancePinBusinessID :exec
-- Only the first journal pins it.
INSERT INTO bank_setting (id, holvi_business_id) VALUES (1, @business_id)
ON CONFLICT (id) DO UPDATE SET holvi_business_id = excluded.holvi_business_id
WHERE bank_setting.holvi_business_id IS NULL;

-- name: FinanceSetCreditFrom :exec
-- Set once; a second call changes nothing.
INSERT INTO bank_setting (id, credit_from_date, credit_from_set_by, credit_from_set_at)
VALUES (1, @credit_from_date, @set_by, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
ON CONFLICT (id) DO UPDATE SET credit_from_date = excluded.credit_from_date,
  credit_from_set_by = excluded.credit_from_set_by, credit_from_set_at = excluded.credit_from_set_at
WHERE bank_setting.credit_from_date IS NULL;

-- name: FinanceLastRegistryPayment :one
-- The latest payment the registry import credited to a member; NULL if none.
SELECT CAST(MAX(e.entry_date) AS DATE_TEXT) AS last_on
FROM journal_entry e
JOIN journal_line l ON l.entry_id = e.id AND l.credit_cents > 0
JOIN account a ON a.id = l.account_id AND a.role = 'receivables'
WHERE e.source = 'registry';

-- name: FinanceEnsureCategory :one
INSERT INTO finance_category (name) VALUES (?)
ON CONFLICT (name) DO UPDATE SET name = excluded.name
RETURNING id;

-- name: FinanceCategoryExists :one
SELECT EXISTS (SELECT 1 FROM finance_category WHERE name = ?);

-- name: FinanceDeleteUnusedCategories :exec
DELETE FROM finance_category
WHERE id NOT IN (SELECT category_id FROM bank_transaction WHERE category_id IS NOT NULL);

-- name: FinanceCategories :many
-- Categories in use.
SELECT id, name FROM finance_category
WHERE id IN (SELECT category_id FROM bank_transaction)
ORDER BY name;

-- name: FinanceTransactionBySource :one
SELECT id, category_id FROM bank_transaction WHERE source = ? AND source_id = ?;

-- name: FinanceAddTransaction :exec
INSERT INTO bank_transaction
  (source, source_id, booked_on, value_date, type, subtype, amount_cents, counterparty,
   description, reference, message, category_id, imported_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: FinanceSetCategory :exec
UPDATE bank_transaction SET category_id = ? WHERE id = ?;

-- name: FinanceStoredBetween :many
-- What is stored for a period, to tell what a journal of it no longer lists.
SELECT source_id, booked_on, amount_cents, counterparty FROM bank_transaction
WHERE source = @source AND booked_on >= @from_date AND booked_on <= @to_date
ORDER BY booked_on, id;

-- name: FinanceEntryExists :one
SELECT EXISTS (SELECT 1 FROM journal_entry WHERE source = ? AND source_id = ?);

-- name: FinanceYears :many
SELECT DISTINCT CAST(substr(booked_on, 1, 4) AS INTEGER) AS year
FROM bank_transaction ORDER BY year DESC;

-- name: FinanceCategoryTotals :many
-- Money in and out between two days, by category.
SELECT t.category_id, CAST(COALESCE(c.name, '') AS TEXT) AS name,
       CAST(t.amount_cents > 0 AS INTEGER) AS income,
       CAST(SUM(t.amount_cents) AS CENTS_INTEGER) AS total_cents, COUNT(*) AS count
FROM bank_transaction t LEFT JOIN finance_category c ON c.id = t.category_id
WHERE t.booked_on BETWEEN @from_date AND @to_date
GROUP BY t.category_id, t.amount_cents > 0
ORDER BY ABS(SUM(t.amount_cents)) DESC;

-- name: FinanceSpan :one
SELECT CAST(MIN(booked_on) AS DATE_TEXT) AS first_on, CAST(MAX(booked_on) AS DATE_TEXT) AS last_on
FROM bank_transaction WHERE booked_on BETWEEN @from_date AND @to_date;

-- name: FinanceMovement :one
-- The transactions booked after one day and on or before another.
SELECT CAST(COALESCE(SUM(amount_cents), 0) AS CENTS_INTEGER) AS total_cents
FROM bank_transaction WHERE booked_on > @after_date AND booked_on <= @to_date;

-- name: FinanceLastBooked :one
SELECT CAST(MAX(booked_on) AS DATE_TEXT) AS last_on FROM bank_transaction;

-- name: FinanceBalances :many
SELECT * FROM bank_balance ORDER BY as_of;

-- name: FinanceBalanceOnOrBefore :one
SELECT * FROM bank_balance WHERE as_of <= ? ORDER BY as_of DESC LIMIT 1;

-- name: FinanceBalanceAfter :one
SELECT * FROM bank_balance WHERE as_of > ? ORDER BY as_of LIMIT 1;

-- name: FinanceRecordBalance :exec
INSERT INTO bank_balance (as_of, amount_cents, recorded_by) VALUES (?, ?, ?)
ON CONFLICT (as_of) DO UPDATE SET amount_cents = excluded.amount_cents,
  recorded_by = excluded.recorded_by, recorded_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now');

-- name: FinanceDeleteBalance :exec
DELETE FROM bank_balance WHERE as_of = ?;

-- name: FinanceTransactions :many
-- Transactions between two days, newest first, optionally of one category
-- (or of none), with the member each one was credited to: by the payment
-- posted for it, or by the board taking it out of suspense, or else, for a
-- row that was never posted, by whose reference it carries.
SELECT t.id, t.booked_on, t.amount_cents, t.counterparty, t.description, t.reference, t.message,
       t.category_id,
       CAST(COALESCE(e.id, 0) AS INTEGER) AS entry_id,
       CAST(COALESCE(
         (SELECT l.member_id FROM journal_line l JOIN account a ON a.id = l.account_id AND a.role = 'receivables'
          WHERE l.entry_id = e.id AND l.member_id IS NOT NULL LIMIT 1),
         (SELECT l.member_id FROM journal_entry x JOIN journal_line l ON l.entry_id = x.id
          JOIN account a ON a.id = l.account_id AND a.role = 'receivables'
          WHERE x.source = 'kilta-suspense' AND x.source_id = CAST(e.id AS TEXT) AND l.member_id IS NOT NULL LIMIT 1),
         CASE WHEN e.id IS NULL AND t.amount_cents > 0 AND t.reference IS NOT NULL THEN COALESCE(
           (SELECT m.id FROM member m WHERE m.reference = t.reference),
           (SELECT p.member_id FROM payment_alias p WHERE p.kind = 'reference' AND p.value = t.reference),
           (SELECT i.member_id FROM invoice i WHERE i.reference = t.reference)) END,
         0) AS INTEGER) AS member_id,
       CAST(EXISTS (SELECT 1 FROM journal_line l JOIN account a ON a.id = l.account_id AND a.role = 'suspense'
                    WHERE l.entry_id = e.id AND l.credit_cents > 0)
            AND NOT EXISTS (SELECT 1 FROM journal_entry x
                            WHERE x.source = 'kilta-suspense' AND x.source_id = CAST(e.id AS TEXT)) AS INTEGER) AS in_suspense
FROM bank_transaction t
LEFT JOIN journal_entry e ON e.source = t.source AND e.source_id = t.source_id
WHERE t.booked_on BETWEEN @from_date AND @to_date
  AND (CAST(@category_id AS INTEGER) = 0 OR t.category_id = @category_id)
  AND (CAST(@uncategorised AS INTEGER) = 0 OR t.category_id IS NULL)
ORDER BY t.booked_on DESC, t.id DESC;

-- name: FinanceRecordChange :exec
INSERT INTO member_change (actor, member_id, action, detail) VALUES (?, ?, ?, ?);

-- name: FinanceAccountByCode :one
SELECT * FROM account WHERE code = ?;
