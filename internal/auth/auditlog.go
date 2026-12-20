package auth

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
)

// PermAuditRead lets someone read the change log and the log of sent mails.
// Admins have it always; other roles get it only when an admin adds it.
const PermAuditRead = "core.audit.read"

// AuditPageSize is the number of rows per page of the log views.
const AuditPageSize = 50

// auditExportMax caps one CSV export (the retention period limits the log anyway).
const auditExportMax = 100000

// AuditFilter narrows the change log. Zero values mean: no limit.
type AuditFilter struct {
	From, To time.Time // at >= From, at < To
	Person   int64     // who acted or whose account was changed
	Area     string    // first part of the action, e.g. "list", "user"
	Email    string    // like Person, by mail address (without regard to case)
	List     int64     // entries that belong to this list
	ListText string    // like List, for all lists whose title contains this text
	Page     int       // 1, 2, …
}

// AuditEntry is one row of the change log.
type AuditEntry struct {
	ID          int64           `json:"id"`
	At          time.Time       `json:"at"`
	ActorID     *int64          `json:"actor_id"`
	ActorName   string          `json:"actor_name"`
	ActorEmail  string          `json:"actor_email"`
	Action      string          `json:"action"`
	Entity      string          `json:"entity"`
	EntityID    *int64          `json:"entity_id"`
	ListID      *int64          `json:"list_id"`
	ListTitle   string          `json:"list_title"`
	TargetName  string          `json:"target_name"`  // the account, when the entity is one
	TargetEmail string          `json:"target_email"` //
	Before      json.RawMessage `json:"before"`
	After       json.RawMessage `json:"after"`
}

// AuditPage is one page of the change log.
type AuditPage struct {
	Entries []AuditEntry `json:"entries"`
	More    bool         `json:"more"`
}

func needAuditRead(p *Principal) error {
	if !p.Has(PermAuditRead) {
		return apperr.Forbidden("err.forbidden")
	}
	return nil
}

// validArea: letters and _ only (the first part of an action key).
func validArea(a string) bool {
	if len(a) > 40 {
		return false
	}
	for _, r := range a {
		if (r < 'a' || r > 'z') && r != '_' {
			return false
		}
	}
	return true
}

func (f AuditFilter) where() (string, []any, error) {
	conds, args := []string{"true"}, []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, strings.ReplaceAll(cond, "$?", "$"+strconv.Itoa(len(args))))
	}
	if !f.From.IsZero() {
		add("a.at >= $?", f.From)
	}
	if !f.To.IsZero() {
		add("a.at < $?", f.To)
	}
	if f.Person != 0 {
		add("(a.actor_id = $? OR (a.entity = 'user' AND a.entity_id = $?))", f.Person)
	}
	if f.Email != "" {
		add("(a.actor_id IN (SELECT id FROM users WHERE lower(email) = lower($?)) OR (a.entity = 'user' AND a.entity_id IN (SELECT id FROM users WHERE lower(email) = lower($?))))", f.Email)
	}
	if f.ListText != "" {
		add("a.list_id IN (SELECT id FROM lists WHERE strpos(lower(title), lower($?)) > 0)", f.ListText)
	}
	if f.Area != "" {
		if !validArea(f.Area) {
			return "", nil, apperr.BadRequest("err.audit_filter")
		}
		add("split_part(a.action, '.', 1) = $?", f.Area)
	}
	if f.List != 0 {
		add("a.list_id = $?", f.List)
	}
	return strings.Join(conds, " AND "), args, nil
}

const auditCols = `a.id, a.at, a.actor_id, coalesce(u.name, ''), coalesce(u.email, ''), a.action, a.entity, a.entity_id,
	a.list_id, coalesce(l.title, ''), coalesce(t.name, ''), coalesce(t.email, ''), a.before, a.after
	FROM audit_log a
	LEFT JOIN users u ON u.id = a.actor_id
	LEFT JOIN lists l ON l.id = a.list_id
	LEFT JOIN users t ON a.entity = 'user' AND t.id = a.entity_id`

func scanAudit(rows pgx.CollectableRow) (AuditEntry, error) {
	var e AuditEntry
	var before, after []byte
	err := rows.Scan(&e.ID, &e.At, &e.ActorID, &e.ActorName, &e.ActorEmail, &e.Action, &e.Entity, &e.EntityID,
		&e.ListID, &e.ListTitle, &e.TargetName, &e.TargetEmail, &before, &after)
	if before != nil {
		e.Before = before
	}
	if after != nil {
		e.After = after
	}
	return e, err
}

// filterNote is what the log keeps about a look into the log.
func (f AuditFilter) note() map[string]any {
	m := map[string]any{}
	if !f.From.IsZero() {
		m["from"] = f.From
	}
	if !f.To.IsZero() {
		m["to"] = f.To
	}
	if f.Person != 0 {
		m["person"] = f.Person
	}
	if f.Area != "" {
		m["area"] = f.Area
	}
	if f.List != 0 {
		m["list"] = f.List
	}
	if f.Email != "" {
		m["email"] = f.Email
	}
	if f.ListText != "" {
		m["list_title"] = f.ListText
	}
	return m
}

// AuditLog returns one page of the change log, newest first. Looking at the
// first page is itself logged (who looked, with which filter).
func (s *Service) AuditLog(ctx context.Context, p *Principal, f AuditFilter) (AuditPage, error) {
	if err := needAuditRead(p); err != nil {
		return AuditPage{}, err
	}
	if f.Page < 1 {
		f.Page = 1
	}
	where, args, err := f.where()
	if err != nil {
		return AuditPage{}, err
	}
	page := AuditPage{Entries: []AuditEntry{}}
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if f.Page == 1 {
			if err := audit.LogList(ctx, tx, p.UserID, 0, "audit.view", "audit_log", 0, nil, f.note()); err != nil {
				return err
			}
		}
		args := append(args, AuditPageSize+1, (f.Page-1)*AuditPageSize)
		rows, err := tx.Query(ctx, `SELECT `+auditCols+` WHERE `+where+
			fmt.Sprintf(` ORDER BY a.at DESC, a.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
		if err != nil {
			return err
		}
		l, err := pgx.CollectRows(rows, scanAudit)
		if err != nil {
			return err
		}
		if len(l) > AuditPageSize {
			page.More, l = true, l[:AuditPageSize]
		}
		page.Entries = append(page.Entries, l...)
		return nil
	})
	return page, err
}

// AuditExport writes the whole filtered change log as CSV (newest first,
// at most 100,000 rows). label turns an action key into readable text.
func (s *Service) AuditExport(ctx context.Context, p *Principal, f AuditFilter, sep rune, lang string, label func(string) string, w io.Writer) error {
	if err := needAuditRead(p); err != nil {
		return err
	}
	where, args, err := f.where()
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := audit.LogList(ctx, tx, p.UserID, 0, "audit.export", "audit_log", 0, nil, f.note()); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+auditCols+` WHERE `+where+
			fmt.Sprintf(` ORDER BY a.at DESC, a.id DESC LIMIT %d`, auditExportMax), args...)
		if err != nil {
			return err
		}
		l, err := pgx.CollectRows(rows, scanAudit)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(w, "\ufeff"); err != nil { // BOM: spreadsheet programs detect UTF-8
			return err
		}
		cw := csv.NewWriter(w)
		cw.Comma = sep
		head := map[string][]string{
			"de": {"Zeit (UTC)", "Person", "Mail-Adresse", "Aktion", "Schlüssel", "Objekt", "Objekt-Nr.", "Liste", "Betroffenes Konto", "Vorher", "Nachher"},
			"en": {"Time (UTC)", "Person", "E-mail address", "Action", "Key", "Object", "Object no.", "List", "Account concerned", "Before", "After"},
		}[lang]
		if err := cw.Write(head); err != nil {
			return err
		}
		for _, e := range l {
			id := ""
			if e.EntityID != nil && *e.EntityID != 0 {
				id = strconv.FormatInt(*e.EntityID, 10)
			}
			target := e.TargetName
			if e.TargetEmail != "" {
				target = strings.TrimSpace(target + " <" + e.TargetEmail + ">")
			}
			rec := []string{e.At.UTC().Format(time.RFC3339), e.ActorName, e.ActorEmail, label(e.Action), e.Action, e.Entity, id,
				e.ListTitle, target, string(e.Before), string(e.After)}
			for i := range rec {
				rec[i] = csvCell(rec[i])
			}
			if err := cw.Write(rec); err != nil {
				return err
			}
		}
		cw.Flush()
		return cw.Error()
	})
}

// csvCell neutralises spreadsheet formulas (CSV injection, OWASP).
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// MailLogFilter narrows the log of sent mails.
type MailLogFilter struct {
	From, To time.Time
	Search   string // part of the recipient or the subject
	Page     int
}

// MailLogEntry is one mail: who got it and its subject, never its text.
type MailLogEntry struct {
	ID        int64      `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	SentAt    *time.Time `json:"sent_at"`
	To        string     `json:"to"`
	Subject   string     `json:"subject"`
	Attempts  int        `json:"attempts"`
	Status    string     `json:"status"` // sent | pending | failed
	Error     string     `json:"error"`
}

// MailLogPage is one page of the mail log.
type MailLogPage struct {
	Mails []MailLogEntry `json:"mails"`
	More  bool           `json:"more"`
}

// MailLog returns one page of sent and waiting mails, newest first. A mail
// is failed when it was given up (its text is removed then). Looking at the
// first page is logged.
func (s *Service) MailLog(ctx context.Context, p *Principal, f MailLogFilter) (MailLogPage, error) {
	if err := needAuditRead(p); err != nil {
		return MailLogPage{}, err
	}
	if f.Page < 1 {
		f.Page = 1
	}
	f.Search = strings.TrimSpace(f.Search)
	if len([]rune(f.Search)) > 200 {
		return MailLogPage{}, apperr.BadRequest("err.audit_filter")
	}
	page := MailLogPage{Mails: []MailLogEntry{}}
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if f.Page == 1 {
			note := map[string]any{}
			if !f.From.IsZero() {
				note["from"] = f.From
			}
			if !f.To.IsZero() {
				note["to"] = f.To
			}
			if f.Search != "" {
				note["search"] = f.Search
			}
			if err := audit.LogList(ctx, tx, p.UserID, 0, "mail_log.view", "mail_outbox", 0, nil, note); err != nil {
				return err
			}
		}
		var from, to *time.Time
		if !f.From.IsZero() {
			from = &f.From
		}
		if !f.To.IsZero() {
			to = &f.To
		}
		rows, err := tx.Query(ctx, `SELECT id, created_at, sent_at, to_addr, subject, attempts,
				CASE WHEN sent_at IS NOT NULL THEN 'sent' WHEN body = '' THEN 'failed' ELSE 'pending' END, last_error
			FROM mail_outbox
			WHERE ($1::timestamptz IS NULL OR created_at >= $1) AND ($2::timestamptz IS NULL OR created_at < $2)
			  AND ($3 = '' OR strpos(lower(to_addr), lower($3)) > 0 OR strpos(lower(subject), lower($3)) > 0)
			ORDER BY created_at DESC, id DESC LIMIT $4 OFFSET $5`,
			from, to, f.Search, AuditPageSize+1, (f.Page-1)*AuditPageSize)
		if err != nil {
			return err
		}
		l, err := pgx.CollectRows(rows, pgx.RowToStructByPos[MailLogEntry])
		if err != nil {
			return err
		}
		if len(l) > AuditPageSize {
			page.More, l = true, l[:AuditPageSize]
		}
		page.Mails = append(page.Mails, l...)
		return nil
	})
	return page, err
}
