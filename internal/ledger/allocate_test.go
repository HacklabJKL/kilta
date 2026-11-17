package ledger

import (
	"testing"

	"github.com/HacklabJKL/kilta/internal/money"
)

func charge(entry int64, on string, euros int64) Debt {
	return Debt{EntryID: entry, Date: dateOf(on), Amount: money.Euros(euros)}
}

func invoice(entry, id int64, on string, euros int64) Debt {
	return Debt{EntryID: entry, InvoiceID: id, Date: dateOf(on), Amount: money.Euros(euros)}
}

func payment(entry int64, on string, euros int64) Payment {
	return Payment{EntryID: entry, Date: dateOf(on), Amount: money.Euros(euros)}
}

func TestAMemberReferencePaymentSettlesTheOldestDebtsFirst(t *testing.T) {
	debts := []Debt{
		invoice(3, 7, "2026-01-15", 30), // a course
		charge(1, "2026-01-01", 20),     // January's fee, older still
		charge(2, "2026-02-01", 20),
	}
	a := Allocate(debts, []Payment{payment(10, "2026-02-10", 40)})
	// January's fee (20), then the course (20 of 30). February's fee waits.
	if got := a.OpenOnInvoice(7); got != money.Euros(10) {
		t.Errorf("course still owed %d, want 1000", got)
	}
	if len(a.Open) != 2 || a.Open[1].EntryID != 2 || a.Open[1].Owed != money.Euros(20) {
		t.Errorf("open = %+v", a.Open)
	}
	if a.Unused != 0 {
		t.Errorf("unused = %d", a.Unused)
	}
}

func TestAPaymentOnAnInvoiceGoesToThatInvoice(t *testing.T) {
	debts := []Debt{charge(1, "2026-01-01", 20), invoice(2, 7, "2026-02-01", 30)}
	p := payment(10, "2026-02-05", 35)
	p.InvoiceID = 7
	a := Allocate(debts, []Payment{p})
	// 30 to the invoice it was made on, the 5 left over to the oldest debt.
	if a.OpenOnInvoice(7) != 0 {
		t.Errorf("invoice still owed %d", a.OpenOnInvoice(7))
	}
	if len(a.Open) != 1 || a.Open[0].EntryID != 1 || a.Open[0].Owed != money.Euros(15) {
		t.Errorf("open = %+v", a.Open)
	}
}

func TestCreditLeftOverIsPaidInAdvance(t *testing.T) {
	a := Allocate([]Debt{charge(1, "2026-01-01", 20)}, []Payment{payment(10, "2025-12-20", 50)})
	if len(a.Open) != 0 || a.Unused != money.Euros(30) {
		t.Errorf("open %+v, unused %d", a.Open, a.Unused)
	}
	// The next charge is covered by what was paid in advance.
	a = Allocate([]Debt{charge(1, "2026-01-01", 20), charge(2, "2026-02-01", 20)}, []Payment{payment(10, "2025-12-20", 50)})
	if len(a.Open) != 0 || a.Unused != money.Euros(10) {
		t.Errorf("open %+v, unused %d", a.Open, a.Unused)
	}
}

func TestEverySettlementNamesItsPayment(t *testing.T) {
	debts := []Debt{invoice(1, 5, "2026-01-01", 20), invoice(2, 6, "2026-02-01", 20)}
	a := Allocate(debts, []Payment{payment(10, "2026-01-05", 20), payment(11, "2026-02-05", 20)})
	if len(a.Settled) != 2 || a.Settled[0].Payment != 10 || a.Settled[0].Debt.InvoiceID != 5 ||
		a.Settled[1].Payment != 11 || a.Settled[1].Debt.InvoiceID != 6 {
		t.Errorf("settled = %+v", a.Settled)
	}
}
