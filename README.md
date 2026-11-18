# Kilta

A membership register for hacklabs: members, recurring and one-off charges, a ledger of
charges and payments, and door access. Built for Hacklab Jyväskylä, and made
so that other hacklabs can run on the same installation.

## How it is put together

- **Go**, one static binary.
- **[Huma](https://huma.rocks)** for the JSON API. The OpenAPI description is
  generated from the Go types and served at `/api/openapi.json`, with docs at
  `/api/docs`.
- **[sqlc](https://sqlc.dev)** for the database: queries are plain SQL in
  `internal/db/*/queries`, and sqlc generates typed Go for them. No ORM.
- **[goose](https://github.com/pressly/goose)** migrations, embedded in the
  binary and applied at startup.
- **SQLite** through `modernc.org/sqlite` (pure Go, no cgo).
- **[templ](https://templ.guide)** for HTML. Component styles sit next to
  their markup in `@scope` blocks; shared tokens are in
  `internal/web/static/app.css`.
- **Finnish and English**, as typed Go values in `internal/i18n`. A test fails
  if a language is missing a message.

### One database per lab

```
data/
  kilta.db           which labs exist, their hostnames and sign-in settings
  lab-jyvaskyla.db   one file per lab, same schema
  lab-demo.db
```

The `Host` header picks the lab, and handlers get it from the request context.
No query takes a lab id, so no query can reach another lab's members.

### Books

Money is kept as double-entry bookkeeping (`internal/ledger`, and the
`account`, `journal_entry` and `journal_line` tables). Every entry's debits
equal its credits, entries are never edited (a mistake gets a reversing
entry), and each lab has its own chart of accounts. A member's balance is
their lines on the member receivables account.

- **Recurring charges** (`recurring_charge`) post on their own schedule:
  monthly, yearly, on the 1st or on the join anniversary.
- **One member reference** for everything, Hacklab Jyväskylä's way: a payment
  with it credits the member's account.
- **Invoices with their own reference**, for labs that work that way or for
  one-off items: a payment with it settles that invoice, and the payment's
  journal entry is its receipt. A recurring charge can send every period on
  its own invoice.
- **Payments nobody can match** go to a suspense account until someone does.
- **Which payment settled which debt** is worked out when it is read, never
  stored (`ledger.Allocate`): a payment on an invoice goes to that invoice;
  everything else pays the oldest open debts first, invoiced or not, and what
  is left is credit for later. Paying an invoice that credit had already
  covered just moves that credit on, so nothing is lost or counted twice.

Kilta keeps the member-related books, not a lab's whole accounting: no VAT,
no closing of financial years. The journal is meant to be exported to the
lab's own bookkeeping.

### Signing in

Each lab signs its people in with its own OIDC provider: for Hacklab
Finland's labs, the lab's realm in its Keycloak. Kilta keeps no passwords.

- **Board access comes from the provider**: anyone with one of the lab's
  board roles (`board` by default) sees every member and may change things.
  Being on the board matters to a lab's other services too, so it is decided
  there. `kilta grant` gives a role here instead, as a local override and to
  make the first board member.
- **A sign-in is never matched to a member automatically**, not by email and
  not by name: a wrong match shows someone another person's finances. On a
  first sign-in, a person sees an ID to give the board, who link it.
- **Scripts** send an access token from the provider as
  `Authorization: Bearer`, on `/api/` only, and only from the OAuth clients
  the lab lists.
- Sessions are signed cookies that last 12 hours. Signing out also ends the
  provider's session.

Setting up a lab's sign-in:

```sh
# At the provider: a confidential client with the standard flow and PKCE
# (S256). The command prints the redirect URIs to register for it.
kilta lab signin -api-clients kilta-cli jyvaskyla https://sso.hacklab.fi/realms/jyvaskyla kilta
# The first board member, until the provider gives them the board role:
kilta grant jyvaskyla 7 board
# Link someone's sign-in to their membership, with the ID they were shown:
kilta link jyvaskyla 7 f81d4fae-7dec-11d0-a765-00a0c91e6bf6
```

The client secret is read from `KILTA_OIDC_CLIENT_SECRET` or asked for, so it
does not end up in the shell's history.

| | sees |
|---|---|
| not signed in | nothing; pages lead to sign-in |
| signed in, not linked | a page with the ID to give the board |
| a linked member | their own page |
| a board role, or `kilta grant … board` | every member, and the API |

### Door access

Members open the door with **credentials** (an SSH key, an NFC tag, a phone
number, a Matrix ID), and the door asks whether one may use a **capability**,
`door.unlock`, today. It may when the credential is active, its holder is a
member today, and the capability is in force today; balance does not matter.
A credential grants nothing by itself: `door.unlock` is a privilege the board
grants to particular members, separately from any fee. The board manages both
on a member's page or through the API; a member sees their own. A door controller calls `POST /api/access/check` with a token
carrying one of the lab's door roles (`door` by default), which reaches that
endpoint and nothing else:

```sh
kilta lab door-roles jyvaskyla "door"   # KILTA_DOOR_ROLES on Dina
```

[docs/door-access.md](docs/door-access.md) has the rules, the API and a
sketch of an SSH door.

### Dates, timestamps and money

Three column types say what a value is. Declare a column with one, add its
check, and sqlc gives it the right Go type:

| Column type | Stored as | Check | Go | Name ends in |
|---|---|---|---|---|
| `DATE_TEXT` | `2026-01-15` | `CHECK (x IS date(x))` | `date.Date` | `_on`, `_date` |
| `TIMESTAMP_TEXT` | `2026-11-17T13:02:45Z`, always UTC | `CHECK (x IS strftime('%Y-%m-%dT%H:%M:%SZ', x))` | `timestamp.Time` | `_at` |
| `CENTS_INTEGER` | whole cents | `CHECK (typeof(x) = 'integer')` | `money.Cents` | `_cents` |

Nullable columns become pointers. Everything stays readable in `sqlite3`.
Plain `DATE` or `TIMESTAMP` would not do: SQLite stores them as numbers when
it can, and the Go driver turns them into `time.Time`. A computed column gets
its type from a cast, such as `CAST(MAX(period) AS DATE_TEXT)`.

`internal/db/schema_test.go` fails if a column is missing its check or its
name and type disagree, so neither can be forgotten.

"Today" is always the lab's own day (`lab.Today()`, from the lab's time
zone), never the server's.

### Layout

| Path | What |
|---|---|
| `cmd/kilta` | The command: `serve`, `lab add`, `lab door-roles`, `lab list`, `seed`, `import` |
| `internal/money`, `date`, `timestamp`, `reference`, `membership`, `sshkey`, `access` | Domain rules and value types, no I/O |
| `internal/db` | Opening and migrating databases; `controldb` and `labdb` hold the SQL and sqlc output |
| `internal/lab` | Finding the lab for a request |
| `internal/auth` | Who is signed in (sign-in itself is not built yet) |
| `internal/i18n` | Translations and number and date formats |
| `internal/api` | Huma operations |
| `internal/importer` | The Import page's kinds of file, detected from content; `registry` reads the old member files, `holvi` and `epassi` the payment exports |
| `internal/finance` | Bank transactions, crediting members from bank and Epassi data, balances and reports |
| `internal/web` | Page handlers, templ views and static files |
| `internal/server` | Puts it all together |

### Importing members from the old registry

The board imports on one page, **Import** (`/import`). Files are dropped
together, as many as there are; each file's kind is worked out from its
content, never its name, and anything else is listed as not recognised. Kinds
live in `internal/importer`, so a later kind (Holvi's journal, Epassi's
export) is one more entry there and a section of its own on the page.

Member files from `hacklab-jasenrekisteri` go through three steps: choose
the status (the files do not record it) and drop them; review, where what
cannot be imported or needs a look is listed first and open, and names,
status and the month membership ended can be corrected; import the ticked
ones. Each member is written in its own transaction and checked against its
file (same number of entries, same balance to the cent), or rolled back.

- **The member's id, and so their reference**, is kept. A date-based
  reference from before the derived scheme becomes a payment alias.
- **The ledger as the file has it**: a negative line on the 1st is a charge,
  any other negative line an adjustment, a positive line a payment, each
  marked `source = 'registry'` with an id naming the line, so nothing is
  posted twice. Two charges in one month are refused.
- **The fee from the first month the file has not charged.** Past months keep
  the file's amounts; months it skipped are reported and never charged.
- **What the fee pays for.** 5 and 10 € are the basic membership (discounted
  and regular); 15 and 20 € are that plus 10 € for door access, and become
  two recurring charges, the membership and the door, so the door can be
  ended on its own. Any other fee, or one the file says will change, is
  left to the board, with a warning.
- **Door access comes with the fee, never with a key.** A 15 or 20 € fee
  grants `door.unlock` from the first month the file shows it being paid; a
  membership that has ended revokes it the day after, so coming back does
  not bring it back. SSH keys become `ssh` access tokens for everyone; with
  no door fee they open nothing until the board grants access by hand. A key
  someone else holds is refused.
- **Dropping a file again is safe**: an imported file shows as already
  imported, and a changed version is refused. Import only creates.

Registry payments carry no bank identifier, so bank data credits members
only from a day after the registry's last payment (see below), and once that
day is set the registry import refuses a file with payments on or after it.

`kilta import [-dry] [-status active] SLUG FILE|DIR...` prints the same
review and imports what can be, for big batches from a shell.

### Bank data and finance

The same page takes **Holvi's accounting journal** (Reports → Accounting
journal, .xlsx) and **Epassi's export** for service providers (.xlsx, from
the Finnish or the Swedish portal). `internal/importer/xlsx` reads both
ways of storing text (Holvi inlines every string and has no shared strings
table; Epassi writes plain `str` cells) and tells float noise
(`-601.9299999999999`) from real fractions of a cent (Epassi's commission).

- **Every bank transaction is stored** (`bank_transaction`), money in and
  out, with Holvi's category as the journal has it. The journal has no
  transaction id, so a row is recognised by its content and its place among
  identical rows that day; importing an overlapping period adds nothing
  twice, and rows stored for the period but missing from the file are
  listed. Every re-import takes Holvi's current categories.
- **The first journal pins the lab's Business ID**; a journal for another is
  refused.
- **Money in credits members** through `labdb.RecordPayment`, as
  `source = 'holvi'` with the row's id: a member's reference (or an old one)
  credits the member, an invoice's settles it, anything else goes to
  suspense. A payout from Epassi settles what Epassi owed instead.
- **Epassi credits the member the gross.** The commission is the lab's cost
  (an account with the role `provider_fees`), and what Epassi pays out waits
  on `provider_receivable` until the journal shows the payout.
- **A day from which bank data credits members** is chosen on the first
  import, after the last payment the registry import wrote, and never moved.
  Earlier rows are stored for the finance view only. With the registry
  import refusing payments from that day on, no payment is credited twice,
  whichever order files arrive in.

**Finance** (`/finance`, board only) shows income and spending by Holvi's
categories per calendar year, the account's balance, and the transactions,
linked to the member each one credited. Balances are never summed from zero:
record a known balance from the bank and every other is derived from it; a
second recorded balance is checked against the first. **Unmatched payments**
(`/finance/suspense`) lists what is in suspense, suggests a member when the
payer's name matches exactly one, and lets the board match a payment to a
member or an invoice (logged in `member_change`) or mark it as not a
member's payment.

## Development

You need Go 1.26 and, if you change SQL, [sqlc](https://docs.sqlc.dev/en/latest/overview/install.html).
templ is a Go tool dependency, so `go tool templ` needs no install.

```sh
go run ./cmd/kilta lab add jyvaskyla "Hacklab Jyväskylä" jyvaskyla.localhost
go run ./cmd/kilta seed jyvaskyla
go run ./cmd/kilta serve -dev-open
```

Then open <http://jyvaskyla.localhost:8080>. Browsers send any `*.localhost`
name to your own machine, so each lab can have its own local address.

`-dev-open` treats everyone as the board, so the pages work without a sign-in
provider. Never use it on a public address. Without it, the server needs
`KILTA_SESSION_SECRET` (at least 32 random characters).

### Signing in locally

`dev/` has a local Keycloak that plays the part of `sso.hacklab.fi`: a realm
with the clients a lab asks for, a `board` role given through a `board` group,
and three test users. It needs Docker.

```sh
docker compose -f dev/compose.yaml up -d
dev/setup.sh            # --reset to delete existing local data first
dev/serve.sh
```

Then open <http://jyvaskyla.localhost:8080> and sign in as:

| user / password | is | sees |
|---|---|---|
| `hallitus` / `hallitus` | in the `board` group | every member |
| `testi` / `testi` | linked to member 1 | their own page |
| `uusi` / `uusi` | not linked | the page with their ID to give the board |

A script can get an access token from the `kilta-cli` client and call the API:

```sh
token=$(curl -s http://localhost:8180/realms/jyvaskyla/protocol/openid-connect/token \
  -d grant_type=password -d client_id=kilta-cli -d username=hallitus -d password=hallitus \
  | python3 -c 'import sys, json; print(json.load(sys.stdin)["access_token"])')
curl -H "Authorization: Bearer $token" http://jyvaskyla.localhost:8080/api/members
```

The password grant is switched on for `kilta-cli` only here, so `curl` can get
a token; a real lab's script client uses the device grant. Keycloak's admin
console is at <http://localhost:8180/admin> (`admin` / `admin`). The realm is
imported from `dev/keycloak/jyvaskyla-realm.json` when the container is
created; to start it fresh, `docker compose -f dev/compose.yaml down` and up
again.

After editing `.templ` or `.sql` files:

```sh
go generate ./...
```

Generated code is committed, so `go build` works without sqlc or templ. CI
regenerates it and fails if anything changed.

```sh
go test ./...
```

### Changing the schema

Migrations live in `internal/db/labdb/migrations` (each lab's database) and
`internal/db/controldb/migrations` (the control database). They run on
startup, for every lab.

Until the first production deploy, `00001_init.sql` is edited in place and
local databases are simply deleted. From the first deploy on, a migration
that has run anywhere is never edited again: every change is a new numbered
file. `internal/db/schema_test.go` checks that every column follows the
conventions above.

## Licence

Kilta is free software under the [GNU Affero General Public License v3.0](LICENSE).
If you run a modified Kilta for others, for example hosting it for several
labs, you must offer them its source.
