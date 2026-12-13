package holvi_test

import (
	"testing"

	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/holvitest"
)

var statementRows = []holvitest.StatementRow{
	{Booked: "2 Jan 2025", Amount: "20", Counterparty: "TESTI JÄSEN", Description: "Payment received from TESTI JÄSEN", Reference: "RF18 5390 0754 7034", FilingID: "F7C6296082907E42D49AC6793452C22A"},
	{Booked: "3 Jan 2025", Value: "2 Jan 2025", Amount: "10", Counterparty: "TOINEN", Description: "Payment received from TOINEN", Message: "RF18539007547034", FilingID: "bb95e9a3a7d807f5dfa3c5ee08bba4d0"},
	{Booked: "1 Sept 2025", Value: "31 Aug 2025", Amount: "-18.83", Counterparty: "Holvi Payment Services", Description: "Payment sent to Holvi Payment Services", Reference: "RF136E51MXZ98N", FilingID: "eafe9a79f05c9a9b64bc4a201d66dbe2"},
}

func TestAStatementIsReadWithHolvisIDs(t *testing.T) {
	data := holvitest.Statement(statementRows, holvitest.StatementOptions{})
	if !holvi.DetectStatement(data) || holvi.Detect(data) {
		t.Fatal("not told apart from a journal")
	}
	if holvi.DetectStatement(holvitest.Journal(nil, holvitest.Options{})) {
		t.Fatal("a journal taken for a statement")
	}
	st, err := holvi.ParseStatement(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Problems) != 0 || st.IBAN != holvitest.IBAN || st.Categories || st.From != "" || len(st.Transactions) != 3 {
		t.Fatalf("%+v", st)
	}
	first, second, third := st.Transactions[0], st.Transactions[1], st.Transactions[2]
	if first.BankID != "f7c6296082907e42d49ac6793452c22a" || first.ComputedID != "" || first.BookedOn != "2025-01-02" ||
		first.Amount != 2000 || first.Reference != "RF18539007547034" || first.Counterparty != "TESTI JÄSEN" {
		t.Errorf("first %+v", first)
	}
	// A reference in the message is still the reference.
	if second.Reference != "RF18539007547034" || second.ValueDate == nil || *second.ValueDate != "2025-01-02" || second.BookedOn != "2025-01-03" {
		t.Errorf("second %+v", second)
	}
	if third.Amount != -1883 || third.BookedOn != "2025-09-01" || *third.ValueDate != "2025-08-31" {
		t.Errorf("third %+v", third)
	}
}

func TestAStatementThatDoesNotAddUpIsRefused(t *testing.T) {
	short := holvitest.Statement(statementRows, holvitest.StatementOptions{CreditsVolume: "50", CreditsCount: "3"})
	st, _ := holvi.ParseStatement(short)
	if len(st.Problems) != 1 || st.Problems[0].Code != holvi.TotalsDiffer {
		t.Errorf("cut short: %+v", st.Problems)
	}

	bad := append([]holvitest.StatementRow(nil), statementRows...)
	bad = append(bad,
		holvitest.StatementRow{Booked: "5 Jan 2025", Amount: "5", Currency: "SEK", FilingID: "a1"},
		holvitest.StatementRow{Booked: "5 Jan 2025", Amount: "5", FilingID: bad[0].FilingID},
		holvitest.StatementRow{Booked: "5 Jan 2025", Amount: "5"},
	)
	st, _ = holvi.ParseStatement(holvitest.Statement(bad, holvitest.StatementOptions{IBAN: "-", CreditsVolume: "30", CreditsCount: "2"}))
	var codes []string
	for _, p := range st.Problems {
		codes = append(codes, p.Code)
	}
	want := []string{holvi.NoIBAN, holvi.OtherMoney, holvi.SameIDTwice, holvi.NoFilingID}
	if len(codes) != len(want) {
		t.Fatalf("problems %v", codes)
	}
	for i := range want {
		if codes[i] != want[i] {
			t.Errorf("problems %v, want %v", codes, want)
		}
	}
}
