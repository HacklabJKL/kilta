// Package money handles amounts as integer cents. Never a float.
//
// The registry before this one used Python floats for payments and a float
// column for sums. That works until it doesn't, and when it doesn't the symptom
// is a balance that is off by a cent and an evening spent looking for it.
package money

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Cents is an amount in whole cents. Negative means the member owes the lab.
type Cents int64

// Euros is a whole number of euros, for tests and seed data.
func Euros(whole int64) Cents { return Cents(whole * 100) }

var moneyRE = regexp.MustCompile(`^(-?)(\d+)(?:\.(\d{1,2}))?$`)

// Parse reads a decimal amount without going through a float.
//
// It accepts "20", "20.5", "20,50", "-1234.56", with spaces and a leading or
// trailing euro sign. More than two decimals is an error rather than silently
// rounded: a bank statement that suddenly has three decimals is a bug worth
// hearing about.
func Parse(raw string) (Cents, error) {
	cleaned := strings.NewReplacer(" ", "", " ", "", "\t", "", "€", "").Replace(strings.TrimSpace(raw))
	cleaned = strings.Replace(cleaned, ",", ".", 1)
	m := moneyRE.FindStringSubmatch(cleaned)
	if m == nil {
		return 0, fmt.Errorf("cannot parse money: %q", raw)
	}
	whole, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("money out of range: %q", raw)
	}
	frac := 0
	if m[3] != "" {
		frac, _ = strconv.Atoi((m[3] + "0")[:2])
	}
	value := Cents(whole*100 + int64(frac))
	if m[1] == "-" {
		value = -value
	}
	return value, nil
}

// String formats without grouping or currency: -9000 is "-90.00". This is the
// machine format, used in the API and CSV. Pages use i18n.Money.
func (c Cents) String() string {
	sign := ""
	abs := int64(c)
	if abs < 0 {
		sign = "-"
		abs = -abs
	}
	return fmt.Sprintf("%s%d.%02d", sign, abs/100, abs%100)
}
