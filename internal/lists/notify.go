package lists

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/mailtpl"
	"github.com/mtsonline/tickytally/internal/plugin"
	"github.com/mtsonline/tickytally/internal/push"
)

const reviewTTL = 30 * 24 * time.Hour

// fmtTime writes a time for a mail in the recipient's language and time zone.
func fmtTime(t time.Time, lang, tz string) string {
	return mailtpl.FmtTime(t, lang, tz)
}

// SendReminders sends the due reminders of all lists (called every minute).
// Recipients: everyone with entries, for group lists also the members, and
// those invited by link. Each reminder goes out once:
// the mails and the mark are written in one transaction.
func (s *Service) SendReminders(ctx context.Context) (int, error) {
	sent, err := s.sendPollResults(ctx)
	if err != nil {
		return sent, err
	}
	for {
		n, err := s.sendOneReminder(ctx)
		if err != nil || n < 0 {
			return sent, err
		}
		sent += n
	}
}

// sendOneReminder handles one due reminder; -1 means none is due.
func (s *Service) sendOneReminder(ctx context.Context) (int, error) {
	n := -1
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var id int64
		var minutes int
		var pid, title string
		var closes time.Time
		var minEntries float64
		var visibility, typ string
		err := tx.QueryRow(ctx, `SELECT l.id, m::int, l.public_id, l.title, l.closes_at, coalesce((l.settings->>'per_user_min')::float, 0), l.visibility, l.type
			FROM lists l, jsonb_array_elements_text(l.reminders) m
			WHERE l.deleted_at IS NULL AND NOT l.closed AND l.closes_at > now() AND (l.publish_at IS NULL OR l.publish_at <= now())
			  AND l.closes_at - make_interval(mins => m::int) <= now()
			  AND NOT EXISTS (SELECT 1 FROM list_reminders_sent r WHERE r.list_id=l.id AND r.minutes=m::int)
			ORDER BY l.closes_at LIMIT 1 FOR UPDATE OF l SKIP LOCKED`).Scan(&id, &minutes, &pid, &title, &closes, &minEntries, &visibility, &typ)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		need := int(minEntries)
		if need < 1 {
			need = 1
		}
		def, _, _ := plugin.Type(typ)
		model := def.Model
		if model == "" {
			model = "entries"
		}
		counts := `SELECT user_id, count(*) n FROM entries WHERE list_id=$1 GROUP BY user_id`
		if model != "entries" { // checklists, date finding, polls: own checks, answers or votes
			need = 1
			counts = `SELECT x.user_id, count(*) n FROM (SELECT m.user_id FROM item_marks m JOIN list_items i ON i.id=m.item_id WHERE i.list_id=$1
				UNION ALL SELECT r.user_id FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id=$1) x GROUP BY x.user_id`
		}
		rows, err := tx.Query(ctx, `WITH counts AS (`+counts+`),
			people AS (
			  SELECT user_id FROM counts
			  UNION SELECT ug.user_id FROM user_groups ug JOIN list_groups lg ON lg.group_id=ug.group_id WHERE lg.list_id=$1 AND $2 = 'groups'
			  UNION SELECT user_id FROM list_invitees WHERE list_id=$1)
			SELECT u.email, u.lang, u.time_zone, coalesce(c.n, 0) FROM people p JOIN users u ON u.id=p.user_id LEFT JOIN counts c ON c.user_id=p.user_id
			WHERE u.disabled_at IS NULL ORDER BY u.id`, id, visibility)
		if err != nil {
			return err
		}
		type rcpt struct {
			email, lang, tz string
			n               int
		}
		var to []rcpt
		for rows.Next() {
			var r rcpt
			if err := rows.Scan(&r.email, &r.lang, &r.tz, &r.n); err != nil {
				return err
			}
			to = append(to, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		link := s.BaseURL + "/#/l/" + pid
		for _, r := range to {
			status := map[string]string{"de": "Bis dahin kannst du deine Einträge prüfen und ändern.", "en": "You can check and change your entries until then."}
			if r.n < need {
				status = map[string]string{"de": missingText["de"][model], "en": missingText["en"][model]}
			}
			subj, body, err := mailtpl.Render(ctx, tx, "reminder", r.lang, r.email, map[string]string{
				"title": title, "closes": fmtTime(closes, r.lang, r.tz), "status": status[langOf(r.lang)], "link": link})
			if err != nil {
				return err
			}
			if err := push.Notify(ctx, tx, r.email, subj, body, link, ""); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO list_reminders_sent (list_id, minutes) VALUES ($1,$2)`, id, minutes); err != nil {
			return err
		}
		n = len(to)
		return audit.Log(ctx, tx, 0, "list.reminder", "list", id, nil, map[string]any{"minutes": minutes, "recipients": len(to)})
	})
	return n, err
}

// RequestReview asks people to confirm their entries by link. userID 0
// means everyone with entries. A new request replaces an older one (new
// link, confirmation reset). Returns the number of requests.
func (s *Service) RequestReview(ctx context.Context, p *auth.Principal, pid string, userID int64) (int, error) {
	n := 0
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.load(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		if !l.CanReview {
			return apperr.Forbidden("err.forbidden")
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT u.id, u.email, u.lang, u.time_zone FROM entries e JOIN users u ON u.id=e.user_id
			WHERE e.list_id=$1 AND u.disabled_at IS NULL AND ($2 = 0 OR u.id = $2) ORDER BY u.id`, l.ID, userID)
		if err != nil {
			return err
		}
		type person struct {
			id              int64
			email, lang, tz string
		}
		var people []person
		for rows.Next() {
			var x person
			if err := rows.Scan(&x.id, &x.email, &x.lang, &x.tz); err != nil {
				return err
			}
			people = append(people, x)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(people) == 0 {
			return apperr.BadRequest("err.review_nobody")
		}
		expires := time.Now().Add(reviewTTL)
		for _, x := range people {
			token, hash := auth.NewToken("")
			if _, err := tx.Exec(ctx, `INSERT INTO reviews (list_id, user_id, token_hash, requested_by, expires_at) VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (list_id, user_id) DO UPDATE SET token_hash=excluded.token_hash, requested_by=excluded.requested_by,
				requested_at=now(), expires_at=excluded.expires_at, confirmed_at=NULL`, l.ID, x.id, hash, p.UserID, expires); err != nil {
				return err
			}
			link := s.BaseURL + "/#/review/" + token
			subj, body, err := mailtpl.Render(ctx, tx, "review", x.lang, x.email, map[string]string{
				"title": l.Title, "expires": mailtpl.FmtTime(expires, x.lang, x.tz), "link": link})
			if err != nil {
				return err
			}
			if err := push.Notify(ctx, tx, x.email, subj, body, link, ""); err != nil {
				return err
			}
			n++
		}
		return audit.Log(ctx, tx, p.UserID, "list.review_request", "list", l.ID, nil, map[string]any{"user": userID, "count": n})
	})
	return n, err
}

// ReviewStatus is one review request as the manager sees it.
type ReviewStatus struct {
	UserID      int64      `json:"user_id"`
	Name        string     `json:"name"`
	Email       string     `json:"email"`
	RequestedAt time.Time  `json:"requested_at"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
}

// Reviews lists the review requests of a list (managers and readers).
func (s *Service) Reviews(ctx context.Context, l *List) ([]ReviewStatus, error) {
	if !l.CanRead {
		return nil, nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT u.id, coalesce(nullif(u.name,''), u.email), u.email, r.requested_at, r.confirmed_at
		FROM reviews r JOIN users u ON u.id=r.user_id WHERE r.list_id=$1 ORDER BY u.email`, l.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ReviewStatus])
}

// ReviewView is what the review link shows: the list and the own entries.
type ReviewView struct {
	List        *List      `json:"list"`
	Entries     []Entry    `json:"entries"`
	Name        string     `json:"name"`
	ConfirmedAt *time.Time `json:"confirmed_at"`
}

// review resolves a review link. The link is a capability for exactly one
// person and list: it shows and changes only that person's entries.
func (s *Service) review(ctx context.Context, q db.Querier, token string, lock bool) (int64, *List, *time.Time, error) {
	var listID, uid int64
	var confirmed *time.Time
	err := q.QueryRow(ctx, `SELECT r.list_id, r.user_id, r.confirmed_at FROM reviews r JOIN users u ON u.id=r.user_id
		JOIN lists l ON l.id=r.list_id WHERE r.token_hash=$1 AND r.expires_at > now() AND u.disabled_at IS NULL AND l.deleted_at IS NULL`,
		auth.Hash(token)).Scan(&listID, &uid, &confirmed)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, nil, apperr.NotFound("err.review_invalid")
	}
	if err != nil {
		return 0, nil, nil, err
	}
	sql := `SELECT ` + listCols + ` FROM lists l JOIN users u ON u.id=l.owner_id WHERE l.id=$1`
	if lock {
		sql += ` FOR UPDATE OF l`
	}
	l, err := scanList(q.QueryRow(ctx, sql, listID))
	if err != nil {
		return 0, nil, nil, err
	}
	return uid, l, confirmed, nil
}

// Review returns the review page data for a link.
func (s *Service) Review(ctx context.Context, token string) (*ReviewView, error) {
	uid, l, confirmed, err := s.review(ctx, s.Pool, token, false)
	if err != nil {
		return nil, err
	}
	l.redact()
	rows, err := s.Pool.Query(ctx, `SELECT e.id, e.user_id, u.name, '', e."values", e.created_at, e.updated_at
		FROM entries e JOIN users u ON u.id=e.user_id WHERE e.list_id=$1 AND e.user_id=$2 ORDER BY e.id`, l.ID, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	v := &ReviewView{List: l, Entries: []Entry{}, ConfirmedAt: confirmed}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.UserID, &e.Name, &e.Email, &e.Values, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		e.Mine = true
		for k := range e.Values {
			if !hasCol(l.Columns, k) {
				delete(e.Values, k)
			}
		}
		v.Name = e.Name
		v.Entries = append(v.Entries, e)
	}
	return v, rows.Err()
}

// ReviewUpdate changes an own entry through the review link (also after
// the list closed: the review is the manager's request to correct).
// The confirmation is reset, the person confirms again afterwards.
func (s *Service) ReviewUpdate(ctx context.Context, token string, eid int64, values map[string]any) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		uid, l, _, err := s.review(ctx, tx, token, true)
		if err != nil {
			return err
		}
		var old map[string]any
		err = tx.QueryRow(ctx, `SELECT "values" FROM entries WHERE id=$1 AND list_id=$2 AND user_id=$3`, eid, l.ID, uid).Scan(&old)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.entry_not_found")
		}
		if err != nil {
			return err
		}
		merged, err := mergeValues(l.Columns, old, values)
		if err != nil {
			return err
		}
		if err := writeEntry(ctx, tx, eid, merged); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE reviews SET confirmed_at=NULL WHERE list_id=$1 AND user_id=$2`, l.ID, uid); err != nil {
			return err
		}
		return audit.Log(ctx, tx, uid, "entry.update_review", "entry", eid, old, merged)
	})
}

// ReviewConfirm records "all correct".
func (s *Service) ReviewConfirm(ctx context.Context, token string) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		uid, l, _, err := s.review(ctx, tx, token, true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE reviews SET confirmed_at=now() WHERE list_id=$1 AND user_id=$2`, l.ID, uid); err != nil {
			return err
		}
		return audit.Log(ctx, tx, uid, "list.review_confirm", "list", l.ID, nil, nil)
	})
}

// RemindNow mails everyone who belongs to the list but has not reacted yet
// (managers, at most once per hour): members of the list's groups, people
// with a list role who do not manage it, and those invited by link.
// Not reacted: sign-up lists fewer entries than the minimum (at least one),
// date finding no answer, polls no vote. Returns the number of mails.
func (s *Service) RemindNow(ctx context.Context, p *auth.Principal, pid string) (int, error) {
	n := 0
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.load(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		if !l.CanManage {
			return apperr.Forbidden("err.forbidden")
		}
		def, _, _ := plugin.Type(l.Type)
		model := def.Model
		if model == "" {
			model = "entries"
		}
		if model == "items" {
			return apperr.BadRequest("err.remind_type")
		}
		if l.Closed || l.Expired || !l.Published {
			return apperr.Conflict("err.closed")
		}
		var recent bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_log WHERE action='list.remind_now' AND entity='list' AND entity_id=$1
			AND at > now() - interval '1 hour')`, l.ID).Scan(&recent); err != nil {
			return err
		}
		if recent {
			return apperr.Conflict("err.remind_wait")
		}
		need := 1
		if v, _ := l.Settings["per_user_min"].(float64); int(v) > need && model == "entries" {
			need = int(v)
		}
		reacted := `(SELECT count(*) FROM entries e WHERE e.list_id=$1 AND e.user_id=u.id) >= $3`
		if model != "entries" {
			reacted = `(EXISTS (SELECT 1 FROM item_marks m JOIN list_items i ON i.id=m.item_id WHERE i.list_id=$1 AND m.user_id=u.id)
				OR EXISTS (SELECT 1 FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id=$1 AND r.user_id=u.id)) AND $3 > 0`
		}
		rows, err := tx.Query(ctx, `WITH people AS (
			  SELECT ug.user_id FROM user_groups ug JOIN list_groups lg ON lg.group_id=ug.group_id WHERE lg.list_id=$1 AND $2 = 'groups'
			  UNION SELECT user_id FROM list_invitees WHERE list_id=$1
			  UNION SELECT m.user_id FROM role_members m JOIN roles r ON r.id=m.role_id
			    WHERE m.list_id=$1 AND m.user_id IS NOT NULL AND NOT ('core.list.edit' = ANY(r.perms))
			  UNION SELECT ug.user_id FROM role_members m JOIN roles r ON r.id=m.role_id JOIN user_groups ug ON ug.group_id=m.group_id
			    WHERE m.list_id=$1 AND NOT ('core.list.edit' = ANY(r.perms)))
			SELECT u.email, u.lang, u.time_zone FROM people pp JOIN users u ON u.id=pp.user_id
			WHERE u.disabled_at IS NULL AND u.kind IN ('user','guest') AND u.id <> $4 AND NOT (`+reacted+`) ORDER BY u.id`,
			l.ID, l.Visibility, need, l.OwnerID)
		if err != nil {
			return err
		}
		type rcpt struct{ email, lang, tz string }
		var to []rcpt
		for rows.Next() {
			var r rcpt
			if err := rows.Scan(&r.email, &r.lang, &r.tz); err != nil {
				return err
			}
			to = append(to, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		link := s.BaseURL + "/#/l/" + l.PublicID
		for _, r := range to {
			subj, body, err := remindMail(ctx, tx, r.email, r.lang, r.tz, model, l, link)
			if err != nil {
				return err
			}
			if err := push.Notify(ctx, tx, r.email, subj, body, link, ""); err != nil {
				return err
			}
		}
		n = len(to)
		return audit.Log(ctx, tx, p.UserID, "list.remind_now", "list", l.ID, nil, map[string]any{"recipients": n})
	})
	return n, err
}

// missingText says what a person has not done yet, per model.
var missingText = map[string]map[string]string{
	"de": {"entries": "Du hast dich noch nicht (oder noch nicht oft genug) eingetragen.",
		"dates": "Du hast auf die Terminvorschläge noch nicht geantwortet.", "poll": "Du hast noch nicht abgestimmt.", "survey": "Du hast auf die Umfrage noch nicht geantwortet.",
		"items": "Du hast noch keinen Punkt abgehakt."},
	"en": {"entries": "You have not signed up yet (or not with enough entries).",
		"dates": "You have not answered the proposed dates yet.", "poll": "You have not voted yet.", "survey": "You have not answered the survey yet.",
		"items": "You have not checked any point yet."},
}

func langOf(l string) string {
	if l == "en" {
		return "en"
	}
	return "de"
}

func remindMail(ctx context.Context, q db.Querier, to, lang, tz, model string, l *List, link string) (string, string, error) {
	lang = langOf(lang)
	closes := ""
	if l.ClosesAt != nil {
		closes = map[string]string{"de": "Die Liste schließt am %s.", "en": "The list closes on %s."}[lang]
		closes = fmt.Sprintf(closes, fmtTime(*l.ClosesAt, lang, tz))
	}
	return mailtpl.Render(ctx, q, "remind_now", lang, to, map[string]string{
		"owner": l.OwnerName, "title": l.Title, "status": missingText[lang][model], "closes_line": closes, "link": link})
}

// sendPollResults tells everyone who voted in a poll that it has ended
// (closed by hand or past closes_at), once per poll.
func (s *Service) sendPollResults(ctx context.Context) (int, error) {
	sent := 0
	for {
		n := -1
		err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
			var id int64
			var pid, title string
			err := tx.QueryRow(ctx, `SELECT l.id, l.public_id, l.title FROM lists l
				WHERE l.type IN (SELECT unnest($1::text[])) AND l.deleted_at IS NULL AND l.ended_notified_at IS NULL
				  AND (l.closed OR l.closes_at <= now()) AND (l.publish_at IS NULL OR l.publish_at <= now())
				ORDER BY l.id LIMIT 1 FOR UPDATE OF l SKIP LOCKED`, pollTypes()).Scan(&id, &pid, &title)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			rows, err := tx.Query(ctx, `SELECT u.id, u.email, u.lang FROM users u WHERE u.disabled_at IS NULL AND u.kind IN ('user','guest') AND u.id IN (
				  SELECT m.user_id FROM item_marks m JOIN list_items i ON i.id=m.item_id WHERE i.list_id=$1
				  UNION SELECT r.user_id FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id=$1) -- rankings and points
				ORDER BY u.id`, id)
			if err != nil {
				return err
			}
			type rcpt struct {
				id          int64
				email, lang string
			}
			to, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rcpt, error) {
				var x rcpt
				return x, r.Scan(&x.id, &x.email, &x.lang)
			})
			if err != nil {
				return err
			}
			link := s.BaseURL + "/#/l/" + pid
			for _, r := range to {
				subj, body, err := mailtpl.Render(ctx, tx, "poll_ended", r.lang, r.email, map[string]string{"title": title, "link": link})
				if err != nil {
					return err
				}
				if err := push.Notify(ctx, tx, r.email, subj, body, link, ""); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE lists SET ended_notified_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			n = len(to)
			return audit.Log(ctx, tx, 0, "list.poll_ended", "list", id, nil, map[string]any{"recipients": n})
		})
		if err != nil || n < 0 {
			return sent, err
		}
		sent += n
	}
}

// pollTypes lists the list types with the poll model.
func pollTypes() []string {
	var out []string
	for _, p := range plugin.All() {
		for _, t := range p.Manifest.ListTypes {
			if t.Model == "poll" {
				out = append(out, t.ID)
			}
		}
	}
	return out
}

// notifyAdded tells people that they now belong to a list: the users in
// users and the members of the groups. The caller and inactive accounts
// get nothing. With a closing time, its calendar file goes along.
func (s *Service) notifyAdded(ctx context.Context, tx pgx.Tx, p *auth.Principal, l *List, users, groups []int64) (map[string]bool, error) {
	told := map[string]bool{}
	if len(users) == 0 && len(groups) == 0 {
		return told, nil
	}
	rows, err := tx.Query(ctx, `SELECT u.email, u.lang, u.time_zone FROM users u
		WHERE u.kind='user' AND u.disabled_at IS NULL AND u.id <> $3
		  AND (u.id = ANY($1) OR u.id IN (SELECT user_id FROM user_groups WHERE group_id = ANY($2)))
		ORDER BY u.id`, users, groups, p.UserID)
	if err != nil {
		return nil, err
	}
	type rcpt struct{ email, lang, tz string }
	to, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rcpt, error) {
		var x rcpt
		err := r.Scan(&x.email, &x.lang, &x.tz)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	by := p.Name
	if by == "" {
		by = p.Email
	}
	link := s.BaseURL + "/#/l/" + l.PublicID
	for _, r := range to {
		lang := langOf(r.lang)
		opens, closes := "", ""
		if l.PublishAt != nil && time.Now().Before(*l.PublishAt) {
			opens = map[string]string{"de": "Die Liste ist ab %s offen.", "en": "The list opens on %s."}[lang]
			opens = fmt.Sprintf(opens, fmtTime(*l.PublishAt, lang, r.tz))
		}
		if l.ClosesAt != nil {
			closes = map[string]string{"de": "Die Liste schließt am %s. Die Kalenderdatei ist angehängt.", "en": "The list closes on %s. The calendar file is attached."}[lang]
			closes = fmt.Sprintf(closes, fmtTime(*l.ClosesAt, lang, r.tz))
		}
		subj, body, err := mailtpl.Render(ctx, tx, "list_added", lang, r.email, map[string]string{
			"by": by, "list": l.Title, "opens_line": opens, "closes_line": closes, "link": link})
		if err != nil {
			return nil, err
		}
		if err := push.Notify(ctx, tx, r.email, subj, body, link, s.deadlineICS(l, lang)); err != nil {
			return nil, err
		}
		told[r.email] = true
	}
	return told, nil
}

// notifyClosesChanged tells everyone who belongs to or takes part in a list
// its new closing time, with the calendar file (the same event UID, so
// calendars move the entry). The caller and those in told get nothing.
func (s *Service) notifyClosesChanged(ctx context.Context, tx pgx.Tx, p *auth.Principal, id int64, told map[string]bool) error {
	l, err := scanList(tx.QueryRow(ctx, `SELECT `+listCols+` FROM lists l JOIN users u ON u.id=l.owner_id WHERE l.id=$1`, id))
	if err != nil {
		return err
	}
	if l.ClosesAt == nil || l.Closed || !time.Now().Before(*l.ClosesAt) {
		return nil
	}
	rows, err := tx.Query(ctx, `WITH people AS (
		  SELECT ug.user_id FROM user_groups ug JOIN list_groups lg ON lg.group_id=ug.group_id WHERE lg.list_id=$1 AND $2 = 'groups'
		  UNION SELECT user_id FROM list_invitees WHERE list_id=$1
		  UNION SELECT m.user_id FROM role_members m WHERE m.list_id=$1 AND m.user_id IS NOT NULL
		  UNION SELECT ug.user_id FROM role_members m JOIN user_groups ug ON ug.group_id=m.group_id WHERE m.list_id=$1
		  UNION SELECT user_id FROM entries WHERE list_id=$1 AND user_id IS NOT NULL
		  UNION SELECT m.user_id FROM item_marks m JOIN list_items i ON i.id=m.item_id WHERE i.list_id=$1
		  UNION SELECT r.user_id FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id=$1
		  UNION SELECT owner_id FROM lists WHERE id=$1)
		SELECT u.email, u.lang, u.time_zone FROM people pp JOIN users u ON u.id=pp.user_id
		WHERE u.disabled_at IS NULL AND u.kind IN ('user','guest') AND u.id <> $3 ORDER BY u.id`, l.ID, l.Visibility, p.UserID)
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
		if told[r.email] {
			continue // just told about the list, with the calendar file
		}
		lang := langOf(r.lang)
		subj, body, err := mailtpl.Render(ctx, tx, "closes_changed", lang, r.email, map[string]string{
			"title": l.Title, "closes": fmtTime(*l.ClosesAt, lang, r.tz), "link": link})
		if err != nil {
			return err
		}
		if err := push.Notify(ctx, tx, r.email, subj, body, link, s.deadlineICS(l, lang)); err != nil {
			return err
		}
	}
	return nil
}
