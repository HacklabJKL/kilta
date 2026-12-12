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
-- 2024" exactly. Subscriptions are only charged on days inside one.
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

-- ===================================================================== plans
--
-- What a lab charges for again and again is defined once, as a plan: the
-- membership, a supporter membership, a yearly association fee, a locker. A
-- plan has a price and the capabilities that go with it, so a member's door
-- access cannot drift from what they pay for, and a price rise is one edit.
-- A member's subscription to a plan says only who, from when and until when.

CREATE TABLE plan (
  id                INTEGER PRIMARY KEY,
  -- In the lab's own words, as members see it on their statement:
  -- 'Jäsenmaksu', 'Kannatusjäsenyys', 'Kaappi'.
  name              TEXT NOT NULL UNIQUE,
  -- Charged every this many months, on each subscription's own day. Fixed
  -- once set: changing it would move days already charged. A plan charged
  -- differently is another plan.
  every_months      INTEGER NOT NULL DEFAULT 1 CHECK (typeof(every_months) = 'integer' AND every_months > 0),
  -- The income account each charge is credited to.
  income_account_id INTEGER NOT NULL REFERENCES account(id),
  -- 1 to send each period on an invoice of its own, with its own reference;
  -- 0 when members pay everything with their own reference.
  invoiced          INTEGER NOT NULL DEFAULT 0 CHECK (invoiced IN (0, 1)),
  -- Plans in the same group replace each other: a member holds at most one
  -- of them at a time, so nobody pays for both the membership and the
  -- supporter membership. NULL for a plan a member can hold alongside
  -- anything, and more than once: two lockers are two subscriptions.
  exclusive_group   TEXT,
  -- An archived plan takes no new subscribers; those it has carry on.
  archived          INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1))
);

-- +goose StatementBegin
CREATE TRIGGER plan_every_months_is_fixed
BEFORE UPDATE OF every_months ON plan
FOR EACH ROW WHEN NEW.every_months IS NOT OLD.every_months
BEGIN
  SELECT RAISE(ABORT, 'plan.every_months is fixed; make another plan');
END;
-- +goose StatementEnd

-- A plan's price from a day on. A period costs the price in force on the day
-- it falls on, or the plan's first price if it falls before any. A rise from
-- 1 January is a row dated 1 January, and every subscriber pays it from
-- then. Charges already posted never change.
--
-- The reduced price is what members on a reduced rate (reduced_rate) pay for
-- the same plan: same capabilities, so the two cannot drift apart, and both
-- prices on one row, so a rise changes both or visibly not. NULL when the
-- plan has none, and those members pay the full price.
CREATE TABLE plan_price (
  id                   INTEGER PRIMARY KEY,
  plan_id              INTEGER NOT NULL REFERENCES plan(id) ON DELETE CASCADE,
  effective_from       DATE_TEXT NOT NULL CHECK (effective_from IS date(effective_from)),
  amount_cents         CENTS_INTEGER NOT NULL CHECK (typeof(amount_cents) = 'integer') CHECK (amount_cents >= 0),
  reduced_amount_cents CENTS_INTEGER CHECK (typeof(reduced_amount_cents) IN ('integer', 'null'))
                       CHECK (reduced_amount_cents BETWEEN 0 AND amount_cents),
  UNIQUE (plan_id, effective_from)
);

-- A price is never edited: a later one replaces it from its day.
-- +goose StatementBegin
CREATE TRIGGER plan_price_is_permanent BEFORE UPDATE ON plan_price
BEGIN SELECT RAISE(ABORT, 'plan prices are never changed; add one from a later day'); END;
-- +goose StatementEnd

-- What a plan lets its subscribers do while the subscription runs:
-- 'door.unlock', 'workshop.laser'. Names are checked in Go, as for
-- member_capability.
CREATE TABLE plan_capability (
  plan_id    INTEGER NOT NULL REFERENCES plan(id) ON DELETE CASCADE,
  capability TEXT NOT NULL,
  PRIMARY KEY (plan_id, capability)
);

-- A member's subscription to a plan. Its charges fall on starts_on and then
-- every every_months months after it, on the same day of the month (at most
-- the 28th, checked in Go, so every month has it). A lab that charges on the
-- 1st starts subscriptions on a 1st; one that charges on the anniversary of
-- joining starts them on the join date. A charge is posted only if the
-- member is a member on that day, and none after ends_on. From starts_on to
-- ends_on the member also holds the plan's capabilities.
--
-- A subscription stays one to the plan it was made for: moving a member to
-- another plan ends this one and starts another, so what was charged and
-- why stays readable.
CREATE TABLE subscription (
  id         INTEGER PRIMARY KEY,
  member_id  INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  plan_id    INTEGER NOT NULL REFERENCES plan(id) ON DELETE RESTRICT,
  starts_on  DATE_TEXT NOT NULL CHECK (starts_on IS date(starts_on)),
  ends_on    DATE_TEXT CHECK (ends_on IS date(ends_on)),
  -- Which locker, or anything else the board wants to remember.
  note       TEXT,
  CHECK (ends_on IS NULL OR ends_on >= starts_on)
);
CREATE INDEX subscription_member ON subscription (member_id);
CREATE INDEX subscription_plan ON subscription (plan_id);

-- A subscription with what its plan says about charging it, which is
-- nearly always wanted together.
CREATE VIEW subscription_detail AS
SELECT s.id, s.member_id, s.plan_id, s.starts_on, s.ends_on, s.note,
       p.name, p.every_months, p.income_account_id, p.invoiced, p.exclusive_group
FROM subscription s JOIN plan p ON p.id = s.plan_id;

-- +goose StatementBegin
CREATE TRIGGER subscription_plan_is_fixed
BEFORE UPDATE OF plan_id ON subscription
FOR EACH ROW WHEN NEW.plan_id IS NOT OLD.plan_id
BEGIN
  SELECT RAISE(ABORT, 'end the subscription and start one to the other plan');
END;
-- +goose StatementEnd

-- At most one plan of an exclusive group at a time. Two spans overlap when
-- each starts before the other ends; an open end is the far future.
-- +goose StatementBegin
CREATE TRIGGER subscription_exclusive_i
BEFORE INSERT ON subscription
FOR EACH ROW WHEN EXISTS (
  SELECT 1 FROM subscription other
  JOIN plan theirs ON theirs.id = other.plan_id
  JOIN plan mine ON mine.id = NEW.plan_id
  WHERE other.member_id = NEW.member_id
    AND theirs.exclusive_group = mine.exclusive_group
    AND other.starts_on <= COALESCE(NEW.ends_on, '9999-12-31')
    AND NEW.starts_on <= COALESCE(other.ends_on, '9999-12-31'))
BEGIN
  SELECT RAISE(ABORT, 'the member already has a plan from that group then; end it first');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER subscription_exclusive_u
BEFORE UPDATE OF starts_on, ends_on ON subscription
FOR EACH ROW WHEN EXISTS (
  SELECT 1 FROM subscription other
  JOIN plan theirs ON theirs.id = other.plan_id
  JOIN plan mine ON mine.id = NEW.plan_id
  WHERE other.member_id = NEW.member_id AND other.id <> NEW.id
    AND theirs.exclusive_group = mine.exclusive_group
    AND other.starts_on <= COALESCE(NEW.ends_on, '9999-12-31')
    AND NEW.starts_on <= COALESCE(other.ends_on, '9999-12-31'))
BEGIN
  SELECT RAISE(ABORT, 'the member already has a plan from that group then; end it first');
END;
-- +goose StatementEnd

-- Putting a plan into a group must not leave anyone holding two of it.
-- +goose StatementBegin
CREATE TRIGGER plan_exclusive_group_u
BEFORE UPDATE OF exclusive_group ON plan
FOR EACH ROW WHEN NEW.exclusive_group IS NOT NULL AND EXISTS (
  SELECT 1 FROM subscription a
  JOIN subscription b ON b.member_id = a.member_id AND b.id <> a.id
  JOIN plan theirs ON theirs.id = b.plan_id
  WHERE a.plan_id = NEW.id
    AND (theirs.id = NEW.id OR theirs.exclusive_group = NEW.exclusive_group)
    AND a.starts_on <= COALESCE(b.ends_on, '9999-12-31')
    AND b.starts_on <= COALESCE(a.ends_on, '9999-12-31'))
BEGIN
  SELECT RAISE(ABORT, 'some member holds overlapping plans of that group');
END;
-- +goose StatementEnd

-- Spans during which a member pays plans' reduced prices: a student until
-- they graduate, someone between jobs. Dated, so the full price comes back
-- on its own, and so it is clear which price applied to any past period.
CREATE TABLE reduced_rate (
  id         INTEGER PRIMARY KEY,
  member_id  INTEGER NOT NULL REFERENCES member(id) ON DELETE CASCADE,
  started_on DATE_TEXT NOT NULL CHECK (started_on IS date(started_on)),
  ended_on   DATE_TEXT CHECK (ended_on IS date(ended_on)),
  -- Why: 'student', 'unemployed'. For the board; the rules do not read it.
  reason     TEXT,
  CHECK (ended_on IS NULL OR ended_on >= started_on)
);
CREATE INDEX reduced_rate_member ON reduced_rate (member_id);

-- Every change made to the lab's plans, with who made it. A price change
-- reaches every subscriber.
CREATE TABLE plan_change (
  id         INTEGER PRIMARY KEY,
  changed_at TIMESTAMP_TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
             CHECK (changed_at IS strftime('%Y-%m-%dT%H:%M:%SZ', changed_at)),
  actor      TEXT NOT NULL,
  plan_id    INTEGER NOT NULL REFERENCES plan(id) ON DELETE CASCADE,
  action     TEXT NOT NULL,
  -- JSON: what was asked for, in the request's own terms.
  detail     TEXT
);
CREATE INDEX plan_change_plan ON plan_change (plan_id);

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
  -- For one period of a subscription, which one. Each is posted once.
  subscription_id     INTEGER REFERENCES subscription(id) ON DELETE RESTRICT,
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
  CHECK ((subscription_id IS NULL) = (period IS NULL)),
  CHECK (source_id IS NULL OR source IS NOT NULL)
);

-- Accrual can run twice, at the same time, or after a six month gap without
-- charging a period twice.
CREATE UNIQUE INDEX journal_one_charge_per_period
  ON journal_entry (subscription_id, period) WHERE subscription_id IS NOT NULL;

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

-- A plan price can be taken back only while nothing has been charged at it:
-- conservatively, no charge of the plan on or after its day. A plan keeps at
-- least one price.
-- +goose StatementBegin
CREATE TRIGGER plan_price_in_use BEFORE DELETE ON plan_price
FOR EACH ROW WHEN EXISTS (
  SELECT 1 FROM journal_entry e JOIN subscription s ON s.id = e.subscription_id
  WHERE s.plan_id = OLD.plan_id AND e.period >= OLD.effective_from)
BEGIN
  SELECT RAISE(ABORT, 'charges have been posted at this price; add a new one instead');
END;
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
