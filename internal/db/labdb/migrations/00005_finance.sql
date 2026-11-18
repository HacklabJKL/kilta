-- The lab's bank account as a whole, from Holvi's accounting journal, and
-- the settings that keep bank data and the old registry from crediting a
-- member twice.

-- +goose Up

-- One row: how this lab's bank data is imported.
CREATE TABLE bank_setting (
  id                  INTEGER PRIMARY KEY CHECK (id = 1),
  -- The Business ID whose Holvi journals these are, pinned by the first
  -- journal imported. A journal for another is refused.
  holvi_business_id   TEXT,
  -- Payments in bank and Epassi data dated on or after this day are posted
  -- as member payments; earlier rows are only stored for the finance view.
  -- The registry import wrote members' payments up to the day its files were
  -- last updated, so the two never overlap: this day must come after every
  -- registry payment, and no registry payment may come on or after it. Set
  -- once, on the Import page; never moved.
  credit_from_date    DATE_TEXT CHECK (credit_from_date IS date(credit_from_date)),
  credit_from_set_by  TEXT,
  credit_from_set_at  TIMESTAMP_TEXT CHECK (credit_from_set_at IS strftime('%Y-%m-%dT%H:%M:%SZ', credit_from_set_at))
);

-- Holvi's categories, by the name Holvi gives them. Nothing is categorised
-- here: categorise in Holvi and import the journal again.
CREATE TABLE finance_category (
  id   INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE
);

-- Every transaction on the bank account, money in and out, as the journal
-- has it. Rows on or after bank_setting.credit_from_date that brought money
-- in are also posted to the books as payments, with the same source and
-- source id; which member they credited is on that entry, not here.
CREATE TABLE bank_transaction (
  id            INTEGER PRIMARY KEY,
  source        TEXT NOT NULL,
  -- The journal has no transaction id: a hash of the row's content, and its
  -- place among identical rows that day (internal/importer/holvi).
  source_id     TEXT NOT NULL,
  booked_on     DATE_TEXT NOT NULL CHECK (booked_on IS date(booked_on)),
  value_date    DATE_TEXT CHECK (value_date IS date(value_date)),
  -- Holvi's type ('income', 'expense') and subtype, as given.
  type          TEXT NOT NULL,
  subtype       TEXT,
  amount_cents  CENTS_INTEGER NOT NULL CHECK (typeof(amount_cents) = 'integer') CHECK (amount_cents <> 0),
  counterparty  TEXT,
  description   TEXT,
  -- The description normalised, when it is a payment reference.
  reference     TEXT,
  message       TEXT,
  -- Holvi's category as of the latest import; NULL when Holvi has none.
  category_id   INTEGER REFERENCES finance_category(id) ON DELETE SET NULL,
  imported_by   TEXT,
  imported_at   TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
                CHECK (imported_at IS strftime('%Y-%m-%dT%H:%M:%SZ', imported_at)),
  UNIQUE (source, source_id)
);
CREATE INDEX bank_transaction_booked ON bank_transaction (booked_on);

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
