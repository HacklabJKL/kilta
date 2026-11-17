-- The schema of one lab's database. Every lab has its own file, so nothing
-- here carries a lab id and no query can reach another lab's members.
--
-- Three rules, all lessons from the registry this replaces:
--
--   1. Money is integer cents. There is no float column anywhere.
--   2. The ledger is append-only. A balance is SUM(amount_cents) and never
--      stored, so a correction posted today fixes every report on last March.
--   3. Constraints enforce the rules that used to live in scripts people had
--      to remember to run.
--
-- But only rules that hold for every lab. Kilta is meant to serve hacklabs
-- that run their memberships differently, so the schema does not decide how
-- often a lab charges, which credentials its door takes or which personal
-- details it requires. Lists that grow (credential kinds, roles, languages)
-- are checked in Go, not with CHECK: changing a CHECK in SQLite means
-- rebuilding the table. Personal details are optional here; which ones a lab
-- requires, and when, is that lab's setting. They must be clearable anyway,
-- because a former member's ledger outlives their personal data.
--
-- Three column types say what a value is, and sqlc maps each to a Go type.
-- The names contain TEXT or INTEGER so SQLite stores them as text and
-- integers; plain DATE or TIMESTAMP would get numeric storage, and the Go
-- driver would turn them into time.Time. SQLite cannot attach a check to a
-- type, so every such column carries its own; internal/db's schema test fails
-- if one is missing.
--
--   DATE_TEXT       A calendar day, "2026-01-15", with no time zone: when
--                   someone joined, the month a fee is for. Checked with
--                   `x IS date(x)`, which rejects malformed and impossible
--                   dates (SQLite would otherwise turn 2026-02-30 into
--                   2026-03-02). Go: date.Date. Names end in _on, or say it.
--   TIMESTAMP_TEXT  An instant, always UTC, "2026-11-17T13:02:45Z", readable
--                   as it is. Go: timestamp.Time. Names end in _at.
--   CENTS_INTEGER   Money in whole cents. Go: money.Cents. Names end in _cents.

-- +goose Up
CREATE TABLE member (
  id            INTEGER PRIMARY KEY,
  -- One reference per member, for life, derived from the id and set once.
  -- Members put it in a standing order at their bank; the trigger below
  -- stops it changing.
  reference     TEXT UNIQUE,
  -- Not everyone has both. One of them is enough.
  first_names   TEXT,
  last_name     TEXT,
  nick          TEXT,
  email         TEXT,
  phone         TEXT,
  -- NULL means the lab's default language.
  language      TEXT,
  municipality  TEXT,
  birth_year    INTEGER,
  -- NULL for an applicant, who has not joined yet.
  joined_on     DATE_TEXT CHECK (joined_on IS date(joined_on)),
  notes         TEXT,
  created_at    TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
                CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%SZ', created_at)),
  -- Raised by every change to the member's details, status, fees or
  -- credentials, so API clients can refuse to overwrite a change they have
  -- not seen. Ledger entries only append, so they never raise it.
  version       INTEGER NOT NULL DEFAULT 1,
  CHECK (first_names IS NOT NULL OR last_name IS NOT NULL)
);

-- +goose StatementBegin
CREATE TRIGGER member_reference_is_immutable
BEFORE UPDATE OF reference ON member
FOR EACH ROW WHEN OLD.reference IS NOT NULL AND NEW.reference IS NOT OLD.reference
BEGIN
  SELECT RAISE(ABORT, 'member.reference is immutable once assigned');
END;
-- +goose StatementEnd

-- Spans during which someone is a member. A pause ends one interval and a
-- return opens the next, so accrual can answer "were they a member on 1 March
-- 2024" exactly. Recurring charges are only posted on days inside one.
CREATE TABLE membership_interval (
  id         INTEGER PRIMARY KEY,
  member_id  INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  started_on DATE_TEXT NOT NULL CHECK (started_on IS date(started_on)),
  ended_on   DATE_TEXT CHECK (ended_on IS date(ended_on)),
  reason     TEXT,
  CHECK (ended_on IS NULL OR ended_on >= started_on)
);
CREATE INDEX membership_interval_member ON membership_interval (member_id);

-- ===================================================================== books
--
-- Money is kept as double-entry bookkeeping. Every journal entry has lines
-- that each debit or credit one account, and an entry's debits always equal
-- its credits. A member's balance is the balance of their lines on the member
-- receivables account; where the money came from or went to is on the other
-- lines: the bank, membership fee income, the suspense account for payments
-- nobody has matched yet, credit losses.
--
-- Kilta keeps the member-related books, not the lab's whole accounting: it
-- has no VAT and does not close financial years. The journal is exported to
-- whatever the lab's bookkeeping uses.
--
-- SQLite cannot check that an entry balances when its transaction commits,
-- so entries are only written through ledger.Entry, which refuses one that
-- does not, and a test checks every entry the code writes.

-- The lab's chart of accounts. Codes and names are the lab's own; `role`
-- marks the few accounts Kilta itself posts to ('receivables', 'bank',
-- 'suspense', 'membership_income', 'credit_losses'), checked in Go.
CREATE TABLE account (
  id       INTEGER PRIMARY KEY,
  code     TEXT NOT NULL UNIQUE,
  name     TEXT NOT NULL,
  -- The five kinds of account there are. Not a lab's vocabulary, so checked here.
  type     TEXT NOT NULL CHECK (type IN ('asset', 'liability', 'equity', 'income', 'expense')),
  role     TEXT UNIQUE,
  archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1))
);

-- Something a member is charged for again and again: their membership, access
-- to the space, a locker. A member can have any number at once, each on its
-- own schedule: monthly, yearly, every three months.
--
-- Charges fall on starts_on and then every every_months months after it, on
-- the same day of the month (or the month's last day, when it is shorter).
-- A lab that charges on the 1st sets starts_on to a 1st; one that charges on
-- the anniversary of joining sets it to the join date. A charge is posted only
-- if the member is a member on that day, and none after ends_on.
--
-- Posted charges never change. To change a price, end the row and start a new
-- one, so the history of what was charged and why stays readable.
CREATE TABLE recurring_charge (
  id           INTEGER PRIMARY KEY,
  member_id    INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  -- In the lab's own words: 'Jäsenmaksu', 'Membership', 'Locker 12'.
  name         TEXT NOT NULL,
  amount_cents CENTS_INTEGER NOT NULL CHECK (typeof(amount_cents) = 'integer') CHECK (amount_cents >= 0),
  every_months INTEGER NOT NULL DEFAULT 1 CHECK (typeof(every_months) = 'integer' AND every_months > 0),
  starts_on    DATE_TEXT NOT NULL CHECK (starts_on IS date(starts_on)),
  ends_on      DATE_TEXT CHECK (ends_on IS date(ends_on)),
  -- The income account each charge is credited to.
  income_account_id INTEGER NOT NULL REFERENCES account(id),
  -- 1 to send each period on an invoice of its own, with its own reference;
  -- 0 when members pay everything with their own reference.
  invoiced     INTEGER NOT NULL DEFAULT 0 CHECK (invoiced IN (0, 1)),
  note         TEXT,
  CHECK (ends_on IS NULL OR ends_on >= starts_on)
);
CREATE INDEX recurring_charge_member ON recurring_charge (member_id);

-- An invoice to a member. What it is for are the receivable lines that carry
-- its id; what is left to pay is their debits minus their credits. A payment
-- made with the invoice's own reference is credited to the invoice, and the
-- payment's journal entry is the receipt.
CREATE TABLE invoice (
  id         INTEGER PRIMARY KEY,
  member_id  INTEGER NOT NULL REFERENCES member(id) ON DELETE RESTRICT,
  issued_on  DATE_TEXT NOT NULL CHECK (issued_on IS date(issued_on)),
  due_on     DATE_TEXT NOT NULL CHECK (due_on IS date(due_on)),
  -- Its own payment reference, or NULL when the lab has members pay every
  -- invoice with their member reference.
  reference  TEXT UNIQUE,
  note       TEXT,
  created_at TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
             CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%SZ', created_at)),
  CHECK (due_on >= issued_on)
);
CREATE INDEX invoice_member ON invoice (member_id);

-- A dated transaction. Its id is the voucher number, which is also the
-- receipt number for a payment. Entries are never edited or deleted: a
-- mistake is undone by a reversing entry.
CREATE TABLE journal_entry (
  id                  INTEGER PRIMARY KEY,
  entry_date          DATE_TEXT NOT NULL CHECK (entry_date IS date(entry_date)),
  description         TEXT NOT NULL,
  -- For one period of a recurring charge, which one. Each is posted once.
  recurring_charge_id INTEGER REFERENCES recurring_charge(id) ON DELETE RESTRICT,
  period              DATE_TEXT CHECK (period IS date(period)),
  -- For an imported transaction, where from ('holvi', 'epassi', 'cash') and
  -- that system's own id for it. Each is imported once.
  source              TEXT,
  source_id           TEXT,
  -- What the bank said about a payment, kept so a person can match it.
  reference           TEXT,
  counterparty        TEXT,
  message             TEXT,
  -- The entry this one undoes.
  reverses_id         INTEGER UNIQUE REFERENCES journal_entry(id),
  created_by          TEXT,
  created_at          TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
                      CHECK (created_at IS strftime('%Y-%m-%dT%H:%M:%SZ', created_at)),
  CHECK ((recurring_charge_id IS NULL) = (period IS NULL)),
  CHECK (source_id IS NULL OR source IS NOT NULL)
);

-- Accrual can run twice, at the same time, or after a six month gap without
-- charging a period twice.
CREATE UNIQUE INDEX journal_one_charge_per_period
  ON journal_entry (recurring_charge_id, period) WHERE recurring_charge_id IS NOT NULL;

-- A transaction is imported once, deduplicated on the source's own id. The
-- old importer compared (date, amount), which dropped a member's second real
-- payment of the same amount on the same day.
CREATE UNIQUE INDEX journal_source ON journal_entry (source, source_id) WHERE source_id IS NOT NULL;

-- One debit or credit to one account. member_id says whose receivable it is;
-- invoice_id which invoice it belongs to.
CREATE TABLE journal_line (
  id           INTEGER PRIMARY KEY,
  entry_id     INTEGER NOT NULL REFERENCES journal_entry(id) ON DELETE RESTRICT,
  account_id   INTEGER NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
  member_id    INTEGER REFERENCES member(id) ON DELETE RESTRICT,
  invoice_id   INTEGER REFERENCES invoice(id) ON DELETE RESTRICT,
  debit_cents  CENTS_INTEGER NOT NULL DEFAULT 0 CHECK (typeof(debit_cents) = 'integer') CHECK (debit_cents >= 0),
  credit_cents CENTS_INTEGER NOT NULL DEFAULT 0 CHECK (typeof(credit_cents) = 'integer') CHECK (credit_cents >= 0),
  description  TEXT,
  -- Exactly one side.
  CHECK ((debit_cents > 0) <> (credit_cents > 0)),
  CHECK (invoice_id IS NULL OR member_id IS NOT NULL)
);
CREATE INDEX journal_line_entry ON journal_line (entry_id);
CREATE INDEX journal_line_member ON journal_line (member_id) WHERE member_id IS NOT NULL;
CREATE INDEX journal_line_invoice ON journal_line (invoice_id) WHERE invoice_id IS NOT NULL;

-- The journal is append-only.
-- +goose StatementBegin
CREATE TRIGGER journal_entry_is_permanent_u BEFORE UPDATE ON journal_entry
BEGIN SELECT RAISE(ABORT, 'journal entries are never changed; post a reversing entry'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER journal_entry_is_permanent_d BEFORE DELETE ON journal_entry
BEGIN SELECT RAISE(ABORT, 'journal entries are never deleted; post a reversing entry'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER journal_line_is_permanent_u BEFORE UPDATE ON journal_line
BEGIN SELECT RAISE(ABORT, 'journal lines are never changed; post a reversing entry'); END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER journal_line_is_permanent_d BEFORE DELETE ON journal_line
BEGIN SELECT RAISE(ABORT, 'journal lines are never deleted; post a reversing entry'); END;
-- +goose StatementEnd

-- Door and other access credentials. The kinds a lab uses ('nfc', 'phone',
-- 'ssh', a PIN, a key number) are checked in Go. An 'ssh' key is stored as
-- "<type> <base64>" without its comment.
CREATE TABLE access_token (
  id        INTEGER PRIMARY KEY,
  member_id INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  kind      TEXT NOT NULL,
  value     TEXT NOT NULL,
  label     TEXT,
  active    INTEGER NOT NULL DEFAULT 1,
  UNIQUE (kind, value)
);

-- Capabilities rather than tiers: the door asks whether a member may
-- 'door.unlock' right now, so a third tier is configuration, not code.
CREATE TABLE member_capability (
  id         INTEGER PRIMARY KEY,
  member_id  INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  capability TEXT NOT NULL,
  granted_on DATE_TEXT NOT NULL CHECK (granted_on IS date(granted_on)),
  revoked_on DATE_TEXT CHECK (revoked_on IS date(revoked_on)),
  CHECK (revoked_on IS NULL OR revoked_on >= granted_on)
);
CREATE INDEX member_capability_member ON member_capability (member_id, capability);

-- Other identities a member's payments can arrive under: references from a previous
-- system still in standing orders, benefit provider account ids (ePassi,
-- Smartum, ...), known name variants.
CREATE TABLE payment_alias (
  id        INTEGER PRIMARY KEY,
  member_id INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  kind      TEXT NOT NULL,
  value     TEXT NOT NULL,
  note      TEXT,
  UNIQUE (kind, value)
);

-- Links a sign-in identity to a member, keyed on the issuer's subject and
-- never on email. The claims are kept only so a person can check the link.
CREATE TABLE member_identity (
  id             INTEGER PRIMARY KEY,
  member_id      INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  issuer         TEXT NOT NULL,
  subject        TEXT NOT NULL,
  claim_name     TEXT,
  claim_email    TEXT,
  claim_username TEXT,
  linked_by      TEXT,
  linked_at      TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
                 CHECK (linked_at IS strftime('%Y-%m-%dT%H:%M:%SZ', linked_at)),
  UNIQUE (issuer, subject)
);
CREATE INDEX member_identity_member ON member_identity (member_id);

-- Authorisation lives here, not at the identity provider. Signing in proves
-- who someone is; it cannot say they are the treasurer. Which roles exist
-- ('board', 'treasurer', 'auditor', ...) is checked in Go.
CREATE TABLE member_role (
  member_id INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  role      TEXT NOT NULL,
  PRIMARY KEY (member_id, role)
);

-- Every change this app makes in the identity provider, with the person
-- behind it. The provider's own log only shows the service account.
CREATE TABLE directory_change (
  id           INTEGER PRIMARY KEY,
  changed_at   TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
               CHECK (changed_at IS strftime('%Y-%m-%dT%H:%M:%SZ', changed_at)),
  actor        TEXT NOT NULL,
  action       TEXT NOT NULL,
  target_user  TEXT,
  target_label TEXT,
  detail       TEXT
);

-- Every change made to a member, with who made it.
CREATE TABLE member_change (
  id         INTEGER PRIMARY KEY,
  changed_at TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
             CHECK (changed_at IS strftime('%Y-%m-%dT%H:%M:%SZ', changed_at)),
  actor      TEXT NOT NULL,
  member_id  INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  action     TEXT NOT NULL,
  -- JSON: what was asked for, in the request's own terms.
  detail     TEXT
);
CREATE INDEX member_change_member ON member_change (member_id);

-- +goose Down
-- A lab's database is never migrated down; restore from a backup instead.
SELECT 1;
