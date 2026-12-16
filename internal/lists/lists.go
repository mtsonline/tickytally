// Package lists is the generic list engine: lists with columns, visibility
// and entries. List types (plugins) add their rules via plugin.ListType.
package lists

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/plugin"
)

const (
	maxColumns   = 30
	maxOptions   = 50
	maxText      = 1000
	maxEntries   = 10000
	maxReminders = 3
	maxRoles     = 100
)

type Column struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text number email date checkbox select
	Required bool     `json:"required"`
	Options  []string `json:"options,omitempty"`
}

type List struct {
	ID            int64          `json:"-"`
	PublicID      string         `json:"id"`
	Type          string         `json:"type"`
	OwnerID       int64          `json:"-"`
	OwnerName     string         `json:"owner"`
	Title         string         `json:"title"`
	Description   string         `json:"description"`
	Columns       []Column       `json:"columns"`
	Settings      map[string]any `json:"settings"`
	Visibility    string         `json:"visibility"`
	GroupIDs      []int64        `json:"group_ids"`
	AllowGuests   bool           `json:"allow_guests"`
	EntriesPublic bool           `json:"entries_public"`
	Closed        bool           `json:"closed"`
	PublishAt     *time.Time     `json:"publish_at"`
	ClosesAt      *time.Time     `json:"closes_at"`
	Reminders     []int          `json:"reminders"`
	Roles         []Role         `json:"roles"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	// for the caller
	Expired    bool   `json:"expired"`   // closes_at has passed
	Published  bool   `json:"published"` // publish_at has passed (or is not set)
	Review     Review `json:"review"`
	Role       string `json:"role"`       // owner, manage, read or empty (own role, without admin rights)
	CanManage  bool   `json:"can_manage"` // change the list and all entries
	CanRead    bool   `json:"can_read"`   // see all entries with e-mail, export
	CanDelete  bool   `json:"can_delete"` // delete the list and change its roles (owner, admin)
	CanEnter   bool   `json:"can_enter"`
	EntryCount int    `json:"entry_count"`
	MyEntries  int    `json:"my_entries"`
	deleted    bool
}

// Input is what the creator sends to create or change a list.
type Input struct {
	Type          string         `json:"type"`
	Title         string         `json:"title"`
	Description   string         `json:"description"`
	Columns       []Column       `json:"columns"`
	Settings      map[string]any `json:"settings"`
	Visibility    string         `json:"visibility"`
	GroupIDs      []int64        `json:"group_ids"`
	AllowGuests   bool           `json:"allow_guests"`
	EntriesPublic bool           `json:"entries_public"`
	Closed        bool           `json:"closed"`
	PublishAt     *time.Time     `json:"publish_at"`
	ClosesAt      *time.Time     `json:"closes_at"`
	Reminders     []int          `json:"reminders"` // minutes before closes_at
	Roles         []Role         `json:"roles"`     // nil when changing: keep the roles
}

// Role gives the members of a group a role in one list.
type Role struct {
	GroupID int64  `json:"group_id"`
	Role    string `json:"role"` // manage | read
}

// Review counts the review requests of a list and their confirmations.
type Review struct {
	Requested int `json:"requested"`
	Confirmed int `json:"confirmed"`
}

// Done reports a list whose requested reviews are all confirmed.
func (r Review) Done() bool { return r.Requested > 0 && r.Confirmed == r.Requested }

type Entry struct {
	ID        int64          `json:"id"`
	UserID    int64          `json:"-"`
	Name      string         `json:"name,omitempty"`  // only for those who may see it
	Email     string         `json:"email,omitempty"` // only for the list manager
	Values    map[string]any `json:"values"`
	Mine      bool           `json:"mine"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// Service is the list engine. BaseURL is the public address for links in mails.
type Service struct {
	Pool    *pgxpool.Pool
	BaseURL string
}

func publicID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func newColumnID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "c" + base64.RawURLEncoding.EncodeToString(b)
}

// clean checks an input; old are the columns before a change (ids stay).
func clean(in *Input, def plugin.ListTypeDef, old []Column) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	if in.Title == "" || len([]rune(in.Title)) > 200 {
		return apperr.BadRequest("err.title")
	}
	if len([]rune(in.Description)) > 5000 {
		return apperr.BadRequest("err.description")
	}
	if len(in.Columns) == 0 || len(in.Columns) > maxColumns {
		return apperr.BadRequest("err.columns")
	}
	known := map[string]bool{}
	for _, c := range old {
		known[c.ID] = true
	}
	seen := map[string]bool{}
	for i := range in.Columns {
		c := &in.Columns[i]
		c.Label = strings.TrimSpace(c.Label)
		if c.Label == "" || len([]rune(c.Label)) > 100 {
			return apperr.BadRequest("err.column_label")
		}
		switch c.Type {
		case "text", "number", "email", "date", "checkbox":
			c.Options = nil
		case "select":
			if len(c.Options) == 0 || len(c.Options) > maxOptions {
				return apperr.BadRequest("err.column_options")
			}
			uniq := map[string]bool{}
			for j, o := range c.Options {
				o = strings.TrimSpace(o)
				if o == "" || len([]rune(o)) > 100 || uniq[o] {
					return apperr.BadRequest("err.column_options")
				}
				uniq[o] = true
				c.Options[j] = o
			}
		default:
			return apperr.BadRequest("err.column_type")
		}
		if c.ID == "" || !known[c.ID] {
			c.ID = newColumnID()
		}
		if seen[c.ID] {
			return apperr.BadRequest("err.columns")
		}
		seen[c.ID] = true
	}
	switch in.Visibility {
	case "public", "authenticated":
		in.GroupIDs = nil
	case "groups":
		if len(in.GroupIDs) == 0 {
			return apperr.BadRequest("err.groups")
		}
	default:
		return apperr.BadRequest("err.visibility")
	}
	if in.AllowGuests && in.Visibility != "public" {
		return apperr.BadRequest("err.guests_public")
	}
	if in.PublishAt != nil && in.ClosesAt != nil && !in.PublishAt.Before(*in.ClosesAt) {
		return apperr.BadRequest("err.schedule")
	}
	if len(in.Reminders) > maxReminders || (len(in.Reminders) > 0 && in.ClosesAt == nil) {
		return apperr.BadRequest("err.reminders")
	}
	seenRem := map[int]bool{}
	for _, m := range in.Reminders {
		if m < 1 || m > 60*24*60 || seenRem[m] {
			return apperr.BadRequest("err.reminders")
		}
		seenRem[m] = true
	}
	if in.Reminders == nil {
		in.Reminders = []int{}
	}
	if len(in.Roles) > maxRoles {
		return apperr.BadRequest("err.roles")
	}
	seenRole := map[int64]bool{}
	for _, r := range in.Roles {
		if (r.Role != "manage" && r.Role != "read") || seenRole[r.GroupID] {
			return apperr.BadRequest("err.roles")
		}
		seenRole[r.GroupID] = true
	}
	s, err := plugin.Settings(def, in.Settings)
	if err != nil {
		return apperr.BadRequest("err.setting")
	}
	in.Settings = s
	return nil
}

// Create makes a new list owned by p.
func (s *Service) Create(ctx context.Context, p *auth.Principal, in Input) (string, error) {
	def, _, ok := plugin.Type(in.Type)
	if !ok {
		return "", apperr.BadRequest("err.type")
	}
	if !p.Has(def.CreatePerm) {
		return "", apperr.Forbidden("err.forbidden")
	}
	if err := clean(&in, def, nil); err != nil {
		return "", err
	}
	pid := publicID()
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var id int64
		cols, _ := json.Marshal(in.Columns)
		set, _ := json.Marshal(in.Settings)
		rem, _ := json.Marshal(in.Reminders)
		if err := tx.QueryRow(ctx, `INSERT INTO lists (public_id, type, owner_id, title, description, columns, settings, visibility, allow_guests, entries_public, closed,
			publish_at, closes_at, reminders)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`, pid, in.Type, p.UserID, in.Title, in.Description, cols, set,
			in.Visibility, in.AllowGuests, in.EntriesPublic, in.Closed, in.PublishAt, in.ClosesAt, rem).Scan(&id); err != nil {
			return err
		}
		if err := resetReminders(ctx, tx, id); err != nil {
			return err
		}
		if err := setGroups(ctx, tx, id, in.GroupIDs); err != nil {
			return err
		}
		if err := setRoles(ctx, tx, id, in.Roles); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "list.create", "list", id, nil, in)
	})
	return pid, err
}

func setGroups(ctx context.Context, tx pgx.Tx, id int64, groups []int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM list_groups WHERE list_id=$1`, id); err != nil {
		return err
	}
	for _, g := range groups {
		if _, err := tx.Exec(ctx, `INSERT INTO list_groups (list_id, group_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, g); err != nil {
			if strings.Contains(err.Error(), "23503") {
				return apperr.BadRequest("err.groups")
			}
			return err
		}
	}
	return nil
}

func setRoles(ctx context.Context, tx pgx.Tx, id int64, roles []Role) error {
	if _, err := tx.Exec(ctx, `DELETE FROM list_roles WHERE list_id=$1`, id); err != nil {
		return err
	}
	for _, r := range roles {
		if _, err := tx.Exec(ctx, `INSERT INTO list_roles (list_id, group_id, role) VALUES ($1,$2,$3)`, id, r.GroupID, r.Role); err != nil {
			if strings.Contains(err.Error(), "23503") {
				return apperr.BadRequest("err.groups")
			}
			return err
		}
	}
	return nil
}

// sameRoles compares two role sets regardless of order.
func sameRoles(a, b []Role) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[int64]string{}
	for _, r := range a {
		m[r.GroupID] = r.Role
	}
	for _, r := range b {
		if m[r.GroupID] != r.Role {
			return false
		}
	}
	return true
}

const listCols = `l.id, l.public_id, l.type, l.owner_id, coalesce(nullif(u.name,''), u.email), l.title, l.description, l.columns, l.settings,
	l.visibility, l.allow_guests, l.entries_public, l.closed, l.created_at, l.updated_at, l.deleted_at IS NOT NULL,
	coalesce(array(SELECT group_id FROM list_groups g WHERE g.list_id=l.id ORDER BY group_id), '{}'),
	l.publish_at, l.closes_at, l.reminders,
	coalesce((SELECT jsonb_agg(jsonb_build_object('group_id', r.group_id, 'role', r.role) ORDER BY r.group_id) FROM list_roles r WHERE r.list_id=l.id), '[]'),
	(SELECT count(*) FROM reviews r WHERE r.list_id=l.id), (SELECT count(*) FROM reviews r WHERE r.list_id=l.id AND r.confirmed_at IS NOT NULL)`

func scanList(row pgx.Row) (*List, error) {
	l := &List{}
	err := row.Scan(&l.ID, &l.PublicID, &l.Type, &l.OwnerID, &l.OwnerName, &l.Title, &l.Description, &l.Columns, &l.Settings,
		&l.Visibility, &l.AllowGuests, &l.EntriesPublic, &l.Closed, &l.CreatedAt, &l.UpdatedAt, &l.deleted, &l.GroupIDs,
		&l.PublishAt, &l.ClosesAt, &l.Reminders, &l.Roles, &l.Review.Requested, &l.Review.Confirmed)
	now := time.Now()
	l.Expired = l.ClosesAt != nil && !now.Before(*l.ClosesAt)
	l.Published = l.PublishAt == nil || !now.Before(*l.PublishAt)
	return l, err
}

// role is the own role of p in the list: owner, manage, read or "".
// Guests never get a role.
func (l *List) role(p *auth.Principal) string {
	if p == nil || p.Guest() {
		return ""
	}
	if p.UserID == l.OwnerID {
		return "owner"
	}
	best := ""
	for _, r := range l.Roles {
		for _, g := range p.Groups {
			if g == r.GroupID && (r.Role == "manage" || best == "") {
				best = r.Role
			}
		}
	}
	return best
}

func (l *List) canDelete(p *auth.Principal) bool {
	return l.role(p) == "owner" || (p != nil && !p.Guest() && p.Admin())
}

func (l *List) canManage(p *auth.Principal) bool {
	return l.canDelete(p) || l.role(p) == "manage"
}

func (l *List) canRead(p *auth.Principal) bool {
	return l.canManage(p) || l.role(p) == "read"
}

func (l *List) canView(p *auth.Principal) bool {
	if l.deleted {
		return false
	}
	if l.canRead(p) {
		return true
	}
	if !l.Published {
		return false
	}
	if l.Visibility == "public" {
		return true
	}
	if p == nil || p.Guest() {
		return false
	}
	if l.Visibility == "authenticated" {
		return true
	}
	for _, g := range p.Groups {
		for _, lg := range l.GroupIDs {
			if g == lg {
				return true
			}
		}
	}
	return false
}

func (l *List) canEnter(p *auth.Principal) bool {
	return p != nil && !l.Closed && !l.Expired && l.canView(p) && (!p.Guest() || l.AllowGuests)
}

func (s *Service) load(ctx context.Context, q db.Querier, p *auth.Principal, pid string, lock bool) (*List, error) {
	sql := `SELECT ` + listCols + ` FROM lists l JOIN users u ON u.id=l.owner_id WHERE l.public_id=$1`
	if lock {
		sql += ` FOR UPDATE OF l`
	}
	l, err := scanList(q.QueryRow(ctx, sql, pid))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !l.canView(p)) {
		return nil, apperr.NotFound("err.list_not_found")
	}
	if err != nil {
		return nil, err
	}
	l.setRights(p)
	var uid int64
	if p != nil {
		uid = p.UserID
	}
	if err := q.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE user_id=$2) FROM entries WHERE list_id=$1`, l.ID, uid).
		Scan(&l.EntryCount, &l.MyEntries); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *List) setRights(p *auth.Principal) {
	l.Role = l.role(p)
	l.CanManage = l.canManage(p)
	l.CanRead = l.canRead(p)
	l.CanDelete = l.canDelete(p)
	l.CanEnter = l.canEnter(p)
	if !l.CanManage {
		l.redact()
	}
}

// redact hides who has access (groups, roles) from those who may not change it.
func (l *List) redact() {
	l.GroupIDs, l.Roles = []int64{}, []Role{}
}

// Get returns a list the caller may see.
func (s *Service) Get(ctx context.Context, p *auth.Principal, pid string) (*List, error) {
	return s.load(ctx, s.Pool, p, pid, false)
}

// Update changes a list (owner or admin). Values of removed columns stay
// stored in the entries (nothing is lost); they are only no longer shown.
func (s *Service) Update(ctx context.Context, p *auth.Principal, pid string, in Input) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.load(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		if !l.CanManage {
			return apperr.Forbidden("err.forbidden")
		}
		def, _, ok := plugin.Type(l.Type)
		if !ok {
			return apperr.BadRequest("err.type")
		}
		in.Type = l.Type
		// Column ids that still have values (also of removed columns) may be
		// used again, so a removed column can be restored with its values.
		rows, err := tx.Query(ctx, `SELECT DISTINCT jsonb_object_keys("values") FROM entries WHERE list_id=$1`, l.ID)
		if err != nil {
			return err
		}
		used, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		known := append([]Column{}, l.Columns...)
		for _, id := range used {
			known = append(known, Column{ID: id})
		}
		if err := clean(&in, def, known); err != nil {
			return err
		}
		cols, _ := json.Marshal(in.Columns)
		set, _ := json.Marshal(in.Settings)
		rem, _ := json.Marshal(in.Reminders)
		if _, err := tx.Exec(ctx, `UPDATE lists SET title=$2, description=$3, columns=$4, settings=$5, visibility=$6, allow_guests=$7,
			entries_public=$8, closed=$9, publish_at=$10, closes_at=$11, reminders=$12, updated_at=now() WHERE id=$1`, l.ID, in.Title, in.Description, cols, set, in.Visibility,
			in.AllowGuests, in.EntriesPublic, in.Closed, in.PublishAt, in.ClosesAt, rem); err != nil {
			return err
		}
		if err := resetReminders(ctx, tx, l.ID); err != nil {
			return err
		}
		if err := setGroups(ctx, tx, l.ID, in.GroupIDs); err != nil {
			return err
		}
		if in.Roles == nil {
			in.Roles = l.Roles
		} else if !sameRoles(in.Roles, l.Roles) && !l.CanDelete {
			return apperr.Forbidden("err.roles_owner")
		} else if err := setRoles(ctx, tx, l.ID, in.Roles); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "list.update", "list", l.ID, l, in)
	})
}

// Delete moves a list to the trash (deleted_at); entries stay stored.
func (s *Service) Delete(ctx context.Context, p *auth.Principal, pid string) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.load(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		if !l.CanDelete {
			return apperr.Forbidden("err.forbidden")
		}
		if _, err := tx.Exec(ctx, `UPDATE lists SET deleted_at=now() WHERE id=$1`, l.ID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "list.delete", "list", l.ID, nil, nil)
	})
}

// Summary is a list in an overview.
type Summary struct {
	ID         string     `json:"id"`
	Type       string     `json:"type"`
	Title      string     `json:"title"`
	Owner      string     `json:"owner"`
	Visibility string     `json:"visibility"`
	Closed     bool       `json:"closed"`
	Expired    bool       `json:"expired"`
	Published  bool       `json:"published"`
	Confirmed  bool       `json:"confirmed"` // all requested reviews are confirmed
	ClosesAt   *time.Time `json:"closes_at"`
	Mine       bool       `json:"mine"`
	EntryCount int        `json:"entry_count"`
	MyEntries  int        `json:"my_entries"`
	Role       string     `json:"role"` // own role: owner, manage, read or empty
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Overview returns the lists of the caller: own ones, ones with own
// entries and open ones the caller may see (at most 500, newest first).
func (s *Service) Overview(ctx context.Context, p *auth.Principal) ([]Summary, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+listCols+` FROM lists l JOIN users u ON u.id=l.owner_id
		WHERE l.deleted_at IS NULL AND (l.owner_id=$1 OR $2 OR l.visibility IN ('public','authenticated')
		  OR EXISTS (SELECT 1 FROM list_groups g WHERE g.list_id=l.id AND g.group_id = ANY($3))
		  OR EXISTS (SELECT 1 FROM list_roles r WHERE r.list_id=l.id AND r.group_id = ANY($3))
		  OR EXISTS (SELECT 1 FROM entries e WHERE e.list_id=l.id AND e.user_id=$1))
		ORDER BY l.updated_at DESC LIMIT 500`, p.UserID, p.Admin(), p.Groups)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ls []*List
	for rows.Next() {
		l, err := scanList(rows)
		if err != nil {
			return nil, err
		}
		ls = append(ls, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []Summary{}
	ids := []int64{}
	for _, l := range ls {
		if !l.canView(p) {
			continue
		}
		// guests see only lists where they take part (public lists are found by link)
		if p.Guest() && l.OwnerID != p.UserID {
			var n int
			if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM entries WHERE list_id=$1 AND user_id=$2`, l.ID, p.UserID).Scan(&n); err != nil {
				return nil, err
			}
			if n == 0 {
				continue
			}
		}
		out = append(out, Summary{ID: l.PublicID, Type: l.Type, Title: l.Title, Owner: l.OwnerName, Visibility: l.Visibility,
			Closed: l.Closed, Expired: l.Expired, Published: l.Published, Confirmed: l.Review.Done(), ClosesAt: l.ClosesAt,
			Mine: l.OwnerID == p.UserID, Role: l.role(p), UpdatedAt: l.UpdatedAt})
		ids = append(ids, l.ID)
	}
	counts, err := s.Pool.Query(ctx, `SELECT list_id, count(*), count(*) FILTER (WHERE user_id=$2) FROM entries WHERE list_id = ANY($1) GROUP BY list_id`, ids, p.UserID)
	if err != nil {
		return nil, err
	}
	defer counts.Close()
	byID := map[int64][2]int{}
	for counts.Next() {
		var id int64
		var a, b int
		if err := counts.Scan(&id, &a, &b); err != nil {
			return nil, err
		}
		byID[id] = [2]int{a, b}
	}
	for i, id := range ids {
		out[i].EntryCount, out[i].MyEntries = byID[id][0], byID[id][1]
	}
	return out, counts.Err()
}

// checkValues validates entry values against the columns.
func checkValues(cols []Column, in map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for _, c := range cols {
		v, ok := in[c.ID]
		if s, isStr := v.(string); isStr {
			v = strings.TrimSpace(s)
			if v == "" {
				ok = false
			}
		}
		if !ok || v == nil {
			if c.Required {
				return nil, apperr.BadRequest("err.required:" + c.ID)
			}
			continue
		}
		bad := apperr.BadRequest("err.value:" + c.ID)
		switch c.Type {
		case "text":
			s, isStr := v.(string)
			if !isStr || len([]rune(s)) > maxText {
				return nil, bad
			}
		case "number":
			f, isNum := v.(float64)
			if !isNum || math.IsNaN(f) || math.Abs(f) > 1e12 {
				return nil, bad
			}
		case "email":
			s, _ := v.(string)
			e, err := auth.NormEmail(s)
			if err != nil {
				return nil, bad
			}
			v = e
		case "date":
			s, _ := v.(string)
			if _, err := time.Parse("2006-01-02", s); err != nil {
				return nil, bad
			}
		case "checkbox":
			b, isBool := v.(bool)
			if !isBool {
				return nil, bad
			}
			if !b && c.Required {
				return nil, apperr.BadRequest("err.required:" + c.ID)
			}
		case "select":
			s, _ := v.(string)
			found := false
			for _, o := range c.Options {
				found = found || o == s
			}
			if !found {
				return nil, bad
			}
		}
		out[c.ID] = v
	}
	for k := range in {
		if !hasCol(cols, k) {
			return nil, apperr.BadRequest("err.value:" + k)
		}
	}
	return out, nil
}

func hasCol(cols []Column, id string) bool {
	for _, c := range cols {
		if c.ID == id {
			return true
		}
	}
	return false
}

// AddEntry adds an entry of p. The list row is locked, so limits hold
// even when many people sign up at the same moment.
func (s *Service) AddEntry(ctx context.Context, p *auth.Principal, pid string, values map[string]any) (int64, error) {
	if p == nil {
		return 0, apperr.Unauthorized("err.login_needed")
	}
	var id int64
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.load(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		if !l.CanEnter {
			if l.Closed || l.Expired {
				return apperr.Conflict("err.closed")
			}
			return apperr.Forbidden("err.forbidden")
		}
		if l.EntryCount >= maxEntries {
			return apperr.Conflict("err.full")
		}
		_, impl, ok := plugin.Type(l.Type)
		if !ok {
			return apperr.BadRequest("err.type")
		}
		v, err := checkValues(l.Columns, values)
		if err != nil {
			return err
		}
		if err := impl.BeforeAdd(ctx, tx, plugin.EntryCheck{Settings: l.Settings, UserEntries: l.MyEntries, AllEntries: l.EntryCount}); err != nil {
			return err
		}
		data, _ := json.Marshal(v)
		if err := tx.QueryRow(ctx, `INSERT INTO entries (list_id, user_id, "values") VALUES ($1,$2,$3) RETURNING id`, l.ID, p.UserID, data).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lists SET updated_at=now() WHERE id=$1`, l.ID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "entry.create", "entry", id, nil, v)
	})
	return id, err
}

func (s *Service) entryForChange(ctx context.Context, tx pgx.Tx, p *auth.Principal, pid string, eid int64) (*List, map[string]any, error) {
	if p == nil {
		return nil, nil, apperr.Unauthorized("err.login_needed")
	}
	l, err := s.load(ctx, tx, p, pid, true)
	if err != nil {
		return nil, nil, err
	}
	var owner int64
	var vals map[string]any
	err = tx.QueryRow(ctx, `SELECT user_id, "values" FROM entries WHERE id=$1 AND list_id=$2`, eid, l.ID).Scan(&owner, &vals)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, apperr.NotFound("err.entry_not_found")
	}
	if err != nil {
		return nil, nil, err
	}
	if !l.CanManage && (owner != p.UserID || !l.CanEnter) {
		if owner == p.UserID && (l.Closed || l.Expired) {
			return nil, nil, apperr.Conflict("err.closed")
		}
		return nil, nil, apperr.Forbidden("err.forbidden")
	}
	return l, vals, nil
}

// UpdateEntry changes an entry (own one while the list is open, or as manager).
// Values of columns that no longer exist are kept.
func (s *Service) UpdateEntry(ctx context.Context, p *auth.Principal, pid string, eid int64, values map[string]any) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, old, err := s.entryForChange(ctx, tx, p, pid, eid)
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
		if err := resetReview(ctx, tx, eid); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "entry.update", "entry", eid, old, merged)
	})
}

// DeleteEntry removes an entry; the audit log keeps its content.
func (s *Service) DeleteEntry(ctx context.Context, p *auth.Principal, pid string, eid int64) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, old, err := s.entryForChange(ctx, tx, p, pid, eid)
		if err != nil {
			return err
		}
		if err := resetReview(ctx, tx, eid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM entries WHERE id=$1`, eid); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "entry.delete", "entry", eid, old, nil)
	})
}

// Entries returns what the caller may see: managers all (with e-mail),
// participants their own and, if the list allows it, the others (names only).
func (s *Service) Entries(ctx context.Context, p *auth.Principal, pid string) (*List, []Entry, error) {
	l, err := s.load(ctx, s.Pool, p, pid, false)
	if err != nil {
		return nil, nil, err
	}
	var uid int64
	if p != nil {
		uid = p.UserID
	}
	all := l.CanRead || (l.EntriesPublic && p != nil)
	rows, err := s.Pool.Query(ctx, `SELECT e.id, e.user_id, u.name, u.email, e."values", e.created_at, e.updated_at
		FROM entries e JOIN users u ON u.id=e.user_id WHERE e.list_id=$1 AND ($2 OR e.user_id=$3) ORDER BY e.id`, l.ID, all, uid)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.UserID, &e.Name, &e.Email, &e.Values, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, nil, err
		}
		e.Mine = e.UserID == uid
		if l.CanRead {
			if e.Name == "" {
				e.Name = e.Email
			}
		} else {
			e.Email = "" // participants never see addresses, not even parts of them
		}
		for k := range e.Values {
			if !hasCol(l.Columns, k) {
				delete(e.Values, k)
			}
		}
		out = append(out, e)
	}
	return l, out, rows.Err()
}

// Missing lists people below the minimum number of entries (managers only).
func (s *Service) Missing(l *List, entries []Entry) []map[string]any {
	min, _ := l.Settings["per_user_min"].(float64)
	if min <= 0 || !l.CanRead {
		return nil
	}
	count := map[string]int{}
	names := map[string]string{}
	for _, e := range entries {
		count[e.Email]++
		names[e.Email] = e.Name
	}
	out := []map[string]any{}
	for em, n := range count {
		if n < int(min) {
			out = append(out, map[string]any{"name": names[em], "email": em, "entries": n, "missing": int(min) - n})
		}
	}
	return out
}

// resetReminders forgets sent reminders after a change of the schedule and
// marks those whose time has already passed, so no late reminder goes out.
func resetReminders(ctx context.Context, tx pgx.Tx, id int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM list_reminders_sent WHERE list_id=$1`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO list_reminders_sent (list_id, minutes)
		SELECT l.id, m::int FROM lists l, jsonb_array_elements_text(l.reminders) m
		WHERE l.id=$1 AND l.closes_at - make_interval(mins => m::int) <= now()`, id)
	return err
}

// mergeValues checks new values and keeps those of removed columns.
func mergeValues(cols []Column, old, values map[string]any) (map[string]any, error) {
	v, err := checkValues(cols, values)
	if err != nil {
		return nil, err
	}
	merged := map[string]any{}
	for k, x := range old {
		if !hasCol(cols, k) {
			merged[k] = x
		}
	}
	for k, x := range v {
		merged[k] = x
	}
	return merged, nil
}

func writeEntry(ctx context.Context, tx pgx.Tx, eid int64, values map[string]any) error {
	data, _ := json.Marshal(values)
	_, err := tx.Exec(ctx, `UPDATE entries SET "values"=$2, updated_at=now() WHERE id=$1`, eid, data)
	return err
}

// resetReview: a changed entry needs a new confirmation of its person.
func resetReview(ctx context.Context, tx pgx.Tx, eid int64) error {
	_, err := tx.Exec(ctx, `UPDATE reviews r SET confirmed_at=NULL FROM entries e
		WHERE e.id=$1 AND r.list_id=e.list_id AND r.user_id=e.user_id`, eid)
	return err
}
