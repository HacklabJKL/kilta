// Package holvi reads Holvi's accounting journal (Reports → Accounting
// journal, .xlsx): every transaction of a period on the account, with
// Holvi's own bookkeeping category.
//
//	row 1   JOURNAL
//	row 2   association name ............ Date   <when generated>
//	row 3   Business ID  <id> ........... Period <DD/MM/YYYY - DD/MM/YYYY>
//	row 4   Value date | Booking date | Type | Subtype | Category |
//	        Payer / Payee | Description | Additional info | Total
//	row 5…  one transaction each
//
// The journal has no transaction id, so a transaction is recognised by what
// it says: its dates, type, counterparty, texts and amount. Identical rows on
// one day are told apart by their order, which is stable because a journal
// always covers whole days. Holvi's account statement (statement.go) has the
// ids but no categories; the two are about the same transactions, and
// internal/finance pairs them.
package holvi

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/importer/xlsx"
	"github.com/HacklabJKL/kilta/internal/reference"
)

// Format names this kind of file.
const Format = "holvi-journal"

// MaxBytes is far more than a journal needs: a year of a busy lab's account
// is about 60 kB.
const MaxBytes = 8 << 20

// Source marks what came from a Holvi account, through either of its
// exports: the stored transactions and the payments posted for them.
const Source = "holvi"

// What can be wrong with a journal (bank.Problem codes).
const (
	NoBusinessID  = "holvi-no-business-id"
	NoPeriod      = "holvi-no-period"
	NoDate        = "holvi-no-date"        // Row
	BadAmount     = "holvi-bad-amount"     // Row; Text: the cell
	WrongSign     = "holvi-wrong-sign"     // Row; Text: the type
	OutsidePeriod = "holvi-outside-period" // Row; Text: the date
)

var header = []string{"booking date", "category", "total"}

// Detect reports whether data is an accounting journal.
func Detect(data []byte) bool {
	if !xlsx.IsZip(data) {
		return false
	}
	rows, err := xlsx.Read(data)
	return err == nil && headerRow(rows) >= 0
}

func headerRow(rows []xlsx.Row) int {
	for i, r := range rows {
		have := map[string]bool{}
		for _, c := range r {
			have[strings.ToLower(c)] = true
		}
		ok := true
		for _, h := range header {
			ok = ok && have[h]
		}
		if ok {
			return i
		}
	}
	return -1
}

// Parse reads a journal. It fails only when data is not one; what is wrong
// inside is in Problems.
func Parse(data []byte) (bank.Statement, error) {
	rows, err := xlsx.Read(data)
	if err != nil {
		return bank.Statement{}, err
	}
	h := headerRow(rows)
	if h < 0 {
		return bank.Statement{}, fmt.Errorf("not a Holvi accounting journal")
	}
	j := bank.Statement{Source: Source, Categories: true}
	problem := func(p bank.Problem) { j.Problems = append(j.Problems, p) }

	j.BusinessID = labelled(rows[:h], "business id")
	if j.BusinessID == "" {
		problem(bank.Problem{Code: NoBusinessID})
	}
	from, to, _ := strings.Cut(labelled(rows[:h], "period"), " - ")
	f, okF := parseDate(from)
	t, okT := parseDate(to)
	if okF && okT && f <= t {
		j.From, j.To = f, t
	} else {
		problem(bank.Problem{Code: NoPeriod})
	}

	col := map[string]int{}
	for i, c := range rows[h] {
		if c != "" {
			col[strings.ToLower(c)] = i
		}
	}
	get := func(r xlsx.Row, title string) string {
		i, ok := col[title]
		if !ok {
			return ""
		}
		return r.Cell(i)
	}

	seen := map[string]int{}
	for i := h + 1; i < len(rows); i++ {
		r, line := rows[i], i+1
		if r.Empty() {
			continue
		}
		booked, ok := parseDate(get(r, "booking date"))
		if !ok {
			if booked, ok = parseDate(get(r, "value date")); !ok {
				problem(bank.Problem{Code: NoDate, Row: line})
				continue
			}
		}
		amount, err := xlsx.Money(get(r, "total"), false)
		if err != nil {
			problem(bank.Problem{Code: BadAmount, Row: line, Text: get(r, "total")})
			continue
		}
		if amount == 0 {
			continue
		}
		typ := strings.ToLower(get(r, "type"))
		if (typ == "income" && amount < 0) || (typ == "expense" && amount > 0) {
			problem(bank.Problem{Code: WrongSign, Row: line, Text: typ})
		}
		if j.From != "" && (booked < j.From || booked > j.To) {
			problem(bank.Problem{Code: OutsidePeriod, Row: line, Text: string(booked)})
		}
		subtype := get(r, "subtype")
		tx := bank.Transaction{
			Row: line, BookedOn: booked, Kind: subtype, Amount: amount,
			Counterparty: get(r, "payer / payee"), Description: get(r, "description"),
			Message: get(r, "additional info"), Category: cleanCategory(get(r, "category")),
		}
		if v, ok := parseDate(get(r, "value date")); ok {
			tx.ValueDate = &v
		}
		tx.Reference = AsReference(tx.Description)
		valueDate := ""
		if tx.ValueDate != nil {
			valueDate = string(*tx.ValueDate)
		}
		identity := strings.Join([]string{
			string(tx.BookedOn), valueDate, typ, subtype, tx.Counterparty,
			tx.Description, tx.Message, amount.String(),
		}, "\x01")
		seen[identity]++
		sum := sha256.Sum256(fmt.Appendf(nil, "%s\x01%d", identity, seen[identity]))
		tx.ComputedID = hex.EncodeToString(sum[:16])
		j.Transactions = append(j.Transactions, tx)
	}
	return j, nil
}

// labelled is the first filled cell right of a label, in the rows above the
// table, unless that is the next label: the value is missing then.
func labelled(rows []xlsx.Row, label string) string {
	for _, r := range rows {
		for i, c := range r {
			if strings.ToLower(c) != label {
				continue
			}
			for _, v := range r[i+1:] {
				if v != "" {
					if labels[strings.ToLower(v)] {
						return ""
					}
					return v
				}
			}
		}
	}
	return ""
}

var labels = map[string]bool{"business id": true, "period": true, "date": true}

var dmyRE = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{4})$`)

// parseDate reads DD/MM/YYYY.
func parseDate(s string) (date.Date, bool) {
	m := dmyRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return "", false
	}
	day, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(m[2])
	d, err := date.Parse(fmt.Sprintf("%s-%02d-%02d", m[3], month, day))
	return d, err == nil
}

// uncategorised is Holvi's name for no category.
const uncategorised = "luokittelemattomat"

var spaces = regexp.MustCompile(`\s+`)

// cleanCategory takes out soft hyphens and stray spaces, so one category has
// one name.
func cleanCategory(s string) string {
	s = strings.TrimSpace(spaces.ReplaceAllString(strings.ReplaceAll(s, "­", ""), " "))
	if strings.EqualFold(s, uncategorised) {
		return ""
	}
	return s
}

var refRE = regexp.MustCompile(`^(RF\d{2}[0-9A-Z]{1,21}|\d{4,20})$`)

// AsReference is text normalised as a payment reference, if it is shaped
// like one: an RF reference or a Finnish domestic one. "" otherwise.
func AsReference(s string) string {
	compact := strings.ToUpper(spaces.ReplaceAllString(s, ""))
	if !refRE.MatchString(compact) {
		return ""
	}
	return reference.Normalise(compact)
}
