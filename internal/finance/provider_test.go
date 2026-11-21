package finance_test

import (
	"testing"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/finance"
	"github.com/HacklabJKL/kilta/internal/importer"
	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
	"github.com/HacklabJKL/kilta/internal/ledger"
	"github.com/HacklabJKL/kilta/internal/money"
)

func epassiExport(t *testing.T, rows []holvitest.EpassiRow) bank.ProviderStatement {
	t.Helper()
	ps, err := epassi.Parse(holvitest.Epassi(rows, false))
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

// A member is credited what they paid through Epassi, the gross; the
// commission is the lab's cost, and when Epassi pays out, the bank
// statement's row settles what Epassi owed instead of crediting anyone.
func TestAProviderCreditsTheMemberGrossAndItsPayoutSettlesIt(t *testing.T) {
	conn, q := open(t)
	ps := epassiExport(t, []holvitest.EpassiRow{
		{When: "31.12.2024 10:00", Gross: "20", Fee: "1.275", Net: "18.725", ID: "900000001"},
		{When: "13.02.2025 08:30", Gross: "30", Fee: "1.912665", Net: "28.087335", ID: "900000002", OCR: member1},
		{When: "14.02.2025 08:30", Gross: "20", Fee: "1.275", Net: "18.725", ID: "900000003", Code: "ABC123"},
	})
	p, err := finance.PlanProvider(ctx, q, "e.xlsx", epassi.Format, ps, day("2025-01-01"))
	if err != nil || !p.Importable() {
		t.Fatalf("%+v %v", p.Blockers, err)
	}
	if p.InCents != 5000 || p.FeeCents != 191+127 || p.Payments[finance.ToMember].N != 1 || p.Payments[finance.ToSuspense].N != 1 ||
		len(p.Warnings) != 1 || p.Warnings[0].N != 1 {
		t.Errorf("plan %+v", p)
	}
	out, err := finance.ImportProvider(ctx, conn, "e.xlsx", epassi.Format, ps, day("2025-01-01"), "tester", words)
	if err != nil {
		t.Fatal(err)
	}
	if out.Payments.Posted() != 2 {
		t.Errorf("posted %+v", out)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(30) {
		t.Errorf("member credited %s, not the gross", b)
	}
	if fee := accountBalance(t, conn, ledger.ProviderFees); fee != 191+127 {
		t.Errorf("fees %s", fee)
	}
	if owed := accountBalance(t, conn, ledger.ProviderReceivable); owed != 2809+1873 {
		t.Errorf("Epassi owes %s", owed)
	}
	again, err := finance.ImportProvider(ctx, conn, "e.xlsx", epassi.Format, ps, nil, "tester", words)
	if err != nil || again.Payments.Posted() != 0 || again.Payments[finance.AlreadyPosted].N != 2 {
		t.Errorf("again %+v %v", again, err)
	}

	// Epassi pays out the two payments; the importer recognises the payout.
	file, _, err := importer.Read(holvitest.Journal([]holvitest.Row{
		{Booked: "20/02/2025", Type: "income", Payee: "Epassi Finland Oy", Total: "46.82"},
	}, holvitest.Options{}))
	if err != nil || file.Statement == nil || file.Statement.Transactions[0].PayoutOf != epassi.Source {
		t.Fatalf("payout not recognised: %+v %v", file, err)
	}
	pay, err := finance.ImportStatement(ctx, conn, "j.xlsx", holvi.Format, *file.Statement, nil, "tester", words)
	if err != nil || pay.Payments[finance.ToProvider].N != 1 {
		t.Fatalf("%+v %v", pay, err)
	}
	if owed := accountBalance(t, conn, ledger.ProviderReceivable); owed != 0 {
		t.Errorf("Epassi still owes %s", owed)
	}
	if b := balanceOf(t, q, 1); b != money.Euros(30) {
		t.Errorf("the payout credited a member: %s", b)
	}
}
