package lists

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/mailtpl"
	"github.com/mtsonline/tickytally/internal/push"
)

// Answer sets the caller's answer to a proposed date: the id of an answer
// option or "" (remove). Answers are closed once the date is fixed; a promise
// needs a free place.
// With multiple answers, checked adds (true) or removes (false) one answer.
func (s *Service) Answer(ctx context.Context, p *auth.Principal, pid string, id int64, answer string, checked *bool) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, it, err := s.itemFor(ctx, tx, p, pid, id) // the list row is locked: places are counted one after the other
		if err != nil {
			return err
		}
		if def, _ := itemDef(l); !def.Answers() || !choiceKind(it.Kind) {
			return apperr.BadRequest("err.answer")
		}
		opt, ok := findAnswer(itemAnswers(l, it), answer)
		if answer != "" && !ok {
			return apperr.BadRequest("err.answer")
		}
		if !it.MayCheck {
			if l.CanEnter {
				return apperr.Conflict("err.date_fixed")
			}
			return apperr.Forbidden("err.forbidden")
		}
		multiple, _ := l.Settings["multiple_answers"].(bool)
		if def, _ := itemDef(l); def.ItemAnswers { // questionnaire: per question
			multiple = it.Kind == "choices"
		}
		if multiple && answer != "" && checked == nil {
			return apperr.BadRequest("err.answer")
		}
		if multiple && answer != "" && !*checked { // take one answer back
			_, err = tx.Exec(ctx, `DELETE FROM item_marks WHERE item_id=$1 AND user_id=$2 AND answer=$3`, id, p.UserID, answer)
			return err
		}
		if opt.Counts && it.Capacity > 0 && !promisedBy(l, it) {
			promises := []string{}
			for _, a := range itemAnswers(l, it) {
				if a.Counts {
					promises = append(promises, a.ID)
				}
			}
			var taken int
			if err := tx.QueryRow(ctx, `SELECT count(DISTINCT user_id) FROM item_marks WHERE item_id=$1 AND user_id<>$2 AND answer = ANY($3)`,
				id, p.UserID, promises).Scan(&taken); err != nil {
				return err
			}
			if taken >= it.Capacity {
				return apperr.Conflict("err.slot_full")
			}
		}
		if answer == "" || !multiple { // one answer: the new one replaces the old ones
			if _, err := tx.Exec(ctx, `DELETE FROM item_marks WHERE item_id=$1 AND user_id=$2 AND answer<>$3`, id, p.UserID, answer); err != nil {
				return err
			}
		}
		if answer != "" {
			_, err = tx.Exec(ctx, `INSERT INTO item_marks (item_id, user_id, answer) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, id, p.UserID, answer)
		}
		return err
	})
}

// Choose fixes the date (id) or takes the choice back (id 0); managers.
// Everybody who answered gets a mail with a calendar file.
func (s *Service) Choose(ctx context.Context, p *auth.Principal, pid string, id int64) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.manageItems(ctx, tx, p, pid)
		if err != nil {
			return err
		}
		if def, _ := itemDef(l); !def.Dates() {
			return apperr.BadRequest("err.answer")
		}
		if _, err := tx.Exec(ctx, `UPDATE list_items SET chosen=false WHERE list_id=$1 AND chosen`, l.ID); err != nil {
			return err
		}
		if id == 0 {
			return audit.Log(ctx, tx, p.UserID, "date.unchoose", "list", l.ID, nil, nil)
		}
		var title string
		var start time.Time
		var end *time.Time
		var allDay bool
		err = tx.QueryRow(ctx, `UPDATE list_items SET chosen=true WHERE id=$1 AND list_id=$2 RETURNING title, starts_at, ends_at, all_day`, id, l.ID).Scan(&title, &start, &end, &allDay)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, p.UserID, "date.choose", "item", id, nil, map[string]any{"list": l.ID, "starts_at": start}); err != nil {
			return err
		}
		ics := s.eventICS(l, id, title, start, end, allDay)
		rows, err := tx.Query(ctx, `SELECT DISTINCT u.email, u.lang, u.time_zone FROM item_marks m JOIN list_items i ON i.id=m.item_id JOIN users u ON u.id=m.user_id
			WHERE i.list_id=$1 AND u.kind <> 'deleted' AND u.disabled_at IS NULL ORDER BY u.email`, l.ID)
		if err != nil {
			return err
		}
		type rcpt struct{ email, lang, tz string }
		to, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rcpt, error) {
			var x rcpt
			err := r.Scan(&x.email, &x.lang, &x.tz)
			return x, err
		})
		if err != nil {
			return err
		}
		link := s.BaseURL + "/#/l/" + l.PublicID
		for _, r := range to {
			subj, body, err := mailtpl.Render(ctx, tx, "date_fixed", r.lang, r.email, map[string]string{
				"title": l.Title, "when": mailtpl.FmtWhen(start, end, allDay, r.lang, r.tz) + suffix(title), "link": link})
			if err != nil {
				return err
			}
			if err := push.Notify(ctx, tx, r.email, subj, body, link, ics); err != nil {
				return err
			}
		}
		return nil
	})
}

func suffix(title string) string {
	if title == "" {
		return ""
	}
	return " (" + title + ")"
}

// EventICS returns the calendar file of the fixed date of a list.
func (s *Service) EventICS(ctx context.Context, p *auth.Principal, pid string) (string, error) {
	l, err := s.itemList(ctx, s.Pool, p, pid, false)
	if err != nil {
		return "", err
	}
	var id int64
	var title string
	var start time.Time
	var end *time.Time
	var allDay bool
	err = s.Pool.QueryRow(ctx, `SELECT id, title, starts_at, ends_at, all_day FROM list_items WHERE list_id=$1 AND chosen`, l.ID).Scan(&id, &title, &start, &end, &allDay)
	if err == pgx.ErrNoRows {
		return "", apperr.NotFound("err.not_found")
	}
	if err != nil {
		return "", err
	}
	return s.eventICS(l, id, title, start, end, allDay), nil
}

// icsText escapes a TEXT value (RFC 5545 3.3.11) and folds long lines.
func icsText(name, v string) string {
	v = strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", "").Replace(v)
	line := name + ":" + v
	var b strings.Builder
	for len(line) > 74 {
		cut := 74
		for cut > 0 && (line[cut]&0xC0) == 0x80 { // do not split UTF-8 sequences
			cut--
		}
		b.WriteString(line[:cut] + "\r\n ")
		line = line[cut:]
	}
	b.WriteString(line + "\r\n")
	return b.String()
}

func (s *Service) eventICS(l *List, id int64, title string, start time.Time, end *time.Time, allDay bool) string {
	summary := l.Title
	if title != "" {
		summary += " – " + title
	}
	return s.icsEvent(l, fmt.Sprint(id), summary, start, end, allDay)
}

// deadlineICS is the calendar file for the closing time of a list.
func (s *Service) deadlineICS(l *List, lang string) string {
	if l.ClosesAt == nil {
		return ""
	}
	prefix := map[string]string{"de": "Schluss: ", "en": "Closes: "}[langOf(lang)]
	return s.icsEvent(l, "closes", prefix+l.Title, *l.ClosesAt, nil, false)
}

// icsEvent builds a calendar file with one event. The UID stays the same
// for the same list and event, and SEQUENCE grows (minutes since 1970), so calendars replace an
// earlier version instead of adding a second event.
func (s *Service) icsEvent(l *List, key, summary string, start time.Time, end *time.Time, allDay bool) string {
	host := s.icsHost()
	now := time.Now().UTC()
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Tickytally//DE\r\nCALSCALE:GREGORIAN\r\nMETHOD:PUBLISH\r\n")
	b.WriteString(s.vevent(l, key, summary, start, end, allDay, now, host))
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}

// icsHost is the host name of the app, the domain part of event UIDs.
func (s *Service) icsHost() string {
	host := strings.TrimPrefix(strings.TrimPrefix(s.BaseURL, "https://"), "http://")
	host, _, _ = strings.Cut(host, "/")
	return host
}

// vevent is one event; a whole day (allDay, end = last day) uses DATE values with the
// end the day after (exclusive, RFC 5545 3.6.1).
func (s *Service) vevent(l *List, key, summary string, start time.Time, end *time.Time, allDay bool, now time.Time, host string) string {
	const f = "20060102T150405Z"
	var b strings.Builder
	b.WriteString("BEGIN:VEVENT\r\n")
	fmt.Fprintf(&b, "UID:%s-%s@%s\r\nDTSTAMP:%s\r\nSEQUENCE:%d\r\n", l.PublicID, key, host, now.Format(f), now.Unix()/60)
	if allDay {
		last := start
		if end != nil {
			last = *end
		}
		fmt.Fprintf(&b, "DTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\n", start.UTC().Format("20060102"), last.UTC().AddDate(0, 0, 1).Format("20060102"))
	} else {
		fmt.Fprintf(&b, "DTSTART:%s\r\n", start.UTC().Format(f))
		if end != nil {
			fmt.Fprintf(&b, "DTEND:%s\r\n", end.UTC().Format(f))
		}
	}
	b.WriteString(icsText("SUMMARY", summary))
	if l.Description != "" {
		b.WriteString(icsText("DESCRIPTION", l.Description))
	}
	b.WriteString(icsText("URL", s.BaseURL+"/#/l/"+l.PublicID))
	b.WriteString("END:VEVENT\r\n")
	return b.String()
}

// promisedBy: the caller already holds a place on the date (a counting answer).
func promisedBy(l *List, it *Item) bool {
	for _, a := range it.MyAnswers {
		if o, ok := findAnswer(itemAnswers(l, it), a); ok && o.Counts {
			return true
		}
	}
	return false
}
