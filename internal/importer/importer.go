// Package importer works out what kind of file someone dropped on the Import
// page, from its content and never its name.
//
// Each kind is an entry in Kinds. Adding one (Holvi's accounting journal,
// Epassi's export) is a new entry here and a section of its own on the page;
// nothing else changes.
package importer

import (
	"bytes"
	"unicode/utf8"

	"github.com/HacklabJKL/kilta/internal/importer/epassi"
	"github.com/HacklabJKL/kilta/internal/importer/holvi"
	"github.com/HacklabJKL/kilta/internal/importer/registry"
)

// Kind is one kind of file the Import page takes.
type Kind struct {
	// Names the kind on the page and in forms.
	ID string
	// Larger files of this kind are refused before they are read.
	MaxBytes int
	// Detect reports whether data is a file of this kind.
	Detect func(data []byte) bool
}

// Kinds are tried in order; the first that recognises a file has it.
var Kinds = []Kind{
	{ID: registry.Kind, MaxBytes: registry.MaxBytes, Detect: registry.Detect},
	{ID: holvi.Kind, MaxBytes: holvi.MaxBytes, Detect: holvi.Detect},
	{ID: epassi.Kind, MaxBytes: epassi.MaxBytes, Detect: epassi.Detect},
}

// MaxBytes is the largest file any kind takes.
func MaxBytes() int {
	n := 0
	for _, k := range Kinds {
		n = max(n, k.MaxBytes)
	}
	return n
}

// Why a file was not recognised.
type Reason string

const (
	TooLarge      Reason = "too-large"
	NotText       Reason = "not-text" // binary, and no kind of ours
	NotRecognised Reason = "not-recognised"
	Empty         Reason = "empty"
)

// Detect finds the kind of a file. ok is false when no kind takes it, and
// reason says why.
func Detect(data []byte) (k Kind, reason Reason, ok bool) {
	switch {
	case len(data) == 0:
		return Kind{}, Empty, false
	case len(data) > MaxBytes():
		return Kind{}, TooLarge, false
	}
	for _, k := range Kinds {
		if k.Detect(data) {
			if len(data) > k.MaxBytes {
				return Kind{}, TooLarge, false
			}
			return k, "", true
		}
	}
	if !utf8.Valid(data) || bytes.ContainsRune(data, 0) {
		return Kind{}, NotText, false
	}
	return Kind{}, NotRecognised, false
}
