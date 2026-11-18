// Package xlsxtest writes small workbooks for tests, in each of the ways
// real exports store their text, so no real export ever has to be a fixture.
package xlsxtest

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
)

// Dialect is how a workbook stores its text.
type Dialect int

const (
	Inline Dialect = iota // t="inlineStr" and no sharedStrings.xml, as Holvi writes
	Shared                // a shared strings table, t="s"
	Str                   // t="str" with the text in <v>, as Epassi writes
)

// Number marks a cell to be written as a number rather than as text.
type Number string

// Workbook writes rows into a one-sheet workbook. A cell is a string, or a
// Number; "" leaves the cell out.
func Workbook(d Dialect, rows [][]any) []byte {
	var sheet, sst strings.Builder
	var shared []string
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for i, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, i+1)
		for j, c := range row {
			ref := fmt.Sprintf("%s%d", col(j), i+1)
			switch v := c.(type) {
			case Number:
				fmt.Fprintf(&sheet, `<c r="%s"><v>%s</v></c>`, ref, v)
			case string:
				if v == "" {
					continue
				}
				switch d {
				case Inline:
					fmt.Fprintf(&sheet, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, esc(v))
				case Shared:
					fmt.Fprintf(&sheet, `<c r="%s" t="s"><v>%d</v></c>`, ref, len(shared))
					shared = append(shared, v)
				case Str:
					fmt.Fprintf(&sheet, `<c r="%s" t="str"><v xml:space="preserve">%s </v></c>`, ref, esc(v))
				}
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name, content string) {
		w, _ := zw.Create(name)
		w.Write([]byte(content))
	}
	put("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`)
	put("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"/>`)
	put("xl/worksheets/sheet1.xml", sheet.String())
	if d == Shared {
		sst.WriteString(`<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
		for _, s := range shared {
			fmt.Fprintf(&sst, `<si><t>%s</t></si>`, esc(s))
		}
		sst.WriteString(`</sst>`)
		put("xl/sharedStrings.xml", sst.String())
	}
	zw.Close()
	return buf.Bytes()
}

func col(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

func esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
