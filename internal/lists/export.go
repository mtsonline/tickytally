package lists

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/mailtpl"
	"github.com/mtsonline/tickytally/internal/plugin"
)

// csvCell neutralises spreadsheet formulas (CSV injection, OWASP).
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func cellText(c Column, v any, lang string) string {
	if f, ok := v.(float64); ok && c.Type == "duration" {
		return fmtDuration(int64(f))
	}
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
	case []any: // several options of a select column
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, cellText(c, e, lang))
		}
		return strings.Join(parts, "; ")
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
// Lists with points write the points; a date finding with answers=true
// writes the answers to its extra questions instead.
func (s *Service) ExportCSV(ctx context.Context, p *auth.Principal, pid string, cols []string, meta, answers bool, sep rune, lang string, w io.Writer) (string, error) {
	l, entries, err := s.Entries(ctx, p, pid)
	if err != nil {
		return "", err
	}
	if !l.CanRead {
		return "", apperr.Forbidden("err.forbidden")
	}
	def, _, ok := plugin.Type(l.Type)
	if ok && def.Items() && !(answers && def.Dates()) {
		return l.Title, s.exportItems(ctx, p, l, sep, lang, w)
	}
	// sign-up lists: with a numbered list or a fixed order in the order of the managers;
	// a numbered list also gets the number as its first column
	numbered := false
	if !def.Items() {
		numbered, _ = l.Settings["numbered"].(bool)
		if fixed, _ := l.Settings["sort_fixed"].(bool); numbered || fixed {
			slices.SortStableFunc(entries, func(a, b Entry) int {
				if (a.Waiting > 0) != (b.Waiting > 0) { // the waiting list stays at the end, in its order
					if a.Waiting > 0 {
						return 1
					}
					return -1
				}
				return a.Nr - b.Nr
			})
		}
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
	if numbered {
		head = append(head, nrLabel(lang))
	}
	if meta {
		head = append(head, map[string][]string{"de": {"Name", "E-Mail", "Eingetragen"}, "en": {"Name", "E-mail", "Entered"}}[lang]...)
	}
	for _, c := range use {
		head = append(head, csvCell(c.Label))
	}
	if l.Waiting > 0 { // last, so the other columns keep their places
		head = append(head, map[string]string{"de": "Warteliste", "en": "Waiting list"}[lang])
	}
	if err := cw.Write(head); err != nil {
		return "", err
	}
	for _, e := range entries {
		row := []string{}
		if numbered {
			nr := ""
			if e.Nr > 0 {
				nr = strconv.Itoa(e.Nr)
			}
			row = append(row, nr)
		}
		if meta {
			row = append(row, csvCell(e.Name), csvCell(e.Email), exportTime(e.CreatedAt, p.TimeZone))
		}
		for _, c := range use {
			row = append(row, csvCell(cellText(c, e.Values[c.ID], lang)))
		}
		if l.Waiting > 0 {
			w := ""
			if e.Waiting > 0 {
				w = strconv.Itoa(e.Waiting)
			}
			row = append(row, w)
		}
		if err := cw.Write(row); err != nil {
			return "", err
		}
	}
	cw.Flush()
	return l.Title, cw.Error()
}

// fmtDuration writes seconds as h:mm:ss, which spreadsheets read as a time.
func fmtDuration(sec int64) string {
	return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
}

// bom marks the file as UTF-8 for spreadsheet programs.
const bom = "\xef\xbb\xbf"

// exportItems writes the points of a checklist with their state.
func (s *Service) exportItems(ctx context.Context, p *auth.Principal, l *List, sep rune, lang string, w io.Writer) error {
	v, err := s.itemsView(ctx, s.Pool, p, l)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, bom); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	cw.Comma = sep
	head := map[string][]string{
		"de": {"Punkt", "Beschreibung", "Fällig", "Zugewiesen", "Erledigt", "Abgehakt von", "Kommentare"},
		"en": {"Point", "Description", "Due", "Assigned", "Done", "Checked by", "Comments"},
	}[lang]
	def, _ := itemDef(l)
	if def.ItemAnswers {
		head = append(head, map[string]string{"de": "Antworten", "en": "Answers"}[lang])
	}
	numbered, _ := l.Settings["numbered"].(bool) // the number of each point as the first column
	if numbered {
		head = append([]string{nrLabel(lang)}, head...)
	}
	if err := cw.Write(head); err != nil {
		return err
	}
	who := func(ps []Person, at bool) string {
		out := []string{}
		for _, x := range ps {
			n := x.Name
			if n == "" {
				n = x.Email
			}
			if x.Deleted {
				n = map[string]string{"de": "Gelöschtes Konto", "en": "Deleted account"}[lang]
			}
			if at && x.At != nil {
				n += " (" + exportTime(*x.At, p.TimeZone) + ")"
			}
			out = append(out, n)
		}
		return strings.Join(out, ", ")
	}
	n := 0
	for _, it := range v.Items {
		due := ""
		if it.DueAt != nil {
			due = exportTime(*it.DueAt, p.TimeZone)
		}
		row := []string{csvCell(it.Title), csvCell(it.Description), due, csvCell(who(it.Assignees, false)),
			cellText(Column{}, it.Done, lang), csvCell(who(it.Checkers, true)), strconv.Itoa(len(it.Comments))}
		if def.ItemAnswers {
			row = append(row, csvCell(answersText(l, &it, lang, func(x Person) string { return who([]Person{x}, false) })))
		}
		if numbered { // sections and page breaks of a questionnaire get no number
			nr := ""
			if it.Kind != "section" && it.Kind != "page" {
				n++
				nr = strconv.Itoa(n)
			}
			row = append([]string{nr}, row...)
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// answersText sums up the answers to a question of a questionnaire:
// per answer option the count and, if visible, the names; free answers with
// the name if visible.
func answersText(l *List, it *Item, lang string, name func(Person) string) string {
	builtin := map[string]map[string]string{"de": {"yes": "Ja", "maybe": "Vielleicht", "no": "Nein"}, "en": {"yes": "Yes", "maybe": "Maybe", "no": "No"}}[lang]
	var parts []string
	if valueKind(it.Kind) {
		for _, r := range it.Values {
			if r.Who.Hidden {
				parts = append(parts, r.Value)
			} else {
				parts = append(parts, name(r.Who)+": "+r.Value)
			}
		}
		return strings.Join(parts, "; ")
	}
	if !choiceKind(it.Kind) {
		return ""
	}
	for _, a := range itemAnswers(l, it) {
		label := a.Label
		if label == "" {
			label = builtin[a.ID]
		}
		var who []string
		for _, c := range it.Checkers {
			if slices.Contains(c.Answers, a.ID) {
				who = append(who, name(c))
			}
		}
		part := label + ": " + strconv.Itoa(it.Counts[a.ID])
		if len(who) > 0 {
			part += " (" + strings.Join(who, ", ") + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}

// nrLabel is the heading of the number column of a numbered list.
func nrLabel(lang string) string {
	return map[string]string{"de": "Nr.", "en": "No."}[lang]
}

// exportTime writes a time in the person's chosen zone; without one in UTC.
func exportTime(t time.Time, tz string) string {
	if tz == "" {
		return t.UTC().Format("2006-01-02 15:04 UTC")
	}
	return t.In(mailtpl.Location(tz)).Format("2006-01-02 15:04 MST")
}
