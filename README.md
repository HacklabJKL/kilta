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

- **Plans** (`plan`) are what a lab charges for again and again, defined
  once on the Plans page: the membership, a supporter membership, a yearly
  association fee, a locker. A plan has a price from a day on (`plan_price`)
  and, optionally, a reduced price for members on a reduced rate
  (`reduced_rate`), so a price rise is one change and a student goes back to
  the full price by themselves when their reduced rate ends. A plan also says
  which capabilities it grants (`plan_capability`), so paying for door access
  and having it are the same thing. Plans in an exclusive group replace each
  other: nobody holds the membership and the supporter membership at once.
- **Subscriptions** (`subscription`) are a member's plans: who, from when,
  until when. Each is charged on its own schedule, monthly, yearly, on the
  1st or on the join anniversary, at the price its plan had on each day.
- **One member reference** for everything, Hacklab Jyväskylä's way: a payment
  with it credits the member's account.
- **Invoices with their own reference**, for labs that work that way or for
  one-off items: a payment with it settles that invoice, and the payment's
  journal entry is its receipt. A plan can send every period on its own
  invoice.
- **Payments nobody can match** go to a suspense account until someone does.
- **Which payment settled which debt** is worked out when it is read, never
  stored (`ledger.Allocate`): a payment on an invoice goes to that invoice;
  everything else pays the oldest open debts first, invoiced or not, and what
  is left is credit for later. Paying an invoice that credit had already
  covered just moves that credit on, so nothing is lost or counted twice.
  An entry and the entry that reverses it cancel out before anything is
  allocated or added up, so an undone fee is not "paid" by its reversal and
  an undone payment is not a new debt.
- **Corrections say what they are about**: a discount or write-off on a
  fee, a refund of a payment, a payment moved to the member it belonged to
  and a match out of suspense record the entry they concern
  (`relates_to_id`), and are set against it, so writing off March settles
  March rather than the oldest debt. Which way an adjustment goes and the
  account on its other side follow from its intent (discount, extra charge,
  write-off, refund), so the board never picks an account.

Posting the subscription charges that have fallen due is **accrual**. It never
looks at when it last ran: it works out every period that should have been
charged and posts the ones that are missing, so it can run any number of
times. `kilta accrue [-dry] SLUG` runs it by hand, `POST /api/accrue` from a
script, and `kilta serve -accrue` at start and then on each lab's new day. It
is off by default so that charging a lab's real members starts when someone
decides it should.

### Changing members

The board adds members and applicants, edits their details, changes their
status (join, pause, resume, resign), subscribes them to plans, switches and
ends their plans, puts them on a reduced rate, records payments and
adjustments, and reverses entries: on the member pages, or through the API.
Every change is recorded in `member_change` with who made it and shown as the
member's history. Changes to details, status and plans raise the member's
`version`; a form or an API call that sends the version it read
(`If-Match: "4"`) is refused with nothing changed if someone else got there
first. Ledger entries only append, so they neither check nor raise it.

On the member page the money reads like a bank statement, without
bookkeeping words: "Owes €60.00, unpaid since 1 Sep", lines that name
themselves ("Membership fee · November 2026", "Payment received") with the
balance after each in words. The board acts on the things themselves: picks
fees on the statement to cancel, write off or discount; refunds, undoes or
moves a payment from its own line; cancels or writes off what is open on an
invoice; and matches a payment the bank import could not place. An extra
charge, a payment by hand and the treasurer's own entry (picking the
account) are the only free-standing money actions.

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
  the lab lists. The API reference at `/api/docs` explains how to get a token,
  and how to keep one fresh with a refresh token; a lab's
  `/.well-known/oauth-protected-resource` names its provider.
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
| a directory admin role | the Access page only (see below) |

### Managing accounts and groups

The **Access** page (`/access`) and the **Single sign-on** section on each
member's page manage the lab's accounts at its Keycloak realm, so nobody has
to use the Keycloak console for routine work. Groups are what a lab's other
services read to know what kind of user someone is; Kilta is a more
convenient and safer way to change them, not a replacement for them.

- **Invite.** Creates the Keycloak user with no password and has Keycloak
  email them a link to set one and verify their address
  (`execute-actions-email`). Inviting from a member's page also links the new
  account to that member. **Resend** sends the link again, but only to an
  account in one of the lab's groups or linked to one of its members.
- **Groups.** Add or remove people from the lab's member groups and board
  groups. Every other group is invisible here and never touched, so changes
  made in the Keycloak console are left alone.
- **Link and unlink** accounts to members, from the member's page: by
  choosing a found account or pasting the ID someone sees on their first
  sign-in. An account with the member's email is offered, but a person still
  chooses: nothing links on email alone. Unlinking leaves the account and its
  groups as they are.

Who can do what:

| | member groups | board groups | link to members |
|---|---|---|---|
| the board (`board_roles`, or `kilta grant`) | yes | no | yes |
| a directory administrator (`-admin-roles`) | yes | yes | no, unless also on the board |

A board member cannot add anyone to a board group, themselves included,
because the board group gives access to every member's finances here. A
directory administrator who is not on the board sees the Access page and
nothing else. Every change is written to `directory_change` with the person
who made it, and the latest are listed at the bottom of the Access page;
Keycloak's own admin events only show the service account.

Setting it up for a lab, after `kilta lab signin` (the server and realm come
from the sign-in issuer):

```sh
kilta lab directory -member-groups /members -board-groups /board \
  -admin-roles realm-management:realm-admin -invite-lifespan 168h \
  jyvaskyla kilta-admin
kilta lab directory -off jyvaskyla      # to turn it off again
```

The client secret is read from `KILTA_DIRECTORY_CLIENT_SECRET` or asked for.
Group paths are comma-separated, since a group's name may contain spaces; a
group in both lists counts as a board group. The command checks that the
client can sign in and reach the Admin API, and warns about groups the realm
does not have. Without it, the pages say administration is not set up, and
everything else works as before. After the first time, the groups, roles and
lifespan are changed on the Settings page.

What a lab asks its Keycloak administrators for:

1. A **second confidential client**, such as `kilta-admin`, with **Service
   accounts** on and every login flow off. It is separate from the sign-in
   client so its secret can be rotated or revoked on its own.
2. On its **Service account roles** tab, from the `realm-management` client:
   `view-users`, `query-users`, `query-groups` and `manage-users`.
3. On its **Client scopes** tab, **Add client scope** → `kc-admin-api` as
   **Default**. Since Keycloak 26.8.2 the Admin API only accepts tokens that
   carry this scope (and the audience it adds); without it every call is a
   bare `401 Unauthorized`, even with all the roles above. Kilta says so
   when it happens.
4. The member and board groups. The board group should carry the lab's board
   role, so being in it is what makes someone the board here.
5. **SMTP** under Realm settings → Email, or invitations cannot be sent. The
   account is still created; use **Resend** once email works.
6. For a directory admin role such as `realm-management:realm-admin` to be
   recognised, it must be in the sign-in client's access token. It is when
   that client has **Full scope allowed** (the default); otherwise add it to
   the client's dedicated scope, or create a realm role such as `sso-admin`
   and list that instead.

The caveat worth repeating: **`manage-users` is realm-wide.** The service
account could edit any user in the realm, including users of other labs and
other services. The group allowlist is enforced by Kilta before anything is
sent, which protects against mistakes, not against a leaked client secret or
a bug here. From Keycloak 26.2 on, fine-grained admin permissions (v2) can
narrow the service account to members of the listed groups only. That is
realm configuration, not code, and worth doing.

Group changes reach other services at the person's next sign-in, like roles.

### Door access

Members open the door with **credentials** (an SSH key, an NFC tag, a phone
number, a Matrix ID), and the door asks whether one may use a **capability**,
`door.unlock`, today. It may when the credential is active, its holder is a
member today, and the capability is in force today; balance does not matter.
A credential grants nothing by itself: `door.unlock` comes with a plan that
grants it, for as long as the member has the plan, or is granted by hand for
access nobody pays for (keyholders, the board). The board manages both on a
member's page or through the API; a member sees their own, and may send in a
credential of their own, which opens nothing until the board approves it. A
door controller calls `POST /api/access/check` with a token
carrying one of the lab's door roles (`door` by default), which reaches that
endpoint and nothing else:

```sh
kilta lab door-roles jyvaskyla "door"   # or on the Settings page
```

Each lab picks the **kinds of credential** its door takes (SSH keys, NFC
tags, phone numbers, Matrix IDs) on the Settings page; nobody can add a kind
the lab does not take.

[docs/door-access.md](docs/door-access.md) has the rules, the API and a
sketch of an SSH door.

### Settings

A lab's own people change its settings on the **Settings** page, and each
change is recorded in `lab_setting_change` with who made it and from what to
what, and listed on the page.

- **The board**: the lab's name, default language, time zone, and the kinds
  of credential the door takes.
- **Account administrators** (the lab's directory admin roles): the roles
  that make someone the board, the door's roles, the API's clients, and the
  account administration's groups, administrator roles and invitation
  lifespan. Not the board: it could otherwise widen its own powers past what
  the provider gives it. Nobody can take the board or administration away
  from themselves there; someone else has to.
- **Whoever deploys Kilta**: the lab's addresses, its sign-in provider and
  clients, and their secrets, with `kilta lab add`, `lab signin` and
  `lab directory`. The page shows them but never a secret.

`kilta lab signin` and `lab directory` change the roles, API clients and
groups only when given the flag for one, so running them again leaves what
was changed on the page as it is.

### Bank statements

Bank files come in on the **Import** page (board only) or through
`POST /api/bank/statements`, which takes the file as the bank gave it, so a
script that fetches statements (such as holvi-playwright) can send them
straight on. The page asks nothing: it imports every file it can in one
step, then says what was done and what needs attention (payments without a
known reference, files it could not import, stored rows a statement no
longer lists). Without `apply` the API only says what importing would do.

- **Formats** are read in `internal/importer`: each is a `Detect` and a
  `Parse` into `internal/bank`'s `Statement`, and the format is worked out
  from the file's content, never its name. Holvi has two: the accounting
  journal (bookkeeping categories, no ids) and the account statement
  (Holvi's filing ID on each row, no categories); then Epassi's export.
  Another bank or benefit provider is another entry in `importer.Formats`;
  nothing after it changes.
- **`internal/finance`** stores every transaction (`bank_transaction`) and
  posts money in as payments through labdb: a member's reference (or an old
  one) credits the member, an invoice's reference the invoice, anything
  else goes to suspense. The entry posted for a transaction is linked by
  `entry_id`, so it is posted once however many files list it.
- **Two kinds of id.** A transaction keeps the bank's own id (`bank_id`,
  from a file that has ids) and the one a format computes from the row
  (`computed_id`, from a file that has none), so importing the same file or
  an overlapping period again stores and posts nothing twice. The first time
  a file of the other kind lists a transaction there is no id to go by, so
  the two are paired by what both files say (`finance/pairing.go`): same
  booking day and amount, then value day, counterparty and reference, then
  value day and counterparty, then the value day alone only when exactly one
  is left on each side. What cannot be paired that way is stored as new
  rather than guessed. The journal's categories and texts win; the
  statement's fill in what the journal lacks. On Holvi's real exports for
  the first half of 2025 every statement row paired, in either order.
- **Past entries, opening balances and the credit-from day.** A script that
  brings members over from elsewhere may post their history first, line by
  line, with `POST /api/members/{id}/past-entries`: each a signed amount on
  its day, a payment or a charge, with no plan or period needed
  (`finance/past.go`). Then it posts each member's balance on the day Kilta
  takes over with `POST /api/members/{id}/opening-balance`. That counts
  every fee and payment up to the day, so apart from past entries it must be
  the first thing on the member's account (anything else on or before the
  day is refused), and what is posted, once, is only what the past entries
  leave unexplained: all of it with none, nothing when they explain it all.
  Both go against the opening balances account, never the bank or income,
  and nothing else may (the entries API refuses its account code). The
  first import after them sets the lab's credit-from day to the day after
  the latest, and it never moves; earlier rows are stored for the finance
  view only, and a past entry or opening balance on or after it is refused.
  A lab with neither has no such day, and every payment credits. Opening
  balances are the only entries with `source='registry'`; the generic
  entries API refuses it. The bank API's `creditFrom` sets the day
  explicitly instead.
- **Past payments and the bank's rows** are the same money when the row
  carries the member's reference and has the same amount, booked (or with a
  value date) on the same day. Kilta links the stored row to the past
  payment whichever comes first: posting a past payment looks among stored
  rows, and every import looks among past payments. Pairs alike in all of
  that are interchangeable and are linked in order. What is left on either
  side is listed at `GET /api/past-payments/unmatched` for a person to look
  at; none of it changes a balance.
- The first statement that names a Business ID pins it, and the first that
  names an IBAN pins that; a statement for another is refused.
- **Payment providers** such as Epassi send their own report of what
  members paid through them. Each payment credits the member the gross; the
  provider's commission is the lab's cost, and the rest is owed by the
  provider (`provider_receivable`) until its payout shows up on the bank
  statement. A provider format also says how its payouts look on a bank
  statement (`IsPayout`), and the importer marks those rows, so they settle
  what the provider owed instead of crediting anyone.

### Finance pages

`/finance` (board only) shows the bank account by year: income and spending
by the bank's category, and balances. Balances are never summed from zero:
the board records the bank's balance on a day (31.12., say), every other one
follows from the nearest recorded one and the transactions in between, and
each recorded balance is checked against the one before it.
`/finance/transactions` lists them, each linked to the member it credited.
`/finance/suspense` lists payments no reference matched: the board matches
one to a member (recorded in their history) or marks it as not a member's
payment (other income). A payer whose name matches exactly one member's is
suggested, never matched automatically.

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
| `cmd/kilta` | The command: `serve`, `lab add`, `lab signin`, `lab door-roles`, `lab directory`, `lab list`, `link`, `grant`, `seed`, `accrue` |
| `internal/money`, `date`, `timestamp`, `reference`, `membership`, `sshkey`, `access`, `bank` | Domain rules and value types, no I/O |
| `internal/importer` | Reading bank files into `bank.Statement`s, one package per format |
| `internal/finance` | Storing statements and posting their payments |
| `internal/db` | Opening and migrating databases; `controldb` and `labdb` hold the SQL and sqlc output |
| `internal/lab` | Finding the lab for a request, and changing its settings |
| `internal/auth` | Who is signed in |
| `internal/directory`, `internal/keycloak` | Who may change which groups at the provider, and a small Keycloak Admin API client |
| `internal/i18n` | Translations and number and date formats |
| `internal/api` | Huma operations |
| `internal/web` | Page handlers, templ views and static files |
| `internal/server` | Puts it all together |

## Running it

Kilta is one binary and a directory of SQLite files; where and how it runs is
kept outside this repository.

```sh
CGO_ENABLED=0 go build -trimpath -o kilta ./cmd/kilta
```

The generated code is committed, so the build needs neither sqlc nor templ.
A host needs:

- `kilta serve -addr 127.0.0.1:8080`, with `KILTA_DATA` set to the directory
  for the databases and `KILTA_SESSION_SECRET` to at least 32 random
  characters (`openssl rand -hex 32`). Add `-accrue` once a lab should be
  charged.
- A reverse proxy in front for HTTPS that passes the `Host` header on, since
  that picks the lab. Kilta takes every request that is not to localhost to
  have come over HTTPS.
- Each lab set up once with `kilta lab add`, `lab signin` and
  `lab directory`, run with the same `KILTA_DATA`.

Run one server per data directory. To back up while it runs, copy each
database with `sqlite3 FILE ".backup COPY"`: the databases are in WAL mode,
so copying the files mid-write is not safe.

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
| `kcadmin` / `kcadmin` | a realm administrator | the Access page only |

Invitations sent from the Access page are caught by Mailpit, at
<http://localhost:8025>.

A script can get an access token from the `kilta-cli` client and call the API:

```sh
token=$(curl -s http://localhost:8180/realms/jyvaskyla/protocol/openid-connect/token \
  -d grant_type=password -d client_id=kilta-cli -d username=hallitus -d password=hallitus \
  | python3 -c 'import sys, json; print(json.load(sys.stdin)["access_token"])')
curl -H "Authorization: Bearer $token" http://jyvaskyla.localhost:8080/api/members
```

The password grant is switched on for `kilta-cli` only here, so `curl` can get
a token; a real lab's script client uses the device grant. Add
`-d 'scope=openid offline_access'` to get an offline refresh token too. A door
controller has its own client, `kilta-door`, whose token may only check door
access:

```sh
token=$(curl -s http://localhost:8180/realms/jyvaskyla/protocol/openid-connect/token \
  -d grant_type=client_credentials -d client_id=kilta-door -d client_secret=kilta-door-local-secret \
  | python3 -c 'import sys, json; print(json.load(sys.stdin)["access_token"])')
curl -H "Authorization: Bearer $token" -H 'content-type: application/json' \
  http://jyvaskyla.localhost:8080/api/access/check -d '{"kind":"ssh","value":"ssh-ed25519 AAAA…"}'
```
 Keycloak's admin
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
