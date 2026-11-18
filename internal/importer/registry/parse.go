// Package registry imports members from hacklab-jasenrekisteri, the plain
// text registry Kilta replaces at Hacklab Jyväskylä.
//
// One file per member, named after them (Lastname_Firstnames, or however it
// happens to be spelled): header lines, a "--" line, then the member's ledger.
//
//	email      someone@example.invalid
//	fee        20,15 2024-05-05
//	date       2019-03-01
//	id         7
//	ref        RF27100078
//	keyID      ssh-ed25519 AAAA… someone@laptop
//	--
//	2019-04-01       -20
//	2019-04-11        20   SOMEONE ELSE
//	# a comment
//
// Importing is three steps, each of them its own function:
//
//	Parse  reads a file. Pure; problems are collected, never thrown.
//	Plan   says exactly what importing the file would write, what stops it
//	       and what a person should look at first. Reads the database.
//	Apply  writes a plan in one transaction, checks the result against the
//	       file (same number of entries, same balance to the cent) and rolls
//	       the member back if it differs.
//
// The rules it keeps are listed on Plan and Apply.
package registry

import (
	"bytes"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/HacklabJKL/kilta/internal/date"
	"github.com/HacklabJKL/kilta/internal/money"
)

// Kind is this kind of file's name on the Import page.
const Kind = "registry-member"

// MaxBytes is more than any member file needs: the largest real one is a few
// kilobytes, after years of monthly lines.
const MaxBytes = 64 * 1024

// Fee is one fee from the file's fee line and the day it stops applying.
//
// This is the registry's own convention: in "20,15 2024-05-05" the 15 applies
// until 2024-05-05 and the 20 after it. The date is an expiry, not an
// effective-from. A fee without a date applies from now on, which the
// registry writes as today's date.
type Fee struct {
	Amount money.Cents
	Until  date.Date
	// Written with a date. One without is dated the day the file is read,
	// so it always comes after every dated fee that has not yet expired.
	Dated bool
}

// Line is one line of the member's ledger: positive is money paid, negative
// money owed.
type Line struct {
	Date   date.Date
	Amount money.Cents
	// Everything after the amount, often the payer's name as the bank had it.
	Note string
}

// File is a parsed member file.
type File struct {
	Name     string // the file's name, which is the member's name
	ID       int64  // zero if the file has none
	Ref      string
	Nick     string
	Email    string
	JoinedOn *date.Date
	Fees     []Fee // sorted by Until
	// SSH public keys, or what the file has on its keyID lines.
	Keys    []string
	KeyName string
	Lang    string
	Town    string
	Lines   []Line // sorted by date, same-day lines in file order
	// Header lines that are not recognised, kept so nothing is dropped
	// without a word.
	Unknown []string
	// Problems found while reading. Each one stops the import.
	Problems []Issue
}

// Balance is the sum of the file's ledger. Negative means the member owes.
func (f File) Balance() money.Cents {
	var b money.Cents
	for _, l := range f.Lines {
		b += l.Amount
	}
	return b
}

// memberKeys are the header keys that only a member file has.
var memberKeys = regexp.MustCompile(`(?m)^(id|date|fee|ref|email|nick|lang|town|city|tel|birthyear|keyID|keyname)[ \t]`)

var separator = regexp.MustCompile(`(?m)^--[ \t]*\r?$`)

// Detect reports whether data is a member file: UTF-8 text with the header
// keys only a member file has, and the "--" line before its ledger. The
// file's name plays no part.
func Detect(data []byte) bool {
	return utf8.Valid(data) && !bytes.ContainsRune(data, 0) &&
		separator.Match(data) && memberKeys.Match(data)
}

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func parseDate(s string) (date.Date, bool) {
	if !isoDate.MatchString(s) {
		return "", false
	}
	d, err := date.Parse(s)
	return d, err == nil
}

// ParseFees reads the fee line as the registry's read_fees() did:
// comma-separated, each "AMOUNT" or "AMOUNT YYYY-MM-DD", sorted by date. A
// bare amount applies from now on, which the registry gives today's date.
func ParseFees(value string, today date.Date) ([]Fee, bool) {
	var fees []Fee
	for field := range strings.SplitSeq(value, ",") {
		parts := strings.Fields(field)
		if len(parts) == 0 {
			continue
		}
		euros, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return nil, false
		}
		until, dated := today, len(parts) > 1
		if dated {
			d, ok := parseDate(parts[1])
			if !ok {
				return nil, false
			}
			until = d
		}
		fees = append(fees, Fee{Amount: money.Euros(euros), Until: until, Dated: dated})
	}
	slices.SortStableFunc(fees, func(a, b Fee) int { return strings.Compare(string(a.Until), string(b.Until)) })
	return fees, len(fees) > 0
}

// FeeOn is the fee in force on a day, as the registry's get_fee_for_date():
// the first fee that has not expired by then, or past every expiry the last
// one.
func FeeOn(fees []Fee, d date.Date) (money.Cents, bool) {
	if len(fees) == 0 {
		return 0, false
	}
	for _, f := range fees {
		if d < f.Until {
			return f.Amount, true
		}
	}
	return fees[len(fees)-1].Amount, true
}

// Parse reads a member file. today is what a fee without a date is dated,
// as the registry did.
func Parse(name string, data []byte, today date.Date) File {
	f := File{Name: name}
	problem := func(code IssueCode, text string) {
		f.Problems = append(f.Problems, Issue{Code: code, Text: clip(text, 60)})
	}
	if !utf8.Valid(data) {
		problem(NotUTF8, "")
		return f
	}

	inLedger := false
	for raw := range strings.Lines(string(data)) {
		line := strings.TrimSpace(raw)
		if !inLedger {
			if line == "--" {
				inLedger = true
				continue
			}
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, value := line, ""
			if i := strings.IndexAny(line, " \t"); i >= 0 {
				key, value = line[:i], strings.TrimSpace(line[i:])
			}
			if value == "" {
				// Written by the registry for a field it has no value for.
				continue
			}
			switch key {
			case "email":
				f.Email = value
			case "nick":
				f.Nick = value
			case "date":
				if d, ok := parseDate(value); ok {
					f.JoinedOn = &d
				} else {
					problem(BadJoinDate, value)
				}
			case "fee":
				fees, ok := ParseFees(value, today)
				if !ok {
					problem(BadFee, value)
				}
				f.Fees = fees
			case "ref":
				f.Ref = value
			case "id":
				id, err := strconv.ParseInt(value, 10, 64)
				if err != nil || id <= 0 {
					problem(BadID, value)
				} else {
					f.ID = id
				}
			case "keyID":
				// "keyID 0" is how the registry writes that there is none.
				if value != "0" {
					f.Keys = append(f.Keys, value)
				}
			case "keyname":
				f.KeyName = value
			case "lang":
				f.Lang = value
			case "town", "city":
				f.Town = value
			case "tel", "birthyear":
				// Not imported: personal data Kilta has no use for yet.
			default:
				f.Unknown = append(f.Unknown, line)
			}
			continue
		}

		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			problem(BadLedgerLine, line)
			continue
		}
		d, ok := parseDate(fields[0])
		if !ok {
			problem(BadLedgerLine, line)
			continue
		}
		// The registry only ever wrote whole euros. Anything else was typed
		// by hand and is refused rather than rounded.
		euros, err := strconv.ParseInt(strings.TrimPrefix(fields[1], "+"), 10, 64)
		if err != nil {
			problem(NotWholeEuros, line)
			continue
		}
		if euros == 0 {
			problem(ZeroAmount, line)
			continue
		}
		f.Lines = append(f.Lines, Line{
			Date: d, Amount: money.Euros(euros),
			// Everything after the second field. Not a search for the
			// amount's text: "-10" also occurs in the date "2021-10-01".
			Note: strings.Join(fields[2:], " "),
		})
	}
	if !inLedger {
		problem(NoSeparator, "")
	}
	slices.SortStableFunc(f.Lines, func(a, b Line) int { return strings.Compare(string(a.Date), string(b.Date)) })
	return f
}

// SplitName guesses first and last names from a file name: the last word is
// the last name. The review page lets a person correct it.
func SplitName(fileName string) (first, last string) {
	words := strings.Fields(strings.ReplaceAll(fileName, "_", " "))
	switch len(words) {
	case 0:
		return "", ""
	case 1:
		return words[0], ""
	}
	return strings.Join(words[:len(words)-1], " "), words[len(words)-1]
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}
