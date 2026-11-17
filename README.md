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
| `cmd/kilta` | The command: `serve`, `lab add`, `lab list`, `seed` |
| `internal/money`, `date`, `timestamp`, `reference`, `membership`, `sshkey` | Domain rules and value types, no I/O |
| `internal/db` | Opening and migrating databases; `controldb` and `labdb` hold the SQL and sqlc output |
| `internal/lab` | Finding the lab for a request |
| `internal/auth` | Who is signed in (sign-in itself is not built yet) |
| `internal/i18n` | Translations and number and date formats |
| `internal/api` | Huma operations |
| `internal/web` | Page handlers, templ views and static files |
| `internal/server` | Puts it all together |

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

`-dev-open` treats everyone as the board. It exists only until sign-in is
built; never use it on a public address.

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
