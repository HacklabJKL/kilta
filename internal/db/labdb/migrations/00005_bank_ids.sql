-- A bank can describe the same transactions in more than one file: Holvi's
-- accounting journal has the bookkeeping categories but no ids, its account
-- statement the ids but no categories. A transaction now keeps both kinds of
-- id, so either file recognises it, and the entry posted for it is linked by
-- its id rather than by repeating the transaction's.

-- +goose Up

CREATE TABLE bank_transaction_new (
  id            INTEGER PRIMARY KEY,
  -- The account it is on ('holvi'), whichever of the bank's files it came
  -- from.
  source        TEXT NOT NULL,
  -- The bank's own id for it (Holvi's filing ID), once a file that has ids
  -- listed it.
  bank_id       TEXT,
  -- An id a format computed from the row, for a file without ids of its own
  -- (Holvi's journal), once such a file listed it.
  computed_id   TEXT,
  booked_on     DATE_TEXT NOT NULL CHECK (booked_on IS date(booked_on)),
  value_date    DATE_TEXT CHECK (value_date IS date(value_date)),
  amount_cents  CENTS_INTEGER NOT NULL CHECK (typeof(amount_cents) = 'integer') CHECK (amount_cents <> 0),
  -- The bank's own type for it, as given.
  kind          TEXT,
  counterparty  TEXT,
  description   TEXT,
  -- The payment reference, normalised, when it has one.
  reference     TEXT,
  message       TEXT,
  -- The bank's category as of the latest import of a file that has them;
  -- NULL when it has none.
  category_id   INTEGER REFERENCES bank_category(id) ON DELETE SET NULL,
  -- The entry posted for it: a payment, money into suspense, a provider's
  -- payout. NULL for money out, and for money in before the credit-from day.
  entry_id      INTEGER UNIQUE REFERENCES journal_entry(id),
  imported_by   TEXT,
  imported_at   TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
                CHECK (imported_at IS strftime('%Y-%m-%dT%H:%M:%SZ', imported_at)),
  CHECK (bank_id IS NOT NULL OR computed_id IS NOT NULL),
  UNIQUE (source, bank_id),
  UNIQUE (source, computed_id)
);

-- Every transaction so far came from a journal, so its id was a computed one.
INSERT INTO bank_transaction_new
  (id, source, computed_id, booked_on, value_date, amount_cents, kind, counterparty,
   description, reference, message, category_id, entry_id, imported_by, imported_at)
SELECT t.id, t.source, t.source_id, t.booked_on, t.value_date, t.amount_cents, t.kind, t.counterparty,
       t.description, t.reference, t.message, t.category_id,
       (SELECT e.id FROM journal_entry e WHERE e.source = t.source AND e.source_id = t.source_id),
       t.imported_by, t.imported_at
FROM bank_transaction t;

DROP TABLE bank_transaction;
ALTER TABLE bank_transaction_new RENAME TO bank_transaction;
CREATE INDEX bank_transaction_booked ON bank_transaction (booked_on, amount_cents);

-- The IBAN of the lab's account, pinned by the first statement that names
-- one, as the Business ID is.
ALTER TABLE bank_setting ADD COLUMN iban TEXT;

-- +goose Down
-- A lab's database is never migrated down; restore from a backup instead.
SELECT 1;
