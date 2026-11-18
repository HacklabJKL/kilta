-- Queries for the bank account as a whole (internal/finance). Their names
-- start with Bank, so they cannot clash with the everyday queries.

-- name: BankSetting :one
SELECT * FROM bank_setting WHERE id = 1;

-- name: BankPinBusinessID :exec
-- Only the first statement that names one pins it.
INSERT INTO bank_setting (id, business_id) VALUES (1, @business_id)
ON CONFLICT (id) DO UPDATE SET business_id = excluded.business_id
WHERE bank_setting.business_id IS NULL;

-- name: BankSetCreditFrom :exec
-- Set once; a second call changes nothing.
INSERT INTO bank_setting (id, credit_from_date, credit_from_set_by, credit_from_set_at)
VALUES (1, @credit_from_date, @set_by, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
ON CONFLICT (id) DO UPDATE SET credit_from_date = excluded.credit_from_date,
  credit_from_set_by = excluded.credit_from_set_by, credit_from_set_at = excluded.credit_from_set_at
WHERE bank_setting.credit_from_date IS NULL;

-- name: BankLastRegistryEntry :one
-- The day of the latest entry brought over from the old register; NULL if
-- none.
SELECT CAST(MAX(entry_date) AS DATE_TEXT) AS last_on
FROM journal_entry WHERE source = 'registry';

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

-- name: BankTransactionBySource :one
SELECT id, category_id FROM bank_transaction WHERE source = ? AND source_id = ?;

-- name: BankAddTransaction :exec
INSERT INTO bank_transaction
  (source, source_id, booked_on, value_date, amount_cents, kind, counterparty,
   description, reference, message, category_id, imported_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: BankSetCategory :exec
UPDATE bank_transaction SET category_id = ? WHERE id = ?;

-- name: BankStoredBetween :many
-- What is stored from one source for a period, to tell what a statement of
-- it no longer lists.
SELECT source_id, booked_on, amount_cents, counterparty FROM bank_transaction
WHERE source = @source AND booked_on >= @from_date AND booked_on <= @to_date
ORDER BY booked_on, id;

-- name: BankEntryExists :one
SELECT EXISTS (SELECT 1 FROM journal_entry WHERE source = ? AND source_id = ?);
