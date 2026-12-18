package lists

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
)

// Calendar builds the personal calendar (subscription link) of p: closing
// times and fixed dates of the lists p belongs to or takes part in, and the
// due dates of points assigned to p. Only lists p may still see count.
func (s *Service) Calendar(ctx context.Context, p *auth.Principal) (string, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+listCols+` FROM lists l JOIN users u ON u.id=l.owner_id
		WHERE l.deleted_at IS NULL AND (l.owner_id=$1
		  OR EXISTS (SELECT 1 FROM list_groups g WHERE g.list_id=l.id AND g.group_id = ANY($2))
		  OR EXISTS (SELECT 1 FROM role_members m WHERE m.list_id=l.id AND (m.user_id=$1 OR m.group_id = ANY($2)))
		  OR EXISTS (SELECT 1 FROM entries e WHERE e.list_id=l.id AND e.user_id=$1)
		  OR EXISTS (SELECT 1 FROM list_invitees i WHERE i.list_id=l.id AND i.user_id=$1)
		  OR EXISTS (SELECT 1 FROM list_items i JOIN item_marks m ON m.item_id=i.id WHERE i.list_id=l.id AND m.user_id=$1)
		  OR EXISTS (SELECT 1 FROM list_items i JOIN item_responses r ON r.item_id=i.id WHERE i.list_id=l.id AND r.user_id=$1)
		  OR EXISTS (SELECT 1 FROM list_items i JOIN item_assignees a ON a.item_id=i.id WHERE i.list_id=l.id AND a.user_id=$1))
		ORDER BY l.id LIMIT 1000`, p.UserID, p.Groups)
	if err != nil {
		return "", err
	}
	var ls []*List
	for rows.Next() {
		l, err := scanList(rows)
		if err != nil {
			rows.Close()
			return "", err
		}
		ls = append(ls, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	acc, err := accessOf(ctx, s.Pool, p, 0)
	if err != nil {
		return "", err
	}
	host := s.icsHost()
	now := time.Now().UTC()
	since := now.Add(-365 * 24 * time.Hour)
	lang := langOf(p.Lang)
	var b strings.Builder
	for _, l := range ls {
		l.setAccess(p, acc[l.ID])
		if l.Invited, err = invited(ctx, s.Pool, p, l.ID); err != nil {
			return "", err
		}
		if !l.canView(p) {
			continue
		}
		if l.ClosesAt != nil && !l.Closed && l.ClosesAt.After(since) {
			prefix := map[string]string{"de": "Schluss: ", "en": "Closes: "}[lang]
			b.WriteString(s.vevent(l, "closes", prefix+l.Title, *l.ClosesAt, nil, false, now, host))
		}
		ev, err := s.chosenEvent(ctx, l, since, now, host)
		if err != nil {
			return "", err
		}
		b.WriteString(ev)
		var id int64
		var title string
		irows, err := s.Pool.Query(ctx, `SELECT i.id, i.title, i.due_at FROM list_items i JOIN item_assignees a ON a.item_id=i.id
			WHERE i.list_id=$1 AND a.user_id=$2 AND i.due_at > $3 ORDER BY i.id`, l.ID, p.UserID, since)
		if err != nil {
			return "", err
		}
		for irows.Next() {
			var due time.Time
			if err := irows.Scan(&id, &title, &due); err != nil {
				irows.Close()
				return "", err
			}
			prefix := map[string]string{"de": "Fällig: ", "en": "Due: "}[lang]
			b.WriteString(s.vevent(l, fmt.Sprintf("due-%d", id), prefix+title+" ("+l.Title+")", due, nil, false, now, host))
		}
		irows.Close()
		if err := irows.Err(); err != nil {
			return "", err
		}
	}
	var site string
	if err := s.Pool.QueryRow(ctx, `SELECT coalesce((SELECT nullif(name, '') FROM branding LIMIT 1), 'Tickytally')`).Scan(&site); err != nil {
		return "", err
	}
	var out strings.Builder
	out.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Tickytally//DE\r\nCALSCALE:GREGORIAN\r\nMETHOD:PUBLISH\r\n")
	out.WriteString(icsText("X-WR-CALNAME", site))
	out.WriteString("REFRESH-INTERVAL;VALUE=DURATION:PT1H\r\nX-PUBLISHED-TTL:PT1H\r\n")
	out.WriteString(b.String())
	out.WriteString("END:VCALENDAR\r\n")
	return out.String(), nil
}

// ListICS is the calendar file of one list for the button "Add to
// calendar": its closing time and its fixed date, if there are any.
func (s *Service) ListICS(ctx context.Context, p *auth.Principal, pid string) (string, error) {
	l, err := s.load(ctx, s.Pool, p, pid, false)
	if err != nil {
		return "", err
	}
	host := s.icsHost()
	now := time.Now().UTC()
	lang := "de"
	if p != nil {
		lang = langOf(p.Lang)
	}
	var b strings.Builder
	if l.ClosesAt != nil {
		prefix := map[string]string{"de": "Schluss: ", "en": "Closes: "}[lang]
		b.WriteString(s.vevent(l, "closes", prefix+l.Title, *l.ClosesAt, nil, false, now, host))
	}
	ev, err := s.chosenEvent(ctx, l, time.Time{}, now, host)
	if err != nil {
		return "", err
	}
	b.WriteString(ev)
	if b.Len() == 0 {
		return "", apperr.NotFound("err.no_dates")
	}
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//Tickytally//DE\r\nCALSCALE:GREGORIAN\r\nMETHOD:PUBLISH\r\n" + b.String() + "END:VCALENDAR\r\n", nil
}

// chosenEvent is the event of the fixed date of a list starting after
// since ("" without a fixed date).
func (s *Service) chosenEvent(ctx context.Context, l *List, since, now time.Time, host string) (string, error) {
	var id int64
	var title string
	var start time.Time
	var end *time.Time
	var allDay bool
	err := s.Pool.QueryRow(ctx, `SELECT id, title, starts_at, ends_at, all_day FROM list_items WHERE list_id=$1 AND chosen AND starts_at > $2`, l.ID, since).
		Scan(&id, &title, &start, &end, &allDay)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	summary := l.Title
	if title != "" {
		summary += " – " + title
	}
	return s.vevent(l, fmt.Sprint(id), summary, start, end, allDay, now, host), nil
}
