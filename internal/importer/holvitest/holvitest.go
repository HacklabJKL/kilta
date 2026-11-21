// Package holvitest writes fake Holvi accounting journals for tests, the way
// the real ones are written. Never put real exports in tests: they are
// people's names and payments.
package holvitest

import (
	"github.com/HacklabJKL/kilta/internal/importer/xlsx/xlsxtest"
)

// BusinessID is the fake association's Business ID.
const BusinessID = "1234567-8"

// Row is one journal row. Booked is DD/MM/YYYY; Total as Holvi writes it.
type Row struct {
	Booked, Type, Category, Payee, Description, Info, Total string
}

// Options change the journal's header.
type Options struct {
	BusinessID string // BusinessID if empty; "-" to leave it out
	Period     string // "01/12/2024 - 31/12/2025" if empty
}

// Journal is an accounting journal as Holvi writes it: inline strings, no
// shared strings table, amounts as numbers.
func Journal(rows []Row, o Options) []byte {
	id := o.BusinessID
	switch id {
	case "":
		id = BusinessID
	case "-":
		id = ""
	}
	period := o.Period
	if period == "" {
		period = "01/12/2024 - 31/12/2025"
	}
	sheet := [][]any{
		{"JOURNAL"},
		{"Esimerkki ry", "", "", "", "", "", "Date", "", "14/11/2026"},
		{"Business ID", id, "", "", "", "", "Period", "", period},
		{"Value date", "Booking date", "Type", "Subtype", "Category", "Payer / Payee", "Description", "Additional info", "Total"},
	}
	for _, r := range rows {
		sub := "iban_payment"
		if r.Type == "expense" {
			sub = "outboundpayment"
		}
		sheet = append(sheet, []any{r.Booked, r.Booked, r.Type, sub, r.Category, r.Payee, r.Description, r.Info, xlsxtest.Number(r.Total)})
	}
	return xlsxtest.Workbook(xlsxtest.Inline, sheet)
}
