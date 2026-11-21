// Package importer works out which format a file is in, from its content and
// never its name, and reads it into Kilta's own shape (internal/bank): a bank
// statement, or a payment provider's report.
//
// Each format is an entry in Formats. Supporting another bank's files, or
// another benefit provider's, is a new entry: a Detect and a Parse (and for
// a provider, how its payouts look on a bank statement). Nothing that stores
// or posts what was read changes.
package importer

import (
	"bytes"
	"unicode/utf8"

	"github.com/HacklabJKL/kilta/internal/bank"
	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
)

// Format is one kind of file Kilta reads.
type Format struct {
	// ID names the format in the API and on the page.
	ID string
	// Larger files of this format are refused before they are read.
	MaxBytes int
	// Detect reports whether data is a file of this format. It must be
	// cheap and must not mistake another format's files for its own.
	Detect func(data []byte) bool
	// A format has one of these. Each fails only when data is not of this
	// format; what is wrong inside goes in the result's Problems.
	//
	// Parse reads a bank statement.
	Parse func(data []byte) (bank.Statement, error)
	// ParseProvider reads a payment provider's report.
	ParseProvider func(data []byte) (bank.ProviderStatement, error)
	// IsPayout, for a provider, recognises it paying the lab out on a bank
	// statement.
	IsPayout func(bank.Transaction) bool
	// Source is a provider's Source, for marking its payouts.
	Source string
}

// Formats are tried in order; the first that recognises a file has it.
var Formats = []Format{
	{ID: holvi.Format, MaxBytes: holvi.MaxBytes, Detect: holvi.Detect, Parse: holvi.Parse},
	{ID: holvi.StatementFormat, MaxBytes: holvi.MaxBytes, Detect: holvi.DetectStatement, Parse: holvi.ParseStatement},
	{ID: epassi.Format, MaxBytes: epassi.MaxBytes, Detect: epassi.Detect, ParseProvider: epassi.Parse,
		IsPayout: epassi.IsPayout, Source: epassi.Source},
}

// MaxBytes is the largest file any format takes.
func MaxBytes() int {
	n := 0
	for _, f := range Formats {
		n = max(n, f.MaxBytes)
	}
	return n
}

// Reason says why a file was not recognised.
type Reason string

const (
	TooLarge      Reason = "too-large"
	NotText       Reason = "not-text" // binary, and no format of ours
	NotRecognised Reason = "not-recognised"
	Empty         Reason = "empty"
)

// Detect finds a file's format. ok is false when no format takes it, and
// reason says why.
func Detect(data []byte) (f Format, reason Reason, ok bool) {
	switch {
	case len(data) == 0:
		return Format{}, Empty, false
	case len(data) > MaxBytes():
		return Format{}, TooLarge, false
	}
	for _, f := range Formats {
		if f.Detect(data) {
			if len(data) > f.MaxBytes {
				return Format{}, TooLarge, false
			}
			return f, "", true
		}
	}
	if !utf8.Valid(data) || bytes.ContainsRune(data, 0) {
		return Format{}, NotText, false
	}
	return Format{}, NotRecognised, false
}

// File is a file as read: one of Statement and Provider is set.
type File struct {
	Format    string
	Statement *bank.Statement
	Provider  *bank.ProviderStatement
}

// Read finds a file's format and reads it. When no format takes it, reason
// says why and the file is empty. An error means the file looked like a
// format but could not be read as one. A bank statement's provider payouts
// are marked (bank.Transaction.PayoutOf).
func Read(data []byte) (file File, reason Reason, err error) {
	f, reason, ok := Detect(data)
	if !ok {
		return File{}, reason, nil
	}
	file.Format = f.ID
	switch {
	case f.Parse != nil:
		st, err := f.Parse(data)
		if err != nil {
			return file, "", err
		}
		MarkPayouts(&st)
		file.Statement = &st
	default:
		ps, err := f.ParseProvider(data)
		if err != nil {
			return file, "", err
		}
		file.Provider = &ps
	}
	return file, "", nil
}

// MarkPayouts marks the transactions on a statement that a provider of
// ours would recognise as its payout.
func MarkPayouts(st *bank.Statement) {
	for i := range st.Transactions {
		for _, f := range Formats {
			if f.IsPayout != nil && f.IsPayout(st.Transactions[i]) {
				st.Transactions[i].PayoutOf = f.Source
				break
			}
		}
	}
}
