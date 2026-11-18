// Package xlsx reads the first sheet of an .xlsx workbook as rows of text,
// enough for the payment exports the Import page takes. It is not a general
// spreadsheet reader: no formulas, no dates as serial numbers, no styles.
//
// Writers differ in how they store text, and a reader that handles only one
// way returns a silently blank sheet for the others:
//
//   - a shared strings table, cells pointing into it (t="s");
//   - every string inline in its cell, with no sharedStrings.xml at all
//     (t="inlineStr", text under <is><t>), as Holvi writes;
//   - a plain string in <v> (t="str"), as Epassi writes.
//
// Numbers are kept as the text the file has, never parsed into a float on
// the way in: Money decides what they mean.
package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Row is one row of cells by column number, from 0. A column the row does
// not have is "".
type Row []string

// Cell is column i of a row, or "" if the row is shorter.
func (r Row) Cell(i int) string {
	if i < 0 || i >= len(r) {
		return ""
	}
	return r[i]
}

// Empty reports whether no cell of the row has anything in it.
func (r Row) Empty() bool {
	for _, c := range r {
		if c != "" {
			return false
		}
	}
	return true
}

// IsZip reports whether data starts like a zip archive, as every .xlsx does.
func IsZip(data []byte) bool { return bytes.HasPrefix(data, []byte("PK\x03\x04")) }

// Limits against a zip that expands into far more than it looks.
const (
	maxPartBytes = 64 << 20
	maxRows      = 100_000
	maxColumns   = 200
)

// ErrNotXLSX means data is not a workbook this package can read.
var ErrNotXLSX = errors.New("not an xlsx workbook")

// Read returns the rows of the workbook's first sheet, in order, with every
// cell trimmed. Rows the sheet skips come back empty, so row numbers match
// the spreadsheet's.
func Read(data []byte) ([]Row, error) {
	if !IsZip(data) {
		return nil, ErrNotXLSX
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotXLSX, err)
	}
	parts := map[string]*zip.File{}
	var sheets []string
	for _, f := range zr.File {
		parts[f.Name] = f
		if sheetRE.MatchString(f.Name) {
			sheets = append(sheets, f.Name)
		}
	}
	if len(sheets) == 0 {
		return nil, fmt.Errorf("%w: no worksheet", ErrNotXLSX)
	}
	sort.Slice(sheets, func(i, j int) bool { return sheetNumber(sheets[i]) < sheetNumber(sheets[j]) })

	var shared []string
	if f, ok := parts["xl/sharedStrings.xml"]; ok {
		b, err := readPart(f)
		if err != nil {
			return nil, err
		}
		if shared, err = readShared(b); err != nil {
			return nil, err
		}
	}
	b, err := readPart(parts[sheets[0]])
	if err != nil {
		return nil, err
	}
	return readSheet(b, shared)
}

var sheetRE = regexp.MustCompile(`^xl/worksheets/sheet(\d+)\.xml$`)

func sheetNumber(name string) int {
	n, _ := strconv.Atoi(sheetRE.FindStringSubmatch(name)[1])
	return n
}

func readPart(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotXLSX, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxPartBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotXLSX, err)
	}
	if len(b) > maxPartBytes {
		return nil, fmt.Errorf("%w: %s is too large", ErrNotXLSX, f.Name)
	}
	return b, nil
}

// text is any element whose text is spread over <t> children, possibly in
// rich-text runs (<r><t>…</t></r>).
type text struct {
	T    []string `xml:"t"`
	Runs []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (t text) String() string {
	var b strings.Builder
	for _, s := range t.T {
		b.WriteString(s)
	}
	for _, r := range t.Runs {
		b.WriteString(r.T)
	}
	return b.String()
}

func readShared(b []byte) ([]string, error) {
	var sst struct {
		SI []text `xml:"si"`
	}
	if err := xml.Unmarshal(b, &sst); err != nil {
		return nil, fmt.Errorf("%w: shared strings: %v", ErrNotXLSX, err)
	}
	out := make([]string, len(sst.SI))
	for i, si := range sst.SI {
		out[i] = si.String()
	}
	return out, nil
}

type cell struct {
	Ref    string `xml:"r,attr"`
	Type   string `xml:"t,attr"`
	Value  string `xml:"v"`
	Inline text   `xml:"is"`
}

func readSheet(b []byte, shared []string) ([]Row, error) {
	var ws struct {
		Rows []struct {
			N     int    `xml:"r,attr"`
			Cells []cell `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(b, &ws); err != nil {
		return nil, fmt.Errorf("%w: worksheet: %v", ErrNotXLSX, err)
	}
	var rows []Row
	for _, r := range ws.Rows {
		n := r.N
		if n == 0 { // a row without its number follows the one before
			n = len(rows) + 1
		}
		if n > maxRows || n <= len(rows) {
			return nil, fmt.Errorf("%w: row %d out of order or too far", ErrNotXLSX, n)
		}
		for len(rows) < n-1 {
			rows = append(rows, nil)
		}
		var row Row
		for i, c := range r.Cells {
			col := i
			if c.Ref != "" {
				var err error
				if col, err = column(c.Ref); err != nil {
					return nil, err
				}
			}
			if col >= maxColumns {
				return nil, fmt.Errorf("%w: too many columns", ErrNotXLSX)
			}
			for len(row) <= col {
				row = append(row, "")
			}
			var v string
			switch c.Type {
			case "s":
				i, err := strconv.Atoi(strings.TrimSpace(c.Value))
				if err != nil || i < 0 || i >= len(shared) {
					return nil, fmt.Errorf("%w: cell %s points at no shared string", ErrNotXLSX, c.Ref)
				}
				v = shared[i]
			case "inlineStr":
				v = c.Inline.String()
			default: // n, str, b, e: the text in <v> as it is
				v = c.Value
			}
			row[col] = strings.TrimSpace(decodeCharRefs(v))
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// column is the 0-based column of a cell reference like "AB12".
func column(ref string) (int, error) {
	n := 0
	i := 0
	for ; i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z'; i++ {
		n = n*26 + int(ref[i]-'A'+1)
		if n > maxColumns {
			return 0, fmt.Errorf("%w: column of %s too far", ErrNotXLSX, ref)
		}
	}
	if i == 0 {
		return 0, fmt.Errorf("%w: bad cell reference %q", ErrNotXLSX, ref)
	}
	return n - 1, nil
}

var charRefRE = regexp.MustCompile(`&#(?:[xX]([0-9a-fA-F]{1,6})|([0-9]{1,7}));`)

// decodeCharRefs undoes numeric character references left in the text after
// XML decoding: Holvi escapes them twice, so its cells say "&#228;" for "ä".
func decodeCharRefs(s string) string {
	if !strings.Contains(s, "&#") {
		return s
	}
	return charRefRE.ReplaceAllStringFunc(s, func(m string) string {
		sub := charRefRE.FindStringSubmatch(m)
		var code int64
		if sub[1] != "" {
			code, _ = strconv.ParseInt(sub[1], 16, 32)
		} else {
			code, _ = strconv.ParseInt(sub[2], 10, 32)
		}
		if code <= 0 || code > 0x10FFFF {
			return m
		}
		return string(rune(code))
	})
}
