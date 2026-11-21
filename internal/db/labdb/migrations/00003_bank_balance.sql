-- Known balances of the bank account, for the finance pages.

-- +goose Up

-- Known balances of the bank account at the end of a day, from the bank.
-- Balances are never summed from zero: every other one is derived from the
-- nearest of these and the transactions in between, and each is checked
-- against the one before it.
CREATE TABLE bank_balance (
  as_of        DATE_TEXT PRIMARY KEY CHECK (as_of IS date(as_of)),
  amount_cents CENTS_INTEGER NOT NULL CHECK (typeof(amount_cents) = 'integer'),
  recorded_by  TEXT,
  recorded_at  TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
               CHECK (recorded_at IS strftime('%Y-%m-%dT%H:%M:%SZ', recorded_at))
);

-- +goose Down
-- A lab's database is never migrated down; restore from a backup instead.
SELECT 1;
