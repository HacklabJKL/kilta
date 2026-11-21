-- The lab's bank account as a whole, from the bank's own files (see
-- internal/bank and internal/importer), and the day from which those files
-- credit members.

-- +goose Up

-- One row: how this lab's bank data is imported.
CREATE TABLE bank_setting (
  id                  INTEGER PRIMARY KEY CHECK (id = 1),
  -- The Business ID whose account this is, pinned by the first statement
  -- that names one. A statement for another is refused.
  business_id         TEXT,
  -- Money in on or after this day is posted as payments; earlier rows are
  -- only stored for the finance view. The register Kilta replaced brought its
  -- members' balances over as opening entries (source 'registry'), which
  -- already count every payment up to then, so this day must come after all
  -- of them. Set once, with the first statement imported; never moved.
  credit_from_date    DATE_TEXT CHECK (credit_from_date IS date(credit_from_date)),
  credit_from_set_by  TEXT,
  credit_from_set_at  TIMESTAMP_TEXT CHECK (credit_from_set_at IS strftime('%Y-%m-%dT%H:%M:%SZ', credit_from_set_at))
);

-- The bank's bookkeeping categories, by the name the bank gives them.
-- Nothing is categorised here: categorise at the bank and import again.
CREATE TABLE bank_category (
  id   INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE
);

-- Every transaction on the account, money in and out, as the bank's file has
-- it. Money in on or after bank_setting.credit_from_date is also posted to
-- the books as a payment with the same source and source id; which member it
-- credited is on that entry, not here.
CREATE TABLE bank_transaction (
  id            INTEGER PRIMARY KEY,
  -- Where it came from ('holvi') and the format's id for it (bank.Transaction).
  source        TEXT NOT NULL,
  source_id     TEXT NOT NULL,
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
  -- The bank's category as of the latest import; NULL when it has none.
  category_id   INTEGER REFERENCES bank_category(id) ON DELETE SET NULL,
  imported_by   TEXT,
  imported_at   TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
                CHECK (imported_at IS strftime('%Y-%m-%dT%H:%M:%SZ', imported_at)),
  UNIQUE (source, source_id)
);
CREATE INDEX bank_transaction_booked ON bank_transaction (booked_on);

-- +goose Down
-- A lab's database is never migrated down; restore from a backup instead.
SELECT 1;
