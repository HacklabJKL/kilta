// Package reference makes and reads payment references.
//
// Each member has one reference for life. It depends on the member's id and
// nothing else, so it survives fee changes, pauses and rejoining. That matters
// because members put it in a standing order at their bank, and every change
// means asking each of them to edit it.
//
// The algorithm is the one hacklab-jasenrekisteri used, so references members
// already have keep working as long as member ids are kept on import:
//
//	base = member id + 10000
//	num  = base with a Finnish 7-3-1 check digit appended
//	ref  = "RF" + ISO 11649 check digits + num
package reference

import (
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

const base = 10000

// FinnishCheckDigit is the domestic reference check digit (weights 7, 3, 1
// from the right).
func FinnishCheckDigit(n int64) int {
	weights := [3]int{7, 3, 1}
	digits := strconv.FormatInt(n, 10)
	total := 0
	for i := range len(digits) {
		total += weights[i%3] * int(digits[len(digits)-1-i]-'0')
	}
	return (10 - total%10) % 10
}

// rfCheckDigits is 98 - (body + "RF00" mod 97), with R=27 and F=15.
func rfCheckDigits(body string) int {
	n, ok := new(big.Int).SetString(body+"271500", 10)
	if !ok {
		panic(fmt.Sprintf("reference body must be digits, got %q", body))
	}
	return 98 - int(new(big.Int).Mod(n, big.NewInt(97)).Int64())
}

// ForMember is the reference for a member id. Deterministic and stable.
func ForMember(memberID int64) string {
	if memberID < 0 {
		panic(fmt.Sprintf("member id must be non-negative, got %d", memberID))
	}
	b := memberID + base
	body := fmt.Sprintf("%d%d", b, FinnishCheckDigit(b))
	return fmt.Sprintf("RF%02d%s", rfCheckDigits(body), body)
}

// ForInvoice is the reference for an invoice that is paid on its own.
//
// Its body is "1" and the invoice id padded to eight digits, plus the check
// digit: always ten digits. A member reference's body is at most nine digits
// for any member id below 99 990 000, so the two can never be the same
// reference, and a payment's reference always says which kind it is.
func ForInvoice(invoiceID int64) string {
	if invoiceID < 1 || invoiceID >= 100_000_000 {
		panic(fmt.Sprintf("invoice id out of range for a reference: %d", invoiceID))
	}
	b := 100_000_000 + invoiceID
	body := fmt.Sprintf("%d%d", b, FinnishCheckDigit(b))
	return fmt.Sprintf("RF%02d%s", rfCheckDigits(body), body)
}

var (
	whitespace = regexp.MustCompile(`\s+`)
	rfRE       = regexp.MustCompile(`^RF(\d{2})(\d+)$`)
)

// Normalise a reference as it arrives from a bank.
//
// Banks write the same reference half a dozen ways: in groups of five, padded
// with zeros, in lower case. The old registry compared with a substring test,
// which both missed real variants and matched short references inside longer
// unrelated ones. Normalise both sides and compare exactly instead.
func Normalise(raw string) string {
	s := strings.ToUpper(whitespace.ReplaceAllString(raw, ""))
	if strings.HasPrefix(s, "RF") {
		return s // the check digits are part of the value
	}
	s = strings.TrimLeft(s, "0")
	if s == "" {
		return "0"
	}
	return s
}

// Valid reports whether an RF reference has a correct ISO 11649 checksum.
func Valid(raw string) bool {
	m := rfRE.FindStringSubmatch(Normalise(raw))
	if m == nil {
		return false
	}
	check, _ := strconv.Atoi(m[1])
	return rfCheckDigits(m[2]) == check
}

var digitsRE = regexp.MustCompile(`^\d{4,20}$`)

// invoiceBodyRE is the body of every reference ForInvoice can make.
var invoiceBodyRE = regexp.MustCompile(`^1\d{9}$`)

// IsInvoiceRange reports whether a reference is in the form ForInvoice makes,
// for an invoice that exists now or may later. Such a reference must never be
// a member's, or a payment with it could reach the wrong one.
func IsInvoiceRange(raw string) bool {
	m := rfRE.FindStringSubmatch(Normalise(raw))
	return m != nil && invoiceBodyRE.MatchString(m[2])
}

// ValidAny reports whether a reference is either a valid RF reference or a
// valid Finnish domestic one (4 to 20 digits, the last a 7-3-1 check digit),
// such as the pre-SEPA references older registers handed out.
func ValidAny(raw string) bool {
	n := Normalise(raw)
	if strings.HasPrefix(n, "RF") {
		return Valid(n)
	}
	if !digitsRE.MatchString(n) {
		return false
	}
	weights := [3]int{7, 3, 1}
	body, total := n[:len(n)-1], 0
	for i := range len(body) {
		total += weights[i%3] * int(body[len(body)-1-i]-'0')
	}
	return int(n[len(n)-1]-'0') == (10-total%10)%10
}
