// Package epassi reads Epassi's export for service providers (statistics,
// .xlsx): the payments members made with their employer's sports and
// culture benefit.
//
//	row 1   Aika | Bruttotilitys | Palvelumaksu … | Tilitetään | Palvelu |
//	        Vahvistuskoodi | Veloituksen id | OCR
//	row 2   a group label (the association's name), no figures
//	row 3…  one payment each
//	last    a totals row: a figure in every money column, and no timestamp
//
// Epassi has a Finnish and a Swedish portal and the export follows the
// portal, so the same columns come with Swedish titles (Datum, Brutto,
// Serviceavgift, Utbetalas, Tjänst, Verifieringskod, Transaktions-ID) and
// comma decimals as text. Rows are skipped on a missing timestamp, never on
// a missing amount: that is what keeps the totals row out.
package epassi

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/xlsx"
)

// Format names this kind of file.
const Format = "epassi"

// MaxBytes is far more than an export needs: a year is a few kilobytes.
const MaxBytes = 4 << 20

// Source marks the payments posted from Epassi; the source id is Epassi's
// own id for the payment (Veloituksen id).
const Source = "epassi"

// Name is Epassi's name as people know it.
const Name = "ePassi"

// What can be wrong with an export (bank.Problem codes).
const (
	NoID        = "epassi-no-id"        // Row
	BadAmount   = "epassi-bad-amount"   // Row; Text: the cell
	NotPositive = "epassi-not-positive" // Row; Text: the cell
	SameIDTwice = "epassi-same-id"      // Row; Text: the id
)

// IsPayout reports whether a bank transaction is Epassi paying the lab what
// members paid through it. Those carry no reference and name Epassi.
func IsPayout(t bank.Transaction) bool {
	return t.Amount > 0 && t.Reference == "" && strings.Contains(strings.ToLower(t.Counterparty), "epassi")
}

// Column titles in both languages. A title matches when it is one of these
// or starts with one and a space: the commission's title goes on to say
// the VAT rate.
var titles = map[string][]string{
	"date":    {"aika", "datum"},
	"gross":   {"bruttotilitys", "brutto"},
	"fee":     {"palvelumaksu", "serviceavgift"},
	"net":     {"tilitetään", "utbetalas"},
	"id":      {"veloituksen id", "transaktions-id", "transaktions id"},
	"code":    {"vahvistuskoodi", "verifieringskod"},
	"ocr":     {"ocr"},
	"service": {"palvelu", "tjänst"},
}

func matches(title string, names []string) bool {
	t := strings.ToLower(strings.TrimSpace(title))
	for _, n := range names {
		if t == n || strings.HasPrefix(t, n+" ") {
			return true
		}
	}
	return false
}

// columns finds the header row and where each column is.
func columns(rows []xlsx.Row) (int, map[string]int) {
	for i, r := range rows {
		col := map[string]int{}
		for j, c := range r {
			for key, names := range titles {
				if _, ok := col[key]; !ok && matches(c, names) {
					col[key] = j
				}
			}
		}
		_, d := col["date"]
		_, g := col["gross"]
		_, id := col["id"]
		if d && g && id {
			return i, col
		}
	}
	return -1, nil
}

// Detect reports whether data is an Epassi export.
func Detect(data []byte) bool {
	if !xlsx.IsZip(data) {
		return false
	}
	rows, err := xlsx.Read(data)
	if err != nil {
		return false
	}
	h, _ := columns(rows)
	return h >= 0
}

// Parse reads an export. It fails only when data is not one; what is wrong
// inside is in Problems.
func Parse(data []byte) (bank.ProviderStatement, error) {
	rows, err := xlsx.Read(data)
	if err != nil {
		return bank.ProviderStatement{}, err
	}
	h, col := columns(rows)
	if h < 0 {
		return bank.ProviderStatement{}, fmt.Errorf("not an Epassi export")
	}
	get := func(r xlsx.Row, key string) string {
		i, ok := col[key]
		if !ok {
			return ""
		}
		return r.Cell(i)
	}
	e := bank.ProviderStatement{Source: Source, Name: Name}
	problem := func(p bank.Problem) { e.Problems = append(e.Problems, p) }
	ids := map[string]bool{}
	for i := h + 1; i < len(rows); i++ {
		r, line := rows[i], i+1
		if r.Empty() {
			continue
		}
		d, ok := parseTimestamp(get(r, "date"))
		if !ok {
			e.Skipped++ // a group label or the totals row
			continue
		}
		id := get(r, "id")
		if id == "" {
			problem(bank.Problem{Code: NoID, Row: line})
			continue
		}
		if ids[id] {
			problem(bank.Problem{Code: SameIDTwice, Row: line, Text: id})
			continue
		}
		ids[id] = true
		gross, err := xlsx.Money(get(r, "gross"), false)
		if err != nil {
			problem(bank.Problem{Code: BadAmount, Row: line, Text: get(r, "gross")})
			continue
		}
		if gross <= 0 {
			problem(bank.Problem{Code: NotPositive, Row: line, Text: get(r, "gross")})
			continue
		}
		// The commission and what is paid out are a percentage of the gross,
		// so finer than a cent. What is paid out is what reaches the bank;
		// the commission is the rest, so the three always add up.
		net := gross
		if raw := get(r, "net"); raw != "" {
			if net, err = xlsx.Money(raw, true); err != nil {
				problem(bank.Problem{Code: BadAmount, Row: line, Text: raw})
				continue
			}
		} else if raw := get(r, "fee"); raw != "" {
			fee, err := xlsx.Money(raw, true)
			if err != nil {
				problem(bank.Problem{Code: BadAmount, Row: line, Text: raw})
				continue
			}
			net = gross - fee
		}
		if net < 0 || net > gross {
			problem(bank.Problem{Code: BadAmount, Row: line, Text: get(r, "net")})
			continue
		}
		message := get(r, "code")
		if service := get(r, "service"); service != "" {
			message = strings.TrimPrefix(message+" · "+service, " · ")
		}
		e.Payments = append(e.Payments, bank.ProviderPayment{
			Row: line, SourceID: id, PaidOn: d, Gross: gross, Fee: gross - net,
			Reference: holvi.AsReference(get(r, "ocr")), Message: message,
		})
	}
	return e, nil
}

var timestampRE = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{4})(?:\s+\d{1,2}:\d{2}(?::\d{2})?)?$`)

// parseTimestamp reads "13.02.2026 08:30" as the day.
func parseTimestamp(s string) (date.Date, bool) {
	m := timestampRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", false
	}
	day, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	d, err := date.Parse(fmt.Sprintf("%s-%02d-%02d", m[3], month, day))
	return d, err == nil
}
