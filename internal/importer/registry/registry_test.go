package registry_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/db"
	"github.com/HacklabJKL/kilta/internal/db/labdb"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/importer/registry"
	"github.com/HacklabJKL/kilta/internal/membership"
	"github.com/HacklabJKL/kilta/internal/money"
)

// fakeKey is a structurally valid ed25519 public key made of fake key
// material.
func fakeKey(fill byte) string {
	typ := []byte("ssh-ed25519")
	blob := binary.BigEndian.AppendUint32(nil, uint32(len(typ)))
	blob = append(blob, typ...)
	blob = binary.BigEndian.AppendUint32(blob, 32)
	for range 32 {
		blob = append(blob, fill)
	}
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob)
}

var key = fakeKey(1)

const today = date.Date("2026-03-14")

// file is obviously fake: joined in November, charged from December, two
// payments.
var file = `email   testi@example.invalid
fee     10
date    2025-11-20
id      7
ref     RF27100078
tel     000 000 0000
lang    en
town    Testikylä
keyID   ` + key + ` testi@laptop
keyname Testi
birthyear 1900
--
2025-12-01      -10
2025-12-05       20   TESTI JASEN
2026-01-01      -10
2026-02-01      -10
2026-03-01      -10
2026-03-02       10   TESTI JASEN
`

var words = registry.Words{Fee: "Jäsenmaksu", Door: "Kulkuoikeus", Payment: "Maksu", Adjustment: "Oikaisu"}

func open(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "lab.db"), labdb.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := labdb.SetUpAccounts(context.Background(), conn, "fi"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bad, err := labdb.New(conn).UnbalancedEntries(context.Background())
		if err != nil || len(bad) > 0 {
			t.Errorf("unbalanced journal entries: %v %v", bad, err)
		}
	})
	return conn
}

func plan(t *testing.T, conn *sql.DB, text string, status membership.Status, o registry.Overrides) registry.Plan {
	t.Helper()
	return planOn(t, conn, text, status, today, o)
}

func planOn(t *testing.T, conn *sql.DB, text string, status membership.Status, on date.Date, o registry.Overrides) registry.Plan {
	t.Helper()
	p, err := registry.PlanFile(context.Background(), labdb.New(conn), "Testi_Jasen", []byte(text), status, on, o)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func apply(t *testing.T, conn *sql.DB, p registry.Plan) registry.Outcome {
	t.Helper()
	out, err := registry.Apply(context.Background(), conn, p, "tester", today, words)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func codes(issues []registry.Issue) []registry.IssueCode {
	out := make([]registry.IssueCode, len(issues))
	for i, is := range issues {
		out[i] = is.Code
	}
	return out
}

func has(issues []registry.Issue, c registry.IssueCode) bool {
	return slices.Contains(codes(issues), c)
}

func balance(t *testing.T, conn *sql.DB, id int64) (int64, money.Cents) {
	t.Helper()
	got, err := labdb.New(conn).ImportReceivableTotals(context.Background(), sql.NullInt64{Int64: id, Valid: true})
	if err != nil {
		t.Fatal(err)
	}
	return got.Lines, got.BalanceCents
}

func accrue(t *testing.T, conn *sql.DB, id int64, upTo date.Date) int {
	t.Helper()
	n, err := labdb.Accrue(context.Background(), conn, id, upTo, "test")
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAMemberFileIsRecognisedByItsContent(t *testing.T) {
	k, _, ok := importer.Detect([]byte(file))
	if !ok || k.ID != registry.Kind {
		t.Fatalf("not recognised as a member file")
	}
	for _, c := range []struct {
		data   string
		reason importer.Reason
	}{
		{"# Just a README\n\nSome text.\n", importer.NotRecognised},
		{"\xff\xfe\x00\x81", importer.NotText},
		{"", importer.Empty},
		{strings.Repeat("x", importer.MaxBytes()+1), importer.TooLarge},
		// The header keys alone are not enough without the ledger's line.
		{"id 7\ndate 2025-01-01\n", importer.NotRecognised},
	} {
		if _, reason, ok := importer.Detect([]byte(c.data)); ok || reason != c.reason {
			t.Errorf("%.20q: ok %v, reason %q, want %q", c.data, ok, reason, c.reason)
		}
	}
}

func TestACleanFileKeepsItsIDAndReference(t *testing.T) {
	conn := open(t)
	p := plan(t, conn, file, membership.Active, registry.Overrides{})
	if len(p.Blockers) > 0 || len(p.Warnings) > 0 {
		t.Fatalf("blockers %v, warnings %v", codes(p.Blockers), codes(p.Warnings))
	}
	if p.ID != 7 || p.Reference != "RF27100078" || p.OldReference != "" {
		t.Errorf("id %d, reference %q, old %q", p.ID, p.Reference, p.OldReference)
	}
	if p.FirstNames != "Testi" || p.LastName != "Jasen" || p.Language != "en" || p.Municipality != "Testikylä" {
		t.Errorf("details %+v", p)
	}
	if p.Balance != -1000 || p.ChargeCount != 4 || p.PaymentCount != 2 {
		t.Errorf("balance %s, %d charges, %d payments", p.Balance, p.ChargeCount, p.PaymentCount)
	}
	// The current fee starts after the file's last charge, never earlier.
	if !p.HasFee || p.Fee != 1000 || p.FeeFrom != "2026-04-01" {
		t.Errorf("fee %s from %s", p.Fee, p.FeeFrom)
	}
	if len(p.Keys) != 1 || p.Keys[0].Value != key || p.Keys[0].Label != "Testi" {
		t.Errorf("keys %+v", p.Keys)
	}
}

func TestImportingWritesTheMemberAndTheBalanceMatchesTheFile(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	out := apply(t, conn, plan(t, conn, file, membership.Active, registry.Overrides{}))
	if out != (registry.Outcome{MemberID: 7, Entries: 6, Balance: -1000, Keys: 1}) {
		t.Errorf("outcome %+v", out)
	}
	q := labdb.New(conn)
	m, err := q.GetMember(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if m.Reference.String != "RF27100078" || m.JoinedOn == nil || *m.JoinedOn != "2025-11-20" {
		t.Errorf("member %+v", m)
	}
	if m.Phone.Valid || m.BirthYear.Valid {
		t.Error("phone or birth year imported")
	}
	if n, b := balance(t, conn, 7); n != 6 || b != -1000 {
		t.Errorf("%d lines, balance %s", n, b)
	}
	status, err := labdb.StatusByMember(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if status[7] != membership.Active {
		t.Errorf("status %s", status[7])
	}
	// The file charged every month, so accrual has nothing to add until
	// April, which it charges at the current fee.
	if n := accrue(t, conn, 7, "2026-03-31"); n != 0 {
		t.Errorf("accrual posted %d", n)
	}
	if n := accrue(t, conn, 7, "2026-04-01"); n != 1 {
		t.Errorf("accrual posted %d for April", n)
	}
	// The member list shows how far they have been charged.
	rows, err := q.ListMembers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].LastChargedPeriod == nil || *rows[0].LastChargedPeriod != "2026-04-01" {
		t.Errorf("charged to %v", rows[0].LastChargedPeriod)
	}
	// The SSH key is stored, but a 10 € fee does not pay for the door, so
	// no door access comes with it.
	var kind, value string
	if err := conn.QueryRow("SELECT kind, value FROM access_token WHERE member_id = 7").Scan(&kind, &value); err != nil {
		t.Fatal(err)
	}
	var grants int
	conn.QueryRow("SELECT COUNT(*) FROM member_capability WHERE member_id = 7 AND capability = 'door.unlock' AND revoked_on IS NULL").Scan(&grants)
	if kind != "ssh" || value != key || grants != 0 {
		t.Errorf("token %s %q, %d grants", kind, value, grants)
	}
	var action string
	conn.QueryRow("SELECT action FROM member_change WHERE member_id = 7").Scan(&action)
	if action != registry.ChangeAction {
		t.Errorf("change recorded as %q", action)
	}
}

func TestDroppingTheSameFileAgainChangesNothing(t *testing.T) {
	conn := open(t)
	apply(t, conn, plan(t, conn, file, membership.Active, registry.Overrides{}))
	again := plan(t, conn, file, membership.Active, registry.Overrides{})
	if !again.AlreadyImported || len(again.Blockers) > 0 {
		t.Fatalf("already imported %v, blockers %v", again.AlreadyImported, codes(again.Blockers))
	}
	if _, err := registry.Apply(context.Background(), conn, again, "tester", today, words); err == nil {
		t.Error("applied twice")
	}
	if n, _ := balance(t, conn, 7); n != 6 {
		t.Errorf("%d lines after a second drop", n)
	}
}

func TestChargesAndPaymentsAddedSinceDoNotMakeTheFileDifferent(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	apply(t, conn, plan(t, conn, file, membership.Active, registry.Overrides{}))
	accrue(t, conn, 7, "2026-06-01")
	if _, err := labdb.RecordPayment(ctx, conn, labdb.Payment{
		Date: "2026-06-02", Amount: money.Euros(30), Source: "test", SourceID: "1", Reference: "RF27100078",
	}); err != nil {
		t.Fatal(err)
	}
	if again := planOn(t, conn, file, membership.Active, "2026-06-14", registry.Overrides{}); !again.AlreadyImported {
		t.Errorf("not recognised as imported: %v", codes(again.Blockers))
	}
}

func TestAChangedVersionOfAnImportedFileIsRefused(t *testing.T) {
	conn := open(t)
	apply(t, conn, plan(t, conn, file, membership.Active, registry.Overrides{}))
	changed := plan(t, conn, file+"2026-03-10       5   late payment\n", membership.Active, registry.Overrides{})
	if !has(changed.Blockers, registry.DifferentVersion) {
		t.Errorf("blockers %v", codes(changed.Blockers))
	}
}

func TestAMemberAddedInKiltaIsNotOverwritten(t *testing.T) {
	conn := open(t)
	for range 7 {
		if _, err := labdb.AddMember(context.Background(), conn, labdb.NewMember{FirstNames: "Joku", LastName: "Muu"}); err != nil {
			t.Fatal(err)
		}
	}
	p := plan(t, conn, file, membership.Active, registry.Overrides{})
	if !has(p.Blockers, registry.IDTaken) {
		t.Errorf("blockers %v", codes(p.Blockers))
	}
}

func TestAnOldReferenceIsKeptAsAnAlias(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	p := plan(t, conn, strings.Replace(file, "RF27100078", "2017 04118", 1), membership.Active, registry.Overrides{})
	if len(p.Blockers) > 0 || p.Reference != "RF27100078" || p.OldReference != "201704118" {
		t.Fatalf("reference %q, old %q, blockers %v", p.Reference, p.OldReference, codes(p.Blockers))
	}
	apply(t, conn, p)
	q := labdb.New(conn)
	for _, ref := range []string{"RF27100078", "201704118"} {
		if id, err := q.MemberByReference(ctx, sql.NullString{String: ref, Valid: true}); err != nil || id != 7 {
			t.Errorf("%s: member %d, %v", ref, id, err)
		}
	}
	// A payment with the old reference, as a standing order would make it,
	// reaches the member.
	res, err := labdb.RecordPayment(ctx, conn, labdb.Payment{
		Date: "2026-03-20", Amount: money.Euros(10), Source: "test", SourceID: "old", Reference: "000 2017 04118",
	})
	if err != nil || res.MemberID != 7 {
		t.Errorf("payment went to %d, %v", res.MemberID, err)
	}

	other := strings.NewReplacer("id      7", "id      8", "2017 04118", "201704118", key, fakeKey(3)).
		Replace(strings.Replace(file, "RF27100078", "2017 04118", 1))
	second, err := registry.PlanFile(ctx, q, "Toinen_Jasen", []byte(other), membership.Active, today, registry.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(second.Blockers, func(i registry.Issue) bool {
		return i.Code == registry.OldReferenceTaken && i.Member == 7
	}) {
		t.Errorf("blockers %v", codes(second.Blockers))
	}
}

func TestTheLedgerIsKeptAsTheFileHasIt(t *testing.T) {
	conn := open(t)
	p := plan(t, conn, file+"2026-03-10       -5   correction\n", membership.Active, registry.Overrides{})
	var kinds []registry.EntryKind
	for _, e := range p.Entries {
		kinds = append(kinds, e.Kind)
	}
	want := []registry.EntryKind{registry.Charge, registry.Payment, registry.Charge, registry.Charge,
		registry.Charge, registry.Payment, registry.Adjustment}
	if !slices.Equal(kinds, want) {
		t.Errorf("kinds %v", kinds)
	}
	if !has(p.Warnings, registry.Adjustments) {
		t.Errorf("warnings %v", codes(p.Warnings))
	}
	apply(t, conn, p)
	if n, b := balance(t, conn, 7); n != 7 || b != -1500 {
		t.Errorf("%d lines, balance %s", n, b)
	}
	var description string
	conn.QueryRow("SELECT description FROM journal_entry WHERE source = 'registry' AND source_id = '7/2026-03-10/-500/1'").Scan(&description)
	if description != "correction" {
		t.Errorf("adjustment described as %q", description)
	}
}

func TestTwoIdenticalPaymentsOnOneDayAreBothKept(t *testing.T) {
	conn := open(t)
	p := plan(t, conn, file+"2026-03-02       10   TESTI JASEN\n", membership.Active, registry.Overrides{})
	apply(t, conn, p)
	if n, b := balance(t, conn, 7); n != 7 || b != 0 {
		t.Errorf("%d lines, balance %s", n, b)
	}
}

func TestTwoChargesInOneMonthAreRefused(t *testing.T) {
	conn := open(t)
	p := plan(t, conn, strings.Replace(file, "2026-01-01      -10", "2026-01-01      -10\n2026-01-01      -10", 1),
		membership.Active, registry.Overrides{})
	if !has(p.Blockers, registry.TwoCharges) {
		t.Errorf("blockers %v", codes(p.Blockers))
	}
}

func TestAPausedMemberEndsInTheLastMonthTheFileCharged(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	p := plan(t, conn, file, membership.Paused, registry.Overrides{})
	if len(p.Blockers) > 0 || p.EndMonth != "2026-03-01" || *p.EndedOn() != "2026-03-31" {
		t.Fatalf("end %s, blockers %v", p.EndMonth, codes(p.Blockers))
	}
	if !has(p.Notes, registry.DoorByHand) {
		t.Errorf("notes %v", codes(p.Notes))
	}
	apply(t, conn, p)
	status, _ := labdb.StatusByMember(ctx, labdb.New(conn))
	if status[7] != membership.Paused {
		t.Errorf("status %s", status[7])
	}
	if n := accrue(t, conn, 7, "2026-06-01"); n != 0 {
		t.Errorf("accrual posted %d", n)
	}
	// The key is kept, but a paused member is not let in.
	var tokens, grants int
	conn.QueryRow("SELECT COUNT(*) FROM access_token WHERE member_id = 7").Scan(&tokens)
	conn.QueryRow("SELECT COUNT(*) FROM member_capability WHERE member_id = 7").Scan(&grants)
	if tokens != 1 || grants != 0 {
		t.Errorf("%d tokens, %d grants", tokens, grants)
	}
}

func TestUnpaidAndFormerMembersKeepWhyTheyEnded(t *testing.T) {
	for _, s := range []membership.Status{membership.Unpaid, membership.Former} {
		conn := open(t)
		apply(t, conn, plan(t, conn, file, s, registry.Overrides{}))
		status, _ := labdb.StatusByMember(context.Background(), labdb.New(conn))
		if status[7] != s {
			t.Errorf("imported as %s, reads as %s", s, status[7])
		}
	}
}

func TestALaterEndMonthIsChargedByAccrualUpToIt(t *testing.T) {
	conn := open(t)
	p := planOn(t, conn, file, membership.Paused, "2026-08-14", registry.Overrides{EndMonth: "2026-05"})
	if p.EndMonth != "2026-05-01" || !has(p.Warnings, registry.TrailingCharges) {
		t.Fatalf("end %s, warnings %v", p.EndMonth, codes(p.Warnings))
	}
	if i := p.Warnings[slices.Index(codes(p.Warnings), registry.TrailingCharges)]; len(i.Months) != 2 || i.Amount != 2000 {
		t.Errorf("trailing %+v", i)
	}
	apply(t, conn, p)
	if n := accrue(t, conn, 7, "2026-08-01"); n != 2 {
		t.Errorf("accrual posted %d", n)
	}
}

func TestAnEndMonthBeforeJoiningIsRefused(t *testing.T) {
	conn := open(t)
	for _, end := range []string{"2020-01", "March"} {
		p := plan(t, conn, file, membership.Former, registry.Overrides{EndMonth: end})
		if !has(p.Blockers, registry.EndBeforeJoin) && !has(p.Blockers, registry.BadEndMonth) {
			t.Errorf("%s: blockers %v", end, codes(p.Blockers))
		}
	}
}

func TestAnApplicantIsNeverChargedNorLetIn(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	p := plan(t, conn, file, membership.Applicant, registry.Overrides{})
	apply(t, conn, p)
	q := labdb.New(conn)
	m, _ := q.GetMember(ctx, 7)
	if m.JoinedOn != nil || !strings.Contains(m.Notes.String, "2025-11-20") {
		t.Errorf("joined %v, notes %q", m.JoinedOn, m.Notes.String)
	}
	status, _ := labdb.StatusByMember(ctx, q)
	if _, ok := status[7]; ok {
		t.Errorf("an applicant has status %s", status[7])
	}
	if n := accrue(t, conn, 7, "2026-06-01"); n != 0 {
		t.Errorf("accrual posted %d", n)
	}
	// Their ledger is still the file's.
	if n, b := balance(t, conn, 7); n != 6 || b != -1000 {
		t.Errorf("%d lines, balance %s", n, b)
	}
}

func TestAFileWithoutAnIDJoinDateOrFeeIsRefused(t *testing.T) {
	conn := open(t)
	for line, code := range map[string]registry.IssueCode{
		"id      7\n":          registry.NoID,
		"date    2025-11-20\n": registry.NoJoinDate,
		"fee     10\n":         registry.NoFee,
	} {
		if p := plan(t, conn, strings.Replace(file, line, "", 1), membership.Active, registry.Overrides{}); !has(p.Blockers, code) {
			t.Errorf("without %q: blockers %v", line, codes(p.Blockers))
		}
	}
	for line, code := range map[string]registry.IssueCode{
		"2026-01-01      -1O":    registry.NotWholeEuros,
		"2026-01-01      -10.50": registry.NotWholeEuros,
		"2026-01-01      0":      registry.ZeroAmount,
		"1.1.2026        -10":    registry.BadLedgerLine,
	} {
		bad := strings.Replace(file, "2026-01-01      -10", line, 1)
		if p := plan(t, conn, bad, membership.Active, registry.Overrides{}); !has(p.Blockers, code) {
			t.Errorf("%q: blockers %v", line, codes(p.Blockers))
		}
	}
}

func TestASkippedMonthIsReportedAndNeverCharged(t *testing.T) {
	conn := open(t)
	p := plan(t, conn, strings.Replace(file, "2026-02-01      -10\n", "", 1), membership.Active, registry.Overrides{})
	i := slices.Index(codes(p.Warnings), registry.SkippedMonths)
	if len(p.Blockers) > 0 || i < 0 || !slices.Equal(p.Warnings[i].Months, []date.Period{"2026-02-01"}) {
		t.Fatalf("blockers %v, warnings %+v", codes(p.Blockers), p.Warnings)
	}
	apply(t, conn, p)
	if _, b := balance(t, conn, 7); b != 0 {
		t.Errorf("balance %s", b)
	}
	// No fee is known for February, so accrual leaves it alone.
	if n := accrue(t, conn, 7, "2026-03-31"); n != 0 {
		t.Errorf("accrual posted %d", n)
	}
}

func TestMonthsAfterTheLastChargeAreChargedByAccrual(t *testing.T) {
	conn := open(t)
	text := strings.NewReplacer("2026-03-01      -10\n", "", "2026-02-01      -10\n", "").Replace(file)
	p := plan(t, conn, text, membership.Active, registry.Overrides{})
	if p.FeeFrom != "2026-02-01" || !has(p.Warnings, registry.TrailingCharges) {
		t.Fatalf("fee from %s, warnings %v", p.FeeFrom, codes(p.Warnings))
	}
	apply(t, conn, p)
	if n := accrue(t, conn, 7, today); n != 2 {
		t.Errorf("accrual posted %d", n)
	}
}

func TestOnlyTheCurrentFeeIsImported(t *testing.T) {
	conn := open(t)
	p := plan(t, conn, strings.Replace(file, "fee     10", "fee     20,15 2024-05-05", 1), membership.Active, registry.Overrides{})
	if p.Fee != 2000 || p.FeeClass != registry.DoorRegular || !has(p.Warnings, registry.SeveralFees) {
		t.Errorf("fee %s (%s), warnings %v", p.Fee, p.FeeClass, codes(p.Warnings))
	}
	// A discount that has not expired yet is the fee now, but what the fee
	// pays for once it changes is for the board to decide: no door access.
	p = plan(t, conn, strings.Replace(file, "fee     10", "fee     20,15 2027-01-01", 1), membership.Active, registry.Overrides{})
	if p.Fee != 1500 || p.FeeClass != registry.Unclassified || p.Door || !has(p.Warnings, registry.FeeChangesLater) {
		t.Errorf("fee %s (%s), door %v, warnings %v", p.Fee, p.FeeClass, p.Door, codes(p.Warnings))
	}
	if len(p.FeeCharges) != 1 || p.FeeCharges[0].Amount != 1500 {
		t.Errorf("charges %+v", p.FeeCharges)
	}
	// A fee that ran out in the past changes nothing from now on.
	if p := plan(t, conn, strings.Replace(file, "fee     10", "fee     10 2020-01-01", 1), membership.Active, registry.Overrides{}); p.FeeClass != registry.BasicRegular || has(p.Warnings, registry.FeeChangesLater) {
		t.Errorf("an old dated fee: class %s, warnings %v", p.FeeClass, codes(p.Warnings))
	}
}

func TestSSHKeys(t *testing.T) {
	conn := open(t)
	// However it is pasted, a key is the same key.
	p := plan(t, conn, strings.Replace(file, "keyname Testi", "keyID   "+key+"   other@host\nkeyID 123456\nkeyID 0\nkeyname Testi", 1),
		membership.Active, registry.Overrides{})
	if len(p.Keys) != 1 || !has(p.Warnings, registry.NotAKey) {
		t.Errorf("keys %+v, warnings %v", p.Keys, codes(p.Warnings))
	}
	apply(t, conn, p)

	// A key another member holds stops the import.
	other := strings.NewReplacer("id      7", "id      8", "RF27100078", "RF43100081").Replace(file)
	second, err := registry.PlanFile(context.Background(), labdb.New(conn), "Toinen_Jasen", []byte(other), membership.Active, today, registry.Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(second.Blockers, func(i registry.Issue) bool { return i.Code == registry.KeyTaken && i.Member == 7 }) {
		t.Errorf("blockers %v", codes(second.Blockers))
	}
}

func TestABatchRefusesTheSecondFileWithTheSameIDOrKey(t *testing.T) {
	conn := open(t)
	a := plan(t, conn, file, membership.Active, registry.Overrides{})
	b := plan(t, conn, file, membership.Active, registry.Overrides{})
	b.FileName = "Copy"
	registry.CheckBatch([]*registry.Plan{&a, &b})
	if len(a.Blockers) > 0 || !has(b.Blockers, registry.SameIDInBatch) || !has(b.Blockers, registry.SameKeyInBatch) {
		t.Errorf("first %v, second %v", codes(a.Blockers), codes(b.Blockers))
	}
}

func TestAFailedCheckRollsTheWholeMemberBack(t *testing.T) {
	conn := open(t)
	p := plan(t, conn, file, membership.Active, registry.Overrides{})
	p.Balance++
	_, err := registry.Apply(context.Background(), conn, p, "tester", today, words)
	if !errors.Is(err, registry.ErrCheckFailed) {
		t.Fatalf("err %v", err)
	}
	for _, table := range []string{"member", "journal_entry", "recurring_charge", "access_token", "member_change", "membership_interval"} {
		var n int
		conn.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n)
		if n != 0 {
			t.Errorf("%s has %d rows after a rollback", table, n)
		}
	}
}

func TestEditedNamesAreUsed(t *testing.T) {
	conn := open(t)
	first, last := "Testi Tapani", "Jäsen-Esimerkki"
	p := plan(t, conn, file, membership.Active, registry.Overrides{FirstNames: &first, LastName: &last})
	if p.FirstNames != first || p.LastName != last {
		t.Errorf("names %q %q", p.FirstNames, p.LastName)
	}
	empty := ""
	if p := plan(t, conn, file, membership.Active, registry.Overrides{FirstNames: &empty, LastName: &empty}); !has(p.Blockers, registry.NoName) {
		t.Errorf("blockers %v", codes(p.Blockers))
	}
}

func TestParse(t *testing.T) {
	f := registry.Parse("X_Y", []byte("id 1\ncall something\n--\n2021-10-01       -10\n2021-10-28  10   NAME HERE\n# c\n"), today)
	if len(f.Lines) != 2 || f.Lines[0].Note != "" || f.Lines[1].Note != "NAME HERE" {
		t.Errorf("lines %+v", f.Lines)
	}
	if !slices.Equal(f.Unknown, []string{"call something"}) {
		t.Errorf("unknown %v", f.Unknown)
	}
	for name, want := range map[string][2]string{
		"Testi_Tapani_Jasen": {"Testi Tapani", "Jasen"},
		"Yksi":               {"Yksi", ""},
	} {
		if first, last := registry.SplitName(name); first != want[0] || last != want[1] {
			t.Errorf("%s: %q %q", name, first, last)
		}
	}
}

// doorFile is an obviously fake member who pays 20 €: 10 € until January,
// 20 € (with the door) from February.
var doorFile = `email ovi@example.invalid
fee     20
date    2025-11-20
id      21
ref     RF71100212
keyID   ` + fakeKey(5) + ` ovi@laptop
--
2025-12-01      -10
2026-01-01      -10
2026-01-05       20   OVI
2026-02-01      -20
2026-03-01      -20
2026-03-02       40   OVI
`

func TestEachFeeClass(t *testing.T) {
	conn := open(t)
	for _, c := range []struct {
		fee     string
		class   registry.FeeClass
		charges []money.Cents
		door    bool
	}{
		{"5", registry.BasicDiscounted, []money.Cents{500}, false},
		{"10", registry.BasicRegular, []money.Cents{1000}, false},
		{"15", registry.DoorDiscounted, []money.Cents{500, 1000}, true},
		{"20", registry.DoorRegular, []money.Cents{1000, 1000}, true},
		{"12", registry.Unclassified, []money.Cents{1200}, false},
		{"0", registry.Unclassified, []money.Cents{0}, false},
	} {
		p := plan(t, conn, strings.Replace(file, "fee     10", "fee     "+c.fee, 1), membership.Active, registry.Overrides{})
		var charges []money.Cents
		for _, fc := range p.FeeCharges {
			charges = append(charges, fc.Amount)
		}
		if p.FeeClass != c.class || !slices.Equal(charges, c.charges) || p.Door != c.door {
			t.Errorf("fee %s: class %s, charges %v, door %v", c.fee, p.FeeClass, charges, p.Door)
		}
		if odd := has(p.Warnings, registry.OddFee); odd != (c.class == registry.Unclassified) {
			t.Errorf("fee %s: odd-fee warning %v", c.fee, odd)
		}
		if byHand := has(p.Notes, registry.DoorByHand); byHand == c.door {
			t.Errorf("fee %s: door-by-hand note %v", c.fee, byHand)
		}
	}
}

func TestAFeeWithTheDoorGrantsDoorAccessFromWhenItWasPaid(t *testing.T) {
	ctx := context.Background()
	conn := open(t)
	p := plan(t, conn, doorFile, membership.Active, registry.Overrides{})
	if len(p.Blockers) > 0 || !p.Door || p.DoorFrom != "2026-02-01" || p.DoorUntil != nil {
		t.Fatalf("door %v from %s until %v, blockers %v", p.Door, p.DoorFrom, p.DoorUntil, codes(p.Blockers))
	}
	out := apply(t, conn, p)
	if !out.Door || out.Balance != 0 {
		t.Errorf("outcome %+v", out)
	}
	var granted string
	var revoked sql.NullString
	if err := conn.QueryRow("SELECT granted_on, revoked_on FROM member_capability WHERE member_id = 21 AND capability = 'door.unlock'").Scan(&granted, &revoked); err != nil {
		t.Fatal(err)
	}
	if granted != "2026-02-01" || revoked.Valid {
		t.Errorf("granted %s, revoked %v", granted, revoked)
	}
	// The fee from now on is the membership and the door as two charges,
	// so the board can end the door on its own.
	rows, err := labdb.New(conn).RecurringChargesOfMember(ctx, 21)
	if err != nil {
		t.Fatal(err)
	}
	var running []string
	for _, r := range rows {
		if r.AmountCents > 0 {
			running = append(running, r.Name+" "+r.AmountCents.String()+" "+string(r.StartsOn))
		}
	}
	if !slices.Equal(running, []string{"Jäsenmaksu 10.00 2026-04-01", "Kulkuoikeus 10.00 2026-04-01"}) {
		t.Errorf("recurring charges %v", running)
	}
	if n := accrue(t, conn, 21, "2026-04-30"); n != 2 {
		t.Errorf("accrual posted %d for April", n)
	}
	if _, b := balance(t, conn, 21); b != -2000 {
		t.Errorf("balance after April %s", b)
	}
}

func TestDoorAccessEndsWithAnEndedMembership(t *testing.T) {
	conn := open(t)
	p := plan(t, conn, doorFile, membership.Former, registry.Overrides{})
	if !p.Door || p.DoorUntil == nil || *p.DoorUntil != "2026-04-01" {
		t.Fatalf("door %v until %v", p.Door, p.DoorUntil)
	}
	apply(t, conn, p)
	var revoked string
	conn.QueryRow("SELECT revoked_on FROM member_capability WHERE member_id = 21").Scan(&revoked)
	if revoked != "2026-04-01" {
		t.Errorf("revoked on %q", revoked)
	}
	// Ended before it started: no door access at all.
	p = plan(t, conn, strings.Replace(doorFile, "id      21", "id      22", 1), membership.Former, registry.Overrides{EndMonth: "2025-12"})
	if p.Door || !has(p.Notes, registry.DoorByHand) {
		t.Errorf("door %v, notes %v", p.Door, codes(p.Notes))
	}
}
