-- Queries for the bank account as a whole (internal/finance). Their names
-- start with Bank, so they cannot clash with the everyday queries.

-- name: BankSetting :one
SELECT * FROM bank_setting WHERE id = 1;

-- name: BankPinBusinessID :exec
-- Only the first statement that names one pins it.
INSERT INTO bank_setting (id, business_id) VALUES (1, @business_id)
ON CONFLICT (id) DO UPDATE SET business_id = excluded.business_id
WHERE bank_setting.business_id IS NULL;

-- name: BankPinIBAN :exec
-- Only the first statement that names one pins it.
INSERT INTO bank_setting (id, iban) VALUES (1, @iban)
ON CONFLICT (id) DO UPDATE SET iban = excluded.iban
WHERE bank_setting.iban IS NULL;

-- name: BankSetCreditFrom :exec
-- Set once; a second call changes nothing.
INSERT INTO bank_setting (id, credit_from_date, credit_from_set_by, credit_from_set_at)
VALUES (1, @credit_from_date, @set_by, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
ON CONFLICT (id) DO UPDATE SET credit_from_date = excluded.credit_from_date,
  credit_from_set_by = excluded.credit_from_set_by, credit_from_set_at = excluded.credit_from_set_at
WHERE bank_setting.credit_from_date IS NULL;

-- name: BankLastOpeningEntry :one
-- The day of the latest entry against the opening balances account, an
-- opening balance or a past entry: bank data must not credit members with
-- what those already count. NULL if none. A reversal is left out: it is
-- dated the day it is made.
SELECT CAST(MAX(e.entry_date) AS DATE_TEXT) AS last_on
FROM journal_entry e
WHERE e.reverses_id IS NULL AND EXISTS (
  SELECT 1 FROM journal_line l JOIN account a ON a.id = l.account_id AND a.role = 'opening_balances'
  WHERE l.entry_id = e.id);

-- name: BankEnsureCategory :one
INSERT INTO bank_category (name) VALUES (?)
ON CONFLICT (name) DO UPDATE SET name = excluded.name
RETURNING id;

-- name: BankCategoryExists :one
SELECT EXISTS (SELECT 1 FROM bank_category WHERE name = ?);

-- name: BankCategoryName :one
SELECT name FROM bank_category WHERE id = ?;

-- name: BankDeleteUnusedCategories :exec
DELETE FROM bank_category
WHERE id NOT IN (SELECT category_id FROM bank_transaction WHERE category_id IS NOT NULL);

-- name: BankCategories :many
-- Categories in use.
SELECT id, name FROM bank_category
WHERE id IN (SELECT category_id FROM bank_transaction)
ORDER BY name;

-- name: BankTransactionByBankID :one
SELECT * FROM bank_transaction WHERE source = ? AND bank_id = ?;

-- name: BankTransactionByComputedID :one
SELECT * FROM bank_transaction WHERE source = ? AND computed_id = ?;

-- name: BankUnpaired :many
-- The transactions on a day for an amount that no file of the kind of the
-- one being imported has listed yet (with has_bank_id, a file with ids;
-- without, one without): what a row of it may be the same transaction as.
SELECT * FROM bank_transaction
WHERE source = @source AND booked_on = @booked_on AND amount_cents = @amount_cents
  AND CASE WHEN CAST(@has_bank_id AS INTEGER) = 1 THEN bank_id IS NULL ELSE computed_id IS NULL END
ORDER BY id;

-- name: BankAddTransaction :one
INSERT INTO bank_transaction
  (source, bank_id, computed_id, booked_on, value_date, amount_cents, kind, counterparty,
   description, reference, message, category_id, imported_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id;

-- name: BankUpdateTransaction :exec
-- A stored transaction as another of the bank's files describes it too.
UPDATE bank_transaction SET bank_id = ?, computed_id = ?, value_date = ?, kind = ?,
  counterparty = ?, description = ?, reference = ?, message = ?
WHERE id = ?;

-- name: BankSetEntry :exec
UPDATE bank_transaction SET entry_id = ? WHERE id = ?;

-- name: BankSetCategory :exec
UPDATE bank_transaction SET category_id = ? WHERE id = ?;

-- name: BankStoredBetween :many
-- What is stored from one source for a period, to tell what a statement of
-- it no longer lists.
SELECT id, booked_on, amount_cents, counterparty FROM bank_transaction
WHERE source = @source AND booked_on >= @from_date AND booked_on <= @to_date
ORDER BY booked_on, id;

-- name: BankEntryExists :one
SELECT EXISTS (SELECT 1 FROM journal_entry WHERE source = ? AND source_id = ?);

-- name: BankYears :many
SELECT DISTINCT CAST(substr(booked_on, 1, 4) AS INTEGER) AS year
FROM bank_transaction ORDER BY year DESC;

-- name: BankCategoryTotals :many
-- Money in and out between two days, by category.
SELECT t.category_id, CAST(COALESCE(c.name, '') AS TEXT) AS name,
       CAST(t.amount_cents > 0 AS INTEGER) AS income,
       CAST(SUM(t.amount_cents) AS CENTS_INTEGER) AS total_cents, COUNT(*) AS count
FROM bank_transaction t LEFT JOIN bank_category c ON c.id = t.category_id
WHERE t.booked_on BETWEEN @from_date AND @to_date
GROUP BY t.category_id, t.amount_cents > 0
ORDER BY ABS(SUM(t.amount_cents)) DESC;

-- name: BankSpan :one
SELECT CAST(MIN(booked_on) AS DATE_TEXT) AS first_on, CAST(MAX(booked_on) AS DATE_TEXT) AS last_on
FROM bank_transaction WHERE booked_on BETWEEN @from_date AND @to_date;

-- name: BankMovement :one
-- The transactions booked after one day and on or before another.
SELECT CAST(COALESCE(SUM(amount_cents), 0) AS CENTS_INTEGER) AS total_cents
FROM bank_transaction WHERE booked_on > @after_date AND booked_on <= @to_date;

-- name: BankLastBooked :one
SELECT CAST(MAX(booked_on) AS DATE_TEXT) AS last_on FROM bank_transaction;

-- name: BankBalances :many
SELECT * FROM bank_balance ORDER BY as_of;

-- name: BankBalanceOnOrBefore :one
SELECT * FROM bank_balance WHERE as_of <= ? ORDER BY as_of DESC LIMIT 1;

-- name: BankBalanceAfter :one
SELECT * FROM bank_balance WHERE as_of > ? ORDER BY as_of LIMIT 1;

-- name: BankRecordBalance :exec
INSERT INTO bank_balance (as_of, amount_cents, recorded_by) VALUES (?, ?, ?)
ON CONFLICT (as_of) DO UPDATE SET amount_cents = excluded.amount_cents,
  recorded_by = excluded.recorded_by, recorded_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now');

-- name: BankDeleteBalance :exec
DELETE FROM bank_balance WHERE as_of = ?;

-- name: BankTransactions :many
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
LEFT JOIN journal_entry e ON e.id = t.entry_id
WHERE t.booked_on BETWEEN @from_date AND @to_date
  AND (CAST(@category_id AS INTEGER) = 0 OR t.category_id = @category_id)
  AND (CAST(@uncategorised AS INTEGER) = 0 OR t.category_id IS NULL)
ORDER BY t.booked_on DESC, t.id DESC;

-- A past payment (finance.PostPastEntry) is a credit to a member's
-- receivable against the opening balances account, that is not an opening
-- balance, a reversal or undone. The queries about them below repeat that.

-- name: BankPastPaymentCandidates :many
-- Stored money in that was never posted, beside a past payment of the member
-- whose reference it carries, for the same amount on its booking day or
-- value date, where neither is linked yet. With a member, only theirs; with
-- a day, only past payments on it. Pairs on the booking day come first. Rows
-- are found by day and amount, which are indexed, before their reference is
-- looked up; the unary + keeps SQLite off the entry_id and reverses_id
-- indexes, which it otherwise prefers and which match nearly every row.
WITH past AS (
  SELECT e.id AS entry_id, e.entry_date, l.member_id, l.credit_cents
  FROM journal_entry e
  JOIN journal_line l ON l.entry_id = e.id AND l.credit_cents > 0 AND l.member_id IS NOT NULL
  JOIN account r ON r.id = l.account_id AND r.role = 'receivables'
  WHERE +e.reverses_id IS NULL AND e.source IS NOT 'registry'
    AND (CAST(@member_id AS INTEGER) = 0 OR l.member_id = @member_id)
    AND (CAST(@on AS TEXT) = '' OR e.entry_date = @on)
    AND EXISTS (SELECT 1 FROM journal_line o JOIN account a ON a.id = o.account_id AND a.role = 'opening_balances'
                WHERE o.entry_id = e.id)
    AND NOT EXISTS (SELECT 1 FROM journal_entry x WHERE x.reverses_id = e.id)
    AND NOT EXISTS (SELECT 1 FROM bank_transaction b WHERE b.entry_id = e.id)
),
pairs AS (
  SELECT t.id AS transaction_id, p.entry_id, p.member_id, t.reference, t.booked_on, 1 AS on_booked
  FROM past p
  JOIN bank_transaction t ON t.booked_on = p.entry_date AND t.amount_cents = p.credit_cents
  WHERE +t.entry_id IS NULL AND t.reference IS NOT NULL
  UNION ALL
  SELECT t.id, p.entry_id, p.member_id, t.reference, t.booked_on, 0
  FROM past p
  JOIN bank_transaction t ON t.value_date = p.entry_date AND t.amount_cents = p.credit_cents
  WHERE +t.entry_id IS NULL AND t.reference IS NOT NULL AND t.booked_on <> p.entry_date
)
SELECT c.transaction_id, c.entry_id
FROM pairs c
WHERE c.member_id = COALESCE(
  (SELECT m.id FROM member m WHERE m.reference = c.reference),
  (SELECT a.member_id FROM payment_alias a WHERE a.kind = 'reference' AND a.value = c.reference),
  (SELECT i.member_id FROM invoice i WHERE i.reference = c.reference))
ORDER BY c.on_booked DESC, c.booked_on, c.transaction_id, c.entry_id;

-- name: BankTransactionOfEntry :one
SELECT id FROM bank_transaction WHERE entry_id = ?;

-- name: BankUnmatchedPastPayments :many
-- Past payments that no bank row is linked to, within the days the stored
-- bank data covers: paid in cash, say, or recorded with another day or
-- amount than the bank has.
SELECT e.id AS entry_id, e.entry_date, CAST(l.member_id AS INTEGER) AS member_id,
       l.credit_cents AS amount_cents, e.description
FROM journal_entry e
JOIN journal_line l ON l.entry_id = e.id AND l.credit_cents > 0 AND l.member_id IS NOT NULL
JOIN account r ON r.id = l.account_id AND r.role = 'receivables'
WHERE e.reverses_id IS NULL AND e.source IS NOT 'registry'
  AND EXISTS (SELECT 1 FROM journal_line o JOIN account a ON a.id = o.account_id AND a.role = 'opening_balances'
              WHERE o.entry_id = e.id)
  AND NOT EXISTS (SELECT 1 FROM journal_entry x WHERE x.reverses_id = e.id)
  AND NOT EXISTS (SELECT 1 FROM bank_transaction b WHERE b.entry_id = e.id)
  AND e.entry_date >= (SELECT MIN(booked_on) FROM bank_transaction)
  AND e.entry_date <= (SELECT MAX(booked_on) FROM bank_transaction)
ORDER BY e.entry_date, e.id;

-- name: BankUnmatchedMemberPayments :many
-- Stored money in that was never posted and carries a member's reference,
-- with no past payment linked to it, within the days the past entries cover:
-- a payment the other system did not record, or recorded differently.
WITH past AS (
  SELECT e.entry_date
  FROM journal_entry e
  WHERE e.reverses_id IS NULL AND e.source IS NOT 'registry'
    AND EXISTS (SELECT 1 FROM journal_line o JOIN account a ON a.id = o.account_id AND a.role = 'opening_balances'
                WHERE o.entry_id = e.id)
),
unposted AS (
  SELECT t.id, t.booked_on, t.amount_cents, t.counterparty, t.reference,
         COALESCE((SELECT m.id FROM member m WHERE m.reference = t.reference),
                  (SELECT a.member_id FROM payment_alias a WHERE a.kind = 'reference' AND a.value = t.reference),
                  (SELECT i.member_id FROM invoice i WHERE i.reference = t.reference)) AS member_id
  FROM bank_transaction t
  WHERE t.entry_id IS NULL AND t.amount_cents > 0 AND t.reference IS NOT NULL
)
SELECT u.id, u.booked_on, u.amount_cents, u.counterparty, u.reference, CAST(u.member_id AS INTEGER) AS member_id
FROM unposted u
WHERE u.member_id IS NOT NULL
  AND u.booked_on >= (SELECT MIN(entry_date) FROM past)
  AND u.booked_on <= (SELECT MAX(entry_date) FROM past)
ORDER BY u.booked_on, u.id;
