package db_test

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/HacklabJKL/kilta/internal/db"
	"github.com/HacklabJKL/kilta/internal/db/controldb"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
)

// The column types only give Go the right type; SQLite cannot attach a check
// to a type, so each column carries its own. This test applies every
// migration and fails if a column has the wrong type for its name, or a typed
// column is missing its check, so neither can be forgotten.
func TestSchemasFollowTheConventions(t *testing.T) {
	for name, migrations := range map[string]fs.FS{"lab": labdb.Migrations, "control": controldb.Migrations} {
		t.Run(name, func(t *testing.T) {
			for _, problem := range lint(t, migrations) {
				t.Error(problem)
			}
		})
	}
}

// The test above is only worth having if it catches mistakes.
func TestTheConventionCheckCatchesMistakes(t *testing.T) {
	bad := fstest.MapFS{"00001_bad.sql": {Data: []byte(`-- +goose Up
CREATE TABLE thing (
  id          INTEGER PRIMARY KEY,
  joined_on   DATE_TEXT NOT NULL,
  seen_at     TEXT NOT NULL,
  price_cents INTEGER NOT NULL,
  due_date    DATE,
  paid_cents  CENTS_INTEGER NOT NULL CHECK (typeof(paid_cents) = 'integer'),
  owed_cents  CENTS_INTEGER CHECK (typeof(owed_cents) IN ('integer', 'null')),
  fee_cents   CENTS_INTEGER CHECK (fee_cents IS NULL OR fee_cents > 0),
  made_at     TIMESTAMP_TEXT NOT NULL CHECK (made_at IS strftime('%Y-%m-%dT%H:%M:%SZ', made_at))
);
`)}}
	got := strings.Join(lint(t, bad), "\n")
	for _, want := range []string{
		"thing.joined_on: DATE_TEXT needs",
		"thing.seen_at: named like a timestamp",
		"thing.price_cents: named like money",
		"thing.due_date: DATE",
		"thing.fee_cents: CENTS_INTEGER needs",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missed %q; got:\n%s", want, got)
		}
	}
	for _, fine := range []string{"thing.paid_cents", "thing.owed_cents", "thing.made_at"} {
		if strings.Contains(got, fine) {
			t.Errorf("flagged a correct column %s:\n%s", fine, got)
		}
	}
}

var (
	space   = regexp.MustCompile(`\s+`)
	isDate  = regexp.MustCompile(`(_on|_date)$|^(period|as_of|effective_from)$`)
	builtin = map[string]bool{"DATE": true, "DATETIME": true, "TIMESTAMP": true, "TIME": true}
)

// lint lists every column that breaks the conventions in the schema the
// migrations build.
func lint(t *testing.T, migrations fs.FS) []string {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Open(ctx, filepath.Join(t.TempDir(), "lint.db"), migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	tables, err := conn.QueryContext(ctx, `SELECT name, sql FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'goose_db_version'`)
	if err != nil {
		t.Fatal(err)
	}
	type table struct{ name, sql string }
	var all []table
	for tables.Next() {
		var tb table
		if err := tables.Scan(&tb.name, &tb.sql); err != nil {
			t.Fatal(err)
		}
		tb.sql = space.ReplaceAllString(tb.sql, " ")
		all = append(all, tb)
	}
	if err := tables.Err(); err != nil {
		t.Fatal(err)
	}
	tables.Close()

	var problems []string
	for _, tb := range all {
		for _, col := range columns(t, conn, tb.name) {
			problems = append(problems, lintColumn(tb.name, tb.sql, col.name, col.typ)...)
		}
	}
	return problems
}

func lintColumn(table, sql, col, typ string) []string {
	var p []string
	where := table + "." + col + ": "
	want := func(t string) {
		if typ != t {
			p = append(p, fmt.Sprintf("%snamed like %s, so it should be %s, not %q", where, kind(t), t, typ))
		}
	}
	needs := func(check string) {
		if !strings.Contains(sql, check) {
			p = append(p, fmt.Sprintf("%s%s needs %s", where, typ, check))
		}
	}

	if builtin[typ] {
		p = append(p, where+typ+" gets numeric storage and the driver turns it into time.Time; use DATE_TEXT or TIMESTAMP_TEXT")
	}
	switch {
	case strings.HasSuffix(col, "_at"):
		want("TIMESTAMP_TEXT")
	case strings.HasSuffix(col, "_cents"):
		want("CENTS_INTEGER")
	case isDate.MatchString(col) && !builtin[typ]:
		want("DATE_TEXT")
	}

	switch typ {
	case "DATE_TEXT":
		needs("CHECK (" + col + " IS date(" + col)
	case "TIMESTAMP_TEXT":
		needs("CHECK (" + col + " IS strftime('%Y-%m-%dT%H:%M:%SZ', " + col + "))")
	case "CENTS_INTEGER":
		// A column that may be NULL says so in the same check.
		if !strings.Contains(sql, "CHECK (typeof("+col+") IN ('integer', 'null'))") {
			needs("CHECK (typeof(" + col + ") = 'integer')")
		}
	}
	return p
}

func kind(typ string) string {
	switch typ {
	case "TIMESTAMP_TEXT":
		return "a timestamp"
	case "CENTS_INTEGER":
		return "money"
	}
	return "a date"
}

type column struct{ name, typ string }

func columns(t *testing.T, conn *sql.DB, table string) []column {
	t.Helper()
	rows, err := conn.Query(`SELECT name, type FROM pragma_table_xinfo(?)`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []column
	for rows.Next() {
		var c column
		if err := rows.Scan(&c.name, &c.typ); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
