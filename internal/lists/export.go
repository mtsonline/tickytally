package lists

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
)

// csvCell neutralises spreadsheet formulas (CSV injection, OWASP).
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func cellText(v any, lang string) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return map[string]string{"de": "ja", "en": "yes"}[lang]
		}
		return map[string]string{"de": "nein", "en": "no"}[lang]
	case float64:
		s := strconv.FormatFloat(x, 'f', -1, 64)
		if lang == "de" {
			s = strings.Replace(s, ".", ",", 1)
		}
		return s
	default:
		return fmt.Sprint(x)
	}
}

// ExportCSV writes the chosen columns (all when empty) for the list
// managers and readers. meta adds name, e-mail and time of the entry.
func (s *Service) ExportCSV(ctx context.Context, p *auth.Principal, pid string, cols []string, meta bool, sep rune, lang string, w io.Writer) (string, error) {
	l, entries, err := s.Entries(ctx, p, pid)
	if err != nil {
		return "", err
	}
	if !l.CanRead {
		return "", apperr.Forbidden("err.forbidden")
	}
	var use []Column
	if len(cols) == 0 {
		use = l.Columns
	} else {
		for _, id := range cols {
			found := false
			for _, c := range l.Columns {
				if c.ID == id {
					use = append(use, c)
					found = true
				}
			}
			if !found {
				return "", apperr.BadRequest("err.columns")
			}
		}
	}
	if _, err := io.WriteString(w, bom); err != nil { // BOM: spreadsheet programs detect UTF-8
		return "", err
	}
	cw := csv.NewWriter(w)
	cw.Comma = sep
	head := []string{}
	if meta {
		head = append(head, map[string][]string{"de": {"Name", "E-Mail", "Eingetragen"}, "en": {"Name", "E-mail", "Entered"}}[lang]...)
	}
	for _, c := range use {
		head = append(head, csvCell(c.Label))
	}
	if err := cw.Write(head); err != nil {
		return "", err
	}
	for _, e := range entries {
		row := []string{}
		if meta {
			row = append(row, csvCell(e.Name), csvCell(e.Email), e.CreatedAt.UTC().Format("2006-01-02 15:04 UTC"))
		}
		for _, c := range use {
			row = append(row, csvCell(cellText(e.Values[c.ID], lang)))
		}
		if err := cw.Write(row); err != nil {
			return "", err
		}
	}
	cw.Flush()
	return l.Title, cw.Error()
}

// bom marks the file as UTF-8 for spreadsheet programs.
const bom = "\xef\xbb\xbf"
