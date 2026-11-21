// Package importer works out which format a file is in, from its content and
// never its name, and reads it into Kilta's own shape (internal/bank).
//
// Each format is an entry in Formats. Supporting another bank's files is a
// new entry: a Detect and a Parse. Nothing that stores or posts what was read
// changes.
package importer

import (
	"bytes"
	"unicode/utf8"

	"github.com/HacklabJKL/kilta/internal/bank"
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
	// Parse reads a file. It fails only when data is not of this format;
	// what is wrong inside goes in the statement's Problems.
	Parse func(data []byte) (bank.Statement, error)
}

// Formats are tried in order; the first that recognises a file has it.
var Formats = []Format{
	{ID: holvi.Format, MaxBytes: holvi.MaxBytes, Detect: holvi.Detect, Parse: holvi.Parse},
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

// Read finds a file's format and reads it. When no format takes it, reason
// says why and the statement is empty. An error means the file looked like a
// format but could not be read as one.
func Read(data []byte) (f Format, st bank.Statement, reason Reason, err error) {
	f, reason, ok := Detect(data)
	if !ok {
		return Format{}, bank.Statement{}, reason, nil
	}
	st, err = f.Parse(data)
	return f, st, "", err
}
