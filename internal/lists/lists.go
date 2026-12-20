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
	"slices"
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
)

type Column struct {
	ID       string   `json:"id"`
	Label    string   `json:"label"`
	Type     string   `json:"type"` // text number email date checkbox select
	Required bool     `json:"required"`
	Options  []string `json:"options,omitempty"`
	Multiple bool     `json:"multiple,omitempty"` // select: several options at once (value is a list)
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
	Answers       []DateAnswer   `json:"answers"`         // date finding: answer options (null: yes, maybe, no)
	Removed       []Column       `json:"removed_columns"` // removed columns, can be restored (managers only)
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	// for the caller
	Expired    bool      `json:"expired"`   // closes_at has passed
	Published  bool      `json:"published"` // publish_at has passed (or is not set)
	Review     Review    `json:"review"`
	IsOwner    bool      `json:"is_owner"`
	MyRoles    []RoleRef `json:"my_roles"`     // own roles in this list
	Perms      []string  `json:"perms"`        // own permissions in this list
	CanManage  bool      `json:"can_manage"`   // core.list.edit
	CanRead    bool      `json:"can_read"`     // core.entries.read (or .edit): all entries with e-mail, export
	CanEditAll bool      `json:"can_edit_all"` // core.entries.edit
	CanDelete  bool      `json:"can_delete"`   // core.list.delete
	CanRoles   bool      `json:"can_roles"`    // core.list.roles
	CanReview  bool      `json:"can_review"`   // core.review.send
	CanEnter   bool      `json:"can_enter"`
	EntryCount int       `json:"entry_count"`      // entries with a place
	Waiting    int       `json:"waiting_count"`    // entries on the waiting list
	MyEntries  int       `json:"my_entries"`       // own entries, also waiting ones
	Invite     string    `json:"invite,omitempty"` // token of the invitation link (managers only)
	Invited    bool      `json:"invited"`          // the caller came through the invitation link
	deleted    bool
	acc        *access
	inviteTok  string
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
	Answers       []DateAnswer   `json:"answers"`   // date finding: answer options (null: default, on change: keep)
	Notify        *bool          `json:"notify"`    // tell members of newly added groups and, on a new closing time, everyone involved (default true)
}

// notifyOn: a missing notify flag means yes.
func notifyOn(b *bool) bool { return b == nil || *b }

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
	Deleted   bool           `json:"deleted,omitempty"` // the person deleted the account (entry anonymised)
	Hidden    bool           `json:"hidden,omitempty"`  // anonymous list: someone else, without name
	Waiting   int            `json:"waiting,omitempty"` // place on the waiting list (1, 2, …); 0 = has a place
	Nr        int            `json:"nr,omitempty"`      // place in the order of the managers (1, 2, …); 0 = not shown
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
	switch {
	case def.Dates(): // extra questions, answered once per person (optional)
		if in.Columns == nil {
			in.Columns = []Column{}
		}
		if len(in.Columns) > maxColumns {
			return apperr.BadRequest("err.columns")
		}
	case def.Items():
		in.Columns = []Column{} // points instead of columns (list_items)
	case len(in.Columns) == 0 || len(in.Columns) > maxColumns:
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
		case "text", "number", "duration", "email", "date", "checkbox":
			c.Options = nil
			c.Multiple = false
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
	var answers []DateAnswer
	if def.Answers() && !def.ItemAnswers && in.Answers != nil {
		a, err := cleanAnswers(in.Answers, nil, nil)
		if err != nil {
			return "", err
		}
		answers = a
	}
	pid := publicID()
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var id int64
		cols, _ := json.Marshal(in.Columns)
		set, _ := json.Marshal(in.Settings)
		rem, _ := json.Marshal(in.Reminders)
		if err := tx.QueryRow(ctx, `INSERT INTO lists (public_id, type, owner_id, title, description, columns, settings, visibility, allow_guests, entries_public, closed,
			publish_at, closes_at, reminders, answers)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) RETURNING id`, pid, in.Type, p.UserID, in.Title, in.Description, cols, set,
			in.Visibility, in.AllowGuests, in.EntriesPublic, in.Closed, in.PublishAt, in.ClosesAt, rem, answersJSON(answers)).Scan(&id); err != nil {
			return err
		}
		if err := resetReminders(ctx, tx, id); err != nil {
			return err
		}
		added, err := setGroups(ctx, tx, p, id, in.GroupIDs)
		if err != nil {
			return err
		}
		if notifyOn(in.Notify) {
			if _, err := s.notifyAddedByID(ctx, tx, p, id, nil, added); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, p.UserID, "list.create", "list", id, nil, in)
	})
	return pid, err
}

// setGroups shares the list with groups. A private group can only be added
// by its owner (or an admin); one that is already there may stay.
func setGroups(ctx context.Context, tx pgx.Tx, p *auth.Principal, id int64, groups []int64) (added []int64, err error) {
	rows, err := tx.Query(ctx, `SELECT group_id FROM list_groups WHERE list_id=$1`, id)
	if err != nil {
		return nil, err
	}
	before, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		if slices.Contains(before, g) {
			continue
		}
		ok, err := auth.GroupUsable(ctx, tx, p, g)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.BadRequest("err.groups")
		}
		if !slices.Contains(added, g) {
			added = append(added, g)
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM list_groups WHERE list_id=$1`, id); err != nil {
		return nil, err
	}
	for _, g := range groups {
		if _, err := tx.Exec(ctx, `INSERT INTO list_groups (list_id, group_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, g); err != nil {
			if strings.Contains(err.Error(), "23503") {
				return nil, apperr.BadRequest("err.groups")
			}
			return nil, err
		}
	}
	return added, nil
}

// notifyAddedByID loads the list as it is now and calls notifyAdded.
func (s *Service) notifyAddedByID(ctx context.Context, tx pgx.Tx, p *auth.Principal, id int64, users, groups []int64) (map[string]bool, error) {
	if len(users) == 0 && len(groups) == 0 {
		return map[string]bool{}, nil
	}
	l, err := scanList(tx.QueryRow(ctx, `SELECT `+listCols+` FROM lists l JOIN users u ON u.id=l.owner_id WHERE l.id=$1`, id))
	if err != nil {
		return nil, err
	}
	return s.notifyAdded(ctx, tx, p, l, users, groups)
}

const listCols = `l.id, l.public_id, l.type, l.owner_id, coalesce(nullif(u.name,''), u.email), l.title, l.description, l.columns, l.settings,
	l.visibility, l.allow_guests, l.entries_public, l.closed, l.created_at, l.updated_at, l.deleted_at IS NOT NULL,
	coalesce(array(SELECT group_id FROM list_groups g WHERE g.list_id=l.id ORDER BY group_id), '{}'),
	l.publish_at, l.closes_at, l.reminders, l.removed_columns,
	(SELECT count(*) FROM reviews r WHERE r.list_id=l.id), (SELECT count(*) FROM reviews r WHERE r.list_id=l.id AND r.confirmed_at IS NOT NULL),
	coalesce(l.invite_token, ''), l.answers`

func scanList(row pgx.Row) (*List, error) {
	l := &List{}
	err := row.Scan(&l.ID, &l.PublicID, &l.Type, &l.OwnerID, &l.OwnerName, &l.Title, &l.Description, &l.Columns, &l.Settings,
		&l.Visibility, &l.AllowGuests, &l.EntriesPublic, &l.Closed, &l.CreatedAt, &l.UpdatedAt, &l.deleted, &l.GroupIDs,
		&l.PublishAt, &l.ClosesAt, &l.Reminders, &l.Removed, &l.Review.Requested, &l.Review.Confirmed, &l.inviteTok, &l.Answers)
	now := time.Now()
	l.Expired = l.ClosesAt != nil && !now.Before(*l.ClosesAt)
	l.Published = l.PublishAt == nil || !now.Before(*l.PublishAt)
	return l, err
}

// access is what one person may do in one list.
type access struct {
	perms map[string]bool
	roles []RoleRef
}

// RoleRef names a role: built-in roles by key (translated in the frontend).
type RoleRef struct {
	ID      int64  `json:"id"`
	Builtin string `json:"builtin,omitempty"`
	Name    string `json:"name"`
}

// accessOf reads the list roles of p: for one list, or for all (listID 0).
// Owners and admins get every list permission without a role.
func accessOf(ctx context.Context, q db.Querier, p *auth.Principal, listID int64) (map[int64]*access, error) {
	out := map[int64]*access{}
	if p == nil || p.Guest() {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT m.list_id, r.id, coalesce(r.builtin,''), r.name, r.perms FROM role_members m JOIN roles r ON r.id=m.role_id
		WHERE m.list_id IS NOT NULL AND r.scope='list' AND ($1 = 0 OR m.list_id=$1) AND (m.user_id=$2 OR m.group_id = ANY($3))
		ORDER BY m.list_id, r.builtin NULLS LAST, lower(r.name)`, listID, p.UserID, p.Groups)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var lid int64
		var ref RoleRef
		var perms []string
		if err := rows.Scan(&lid, &ref.ID, &ref.Builtin, &ref.Name, &perms); err != nil {
			return nil, err
		}
		a := out[lid]
		if a == nil {
			a = &access{perms: map[string]bool{}}
			out[lid] = a
		}
		if len(a.roles) == 0 || a.roles[len(a.roles)-1].ID != ref.ID {
			a.roles = append(a.roles, ref)
		}
		for _, k := range perms {
			if def, ok := plugin.PermissionDef(k); ok && def.List() {
				a.perms[k] = true
			}
		}
	}
	return out, rows.Err()
}

// setAccess stores the own permissions of p in the list.
func (l *List) setAccess(p *auth.Principal, a *access) {
	l.acc = &access{perms: map[string]bool{}}
	if a != nil {
		l.acc = a
	}
	if p != nil && !p.Guest() && (p.UserID == l.OwnerID || p.Admin()) {
		for _, k := range auth.ListPerms() {
			l.acc.perms[k] = true
		}
	}
}

func (l *List) has(k string) bool { return l.acc != nil && l.acc.perms[k] }

func (l *List) canView(p *auth.Principal) bool {
	if l.deleted {
		return false
	}
	if l.acc != nil && len(l.acc.perms) > 0 {
		return true // any role in the list: also before publishing
	}
	if !l.Published {
		return false
	}
	if l.Visibility == "public" || l.Invited || l.inGroup(p) {
		return true
	}
	if p == nil || p.Guest() {
		return false
	}
	if l.Visibility == "authenticated" {
		return true
	}
	return false
}

func (l *List) canEnter(p *auth.Principal) bool {
	return p != nil && !l.Closed && !l.Expired && l.canView(p) && (!p.Guest() || l.AllowGuests || l.Invited || l.inGroup(p))
}

// inGroup: the list is shared with a group of the person (also restricted
// accounts that someone put into a private group).
func (l *List) inGroup(p *auth.Principal) bool {
	if p == nil || l.Visibility != "groups" {
		return false
	}
	for _, g := range p.Groups {
		if slices.Contains(l.GroupIDs, g) {
			return true
		}
	}
	return false
}

func (s *Service) load(ctx context.Context, q db.Querier, p *auth.Principal, pid string, lock bool) (*List, error) {
	sql := `SELECT ` + listCols + ` FROM lists l JOIN users u ON u.id=l.owner_id WHERE l.public_id=$1`
	if lock {
		sql += ` FOR UPDATE OF l`
	}
	l, err := scanList(q.QueryRow(ctx, sql, pid))
	if err == nil {
		var acc map[int64]*access
		if acc, err = accessOf(ctx, q, p, l.ID); err == nil {
			l.setAccess(p, acc[l.ID])
			l.Invited, err = invited(ctx, q, p, l.ID)
		}
	}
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
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE NOT waiting), count(*) FILTER (WHERE waiting), count(*) FILTER (WHERE user_id=$2)
		FROM entries WHERE list_id=$1`, l.ID, uid).Scan(&l.EntryCount, &l.Waiting, &l.MyEntries); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *List) setRights(p *auth.Principal) {
	l.IsOwner = p != nil && p.UserID == l.OwnerID
	l.MyRoles = []RoleRef{}
	l.Perms = []string{}
	if l.acc != nil {
		l.MyRoles = append(l.MyRoles, l.acc.roles...)
		for k := range l.acc.perms {
			l.Perms = append(l.Perms, k)
		}
		slices.Sort(l.Perms)
	}
	l.CanManage = l.has("core.list.edit")
	l.CanEditAll = l.has("core.entries.edit")
	l.CanRead = l.CanEditAll || l.has("core.entries.read")
	l.CanDelete = l.has("core.list.delete")
	l.CanRoles = l.has("core.list.roles")
	l.CanReview = l.has("core.review.send")
	l.CanEnter = l.canEnter(p)
	if l.CanManage {
		l.Invite = l.inviteTok
	} else {
		l.redact()
	}
}

// redact hides who has access (groups) from those who may not change it.
func (l *List) redact() {
	l.GroupIDs, l.Removed = []int64{}, []Column{}
}

func myRoles(l *List) []RoleRef {
	if l.acc == nil || l.acc.roles == nil {
		return []RoleRef{}
	}
	return l.acc.roles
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
		known := append(append([]Column{}, l.Columns...), l.Removed...)
		for _, id := range used {
			known = append(known, Column{ID: id})
		}
		if err := clean(&in, def, known); err != nil {
			return err
		}
		answers := l.Answers // not sent: unchanged
		if def.Answers() && !def.ItemAnswers && in.Answers != nil {
			used, err := usedAnswers(ctx, tx, l.ID)
			if err != nil {
				return err
			}
			if answers, err = cleanAnswers(in.Answers, l.dateAnswers(), used); err != nil {
				return err
			}
		}
		in.Answers = answers
		if err := keepAnonymity(ctx, tx, l, in.Settings); err != nil {
			return err
		}
		if def.Model == "poll" {
			if err := keepMethod(ctx, tx, l, in.Settings); err != nil {
				return err
			}
		}
		cols, _ := json.Marshal(in.Columns)
		set, _ := json.Marshal(in.Settings)
		rem, _ := json.Marshal(in.Reminders)
		removed, _ := json.Marshal(removedColumns(l, in.Columns))
		if _, err := tx.Exec(ctx, `UPDATE lists SET title=$2, description=$3, columns=$4, settings=$5, visibility=$6, allow_guests=$7,
			entries_public=$8, closed=$9, publish_at=$10, closes_at=$11, reminders=$12, removed_columns=$13, answers=$14, updated_at=now() WHERE id=$1`, l.ID, in.Title, in.Description, cols, set, in.Visibility,
			in.AllowGuests, in.EntriesPublic, in.Closed, in.PublishAt, in.ClosesAt, rem, removed, answersJSON(answers)); err != nil {
			return err
		}
		if err := resetReminders(ctx, tx, l.ID); err != nil {
			return err
		}
		added, err := setGroups(ctx, tx, p, l.ID, in.GroupIDs)
		if err != nil {
			return err
		}
		if notifyOn(in.Notify) {
			told, err := s.notifyAddedByID(ctx, tx, p, l.ID, nil, added)
			if err != nil {
				return err
			}
			if in.ClosesAt != nil && (l.ClosesAt == nil || !l.ClosesAt.Equal(*in.ClosesAt)) {
				if err := s.notifyClosesChanged(ctx, tx, p, l.ID, told); err != nil {
					return err
				}
			}
		}
		if err := audit.Log(ctx, tx, p.UserID, "list.update", "list", l.ID, l, in); err != nil {
			return err
		}
		return s.moveUp(ctx, tx, p, l.ID) // more places (or none limited any more): the waiting move up
	})
}

// removedColumns keeps the definition of every column that is no longer in
// the list (newest last), so it can be restored with its values. Columns
// that are back in the list leave the set.
func removedColumns(l *List, now []Column) []Column {
	in := map[string]bool{}
	for _, c := range now {
		in[c.ID] = true
	}
	out := []Column{}
	seen := map[string]bool{}
	for _, c := range append(append([]Column{}, l.Removed...), l.Columns...) {
		if !in[c.ID] && !seen[c.ID] {
			seen[c.ID] = true
			out = append(out, c)
		}
	}
	return out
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
	EntryCount int        `json:"entry_count"`   // entries with a place
	Waiting    int        `json:"waiting_count"` // entries on the waiting list
	MyEntries  int        `json:"my_entries"`
	MyRoles    []RoleRef  `json:"my_roles"`           // own roles in the list
	Progress   *Progress  `json:"progress,omitempty"` // checklists
	Todo       *Todo      `json:"todo,omitempty"`     // what the caller still has to do here
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Todo says what is still open for the caller in a list: sign up, answer the
// proposed dates, vote (lists addressed to the caller, as for reminders) or
// points assigned to the caller (checklists, N = number of points).
type Todo struct {
	Kind string `json:"kind"` // signup, answer, vote, items
	N    int    `json:"n,omitempty"`
}

// Progress of a checklist: done points of those that count.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// Overview returns the lists of the caller: own ones, ones with own
// entries and open ones the caller may see (at most 500, newest first).
func (s *Service) Overview(ctx context.Context, p *auth.Principal) ([]Summary, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+listCols+` FROM lists l JOIN users u ON u.id=l.owner_id
		WHERE l.deleted_at IS NULL AND (l.owner_id=$1 OR $2 OR l.visibility IN ('public','authenticated')
		  OR EXISTS (SELECT 1 FROM list_groups g WHERE g.list_id=l.id AND g.group_id = ANY($3))
		  OR EXISTS (SELECT 1 FROM role_members m WHERE m.list_id=l.id AND (m.user_id=$1 OR m.group_id = ANY($3)))
		  OR EXISTS (SELECT 1 FROM entries e WHERE e.list_id=l.id AND e.user_id=$1)
		  OR EXISTS (SELECT 1 FROM list_invitees i WHERE i.list_id=l.id AND i.user_id=$1))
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
	visible := []*List{}
	acc, err := accessOf(ctx, s.Pool, p, 0)
	if err != nil {
		return nil, err
	}
	inv := map[int64]bool{}
	irows, err := s.Pool.Query(ctx, `SELECT list_id FROM list_invitees WHERE user_id=$1`, p.UserID)
	if err != nil {
		return nil, err
	}
	invIDs, err := pgx.CollectRows(irows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	for _, id := range invIDs {
		inv[id] = true
	}
	for _, l := range ls {
		l.setAccess(p, acc[l.ID])
		l.Invited = inv[l.ID]
		if !l.canView(p) {
			continue
		}
		// guests see only lists where they take part or were invited (public lists are found by link)
		if p.Guest() && l.OwnerID != p.UserID && !l.Invited {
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
			Mine: l.OwnerID == p.UserID, MyRoles: myRoles(l), UpdatedAt: l.UpdatedAt})
		ids = append(ids, l.ID)
		visible = append(visible, l)
	}
	for i, l := range visible {
		if def, _, ok := plugin.Type(l.Type); ok && def.Model == "items" {
			l.setRights(p)
			v, err := s.itemsView(ctx, s.Pool, p, l)
			if err != nil {
				return nil, err
			}
			out[i].Progress = &Progress{Done: v.Done, Total: v.Total}
			if n := openForMe(v.Items, p.UserID); n > 0 && l.open() {
				out[i].Todo = &Todo{Kind: "items", N: n}
			}
		}
	}
	counts, err := s.Pool.Query(ctx, `SELECT list_id, count(*) FILTER (WHERE NOT waiting), count(*) FILTER (WHERE waiting), count(*) FILTER (WHERE user_id=$2)
		FROM entries WHERE list_id = ANY($1) GROUP BY list_id`, ids, p.UserID)
	if err != nil {
		return nil, err
	}
	defer counts.Close()
	byID := map[int64][3]int{}
	for counts.Next() {
		var id int64
		var a, w, b int
		if err := counts.Scan(&id, &a, &w, &b); err != nil {
			return nil, err
		}
		byID[id] = [3]int{a, w, b}
	}
	if err := counts.Err(); err != nil {
		return nil, err
	}
	for i, id := range ids {
		out[i].EntryCount, out[i].Waiting, out[i].MyEntries = byID[id][0], byID[id][1], byID[id][2]
	}
	if err := s.todos(ctx, p, ids, visible, out); err != nil {
		return nil, err
	}
	return out, nil
}

// open: people can still take part (published, not closed, not over).
func (l *List) open() bool { return l.Published && !l.Closed && !l.Expired }

// openForMe counts checklist points assigned to the caller that are not done
// and not checked by the caller.
func openForMe(items []Item, me int64) int {
	n := 0
	for _, it := range items {
		if it.Done || it.Mine {
			continue
		}
		for _, a := range it.Assignees {
			if a.id == me {
				n++
				break
			}
		}
	}
	return n
}

// todos marks the open lists addressed to the caller (groups of the list,
// invitation, a role without edit right; same people as for reminders) where
// the caller has not reacted yet.
func (s *Service) todos(ctx context.Context, p *auth.Principal, ids []int64, visible []*List, out []Summary) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT l.id FROM lists l WHERE l.id = ANY($1) AND l.owner_id <> $2 AND (
		  (l.visibility = 'groups' AND EXISTS (SELECT 1 FROM list_groups lg JOIN user_groups ug ON ug.group_id=lg.group_id
		    WHERE lg.list_id=l.id AND ug.user_id=$2))
		  OR EXISTS (SELECT 1 FROM list_invitees i WHERE i.list_id=l.id AND i.user_id=$2)
		  OR EXISTS (SELECT 1 FROM role_members m JOIN roles r ON r.id=m.role_id WHERE m.list_id=l.id
		    AND NOT ('core.list.edit' = ANY(r.perms))
		    AND (m.user_id=$2 OR m.group_id IN (SELECT group_id FROM user_groups WHERE user_id=$2))))`, ids, p.UserID)
	if err != nil {
		return err
	}
	addressed, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if len(addressed) == 0 {
		return nil
	}
	rows, err = s.Pool.Query(ctx, `SELECT DISTINCT i.list_id FROM item_marks m JOIN list_items i ON i.id=m.item_id
		WHERE i.list_id = ANY($1) AND m.user_id=$2
		UNION SELECT i.list_id FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id = ANY($1) AND r.user_id=$2`, addressed, p.UserID)
	if err != nil {
		return err
	}
	marked, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	is := func(set []int64, id int64) bool {
		for _, x := range set {
			if x == id {
				return true
			}
		}
		return false
	}
	for i, l := range visible {
		if !is(addressed, l.ID) || !l.open() || out[i].Todo != nil {
			continue
		}
		def, _, _ := plugin.Type(l.Type)
		switch def.Model {
		case "", "entries":
			need := 1
			if v, _ := l.Settings["per_user_min"].(float64); int(v) > need {
				need = int(v)
			}
			if out[i].MyEntries < need {
				out[i].Todo = &Todo{Kind: "signup"}
			}
		case "dates", "survey", "poll":
			if !is(marked, l.ID) {
				kind := "answer"
				if def.Model == "poll" {
					kind = "vote"
				}
				out[i].Todo = &Todo{Kind: kind}
			}
		}
	}
	return nil
}

// MaxDuration is the longest duration in seconds (99999:59:59).
const MaxDuration = 99999*3600 + 59*60 + 59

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
		if a, isList := v.([]any); isList && len(a) == 0 {
			ok = false // no option chosen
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
		case "duration": // whole seconds, entered as h:mm or h:mm:ss
			f, isNum := v.(float64)
			if !isNum || f != math.Trunc(f) || f < 0 || f > MaxDuration {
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
			picked, err := checkPicked(c, v)
			if err != nil {
				return nil, bad
			}
			v = picked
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

// checkPicked checks the value of a select column: one option, or for Multiple
// a list of different options (kept in the order of the options).
func checkPicked(c Column, v any) (any, error) {
	if !c.Multiple {
		s, isStr := v.(string)
		if !isStr || !slices.Contains(c.Options, s) {
			return nil, errBadValue
		}
		return s, nil
	}
	var in []string
	switch x := v.(type) {
	case string: // one option sent as text
		in = []string{x}
	case []any:
		if len(x) > len(c.Options) {
			return nil, errBadValue
		}
		for _, e := range x {
			s, isStr := e.(string)
			if !isStr {
				return nil, errBadValue
			}
			in = append(in, strings.TrimSpace(s))
		}
	default:
		return nil, errBadValue
	}
	out := []any{}
	for _, o := range c.Options {
		if slices.Contains(in, o) {
			out = append(out, o)
		}
	}
	if len(out) != len(in) { // unknown or repeated options
		return nil, errBadValue
	}
	return out, nil
}

var errBadValue = errors.New("bad value")

func hasCol(cols []Column, id string) bool {
	for _, c := range cols {
		if c.ID == id {
			return true
		}
	}
	return false
}

// AddEntry adds an entry of p. The list row is locked, so limits hold
// even when many people sign up at the same moment. A full list with a
// waiting list takes the entry onto it: wait is then its place there (1, 2, …).
func (s *Service) AddEntry(ctx context.Context, p *auth.Principal, pid string, values map[string]any) (id int64, wait int, err error) {
	if p == nil {
		return 0, 0, apperr.Unauthorized("err.login_needed")
	}
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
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
		if l.EntryCount+l.Waiting >= maxEntries {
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
		waiting := false
		if err := impl.BeforeAdd(ctx, tx, plugin.EntryCheck{Settings: l.Settings, UserEntries: l.MyEntries, AllEntries: l.EntryCount, Columns: len(l.Columns)}); errors.Is(err, plugin.ErrWaitlist) {
			waiting, wait = true, l.Waiting+1
		} else if err != nil {
			return err
		}
		data, _ := json.Marshal(v)
		if err := tx.QueryRow(ctx, `INSERT INTO entries (list_id, user_id, "values", waiting) VALUES ($1,$2,$3,$4) RETURNING id`, l.ID, p.UserID, data, waiting).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lists SET updated_at=now() WHERE id=$1`, l.ID); err != nil {
			return err
		}
		if waiting {
			return audit.Log(ctx, tx, p.UserID, "entry.create", "entry", id, nil, map[string]any{"values": v, "waiting": wait})
		}
		return audit.Log(ctx, tx, p.UserID, "entry.create", "entry", id, nil, v)
	})
	return id, wait, err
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
	if !l.CanEditAll && (owner != p.UserID || !l.CanEnter) {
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
		l, old, err := s.entryForChange(ctx, tx, p, pid, eid)
		if err != nil {
			return err
		}
		if err := resetReview(ctx, tx, eid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM entries WHERE id=$1`, eid); err != nil {
			return err
		}
		if err := audit.LogList(ctx, tx, p.UserID, l.ID, "entry.delete", "entry", eid, old, nil); err != nil {
			return err
		}
		return s.moveUp(ctx, tx, p, l.ID) // a place may be free now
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
	// nr: the place in the order of the managers (only for those who see all entries)
	rows, err := s.Pool.Query(ctx, `SELECT e.id, e.user_id, u.name, CASE WHEN u.kind='deleted' THEN '' ELSE u.email END, u.kind='deleted', e."values", e.created_at, e.updated_at,
		  CASE WHEN e.waiting THEN (SELECT count(*) FROM entries w WHERE w.list_id=e.list_id AND w.waiting AND w.id <= e.id) ELSE 0 END,
		  CASE WHEN $2 AND NOT e.waiting THEN e.nr ELSE 0 END
		FROM (SELECT *, row_number() OVER (PARTITION BY waiting ORDER BY coalesce(position, id), id) nr FROM entries WHERE list_id=$1) e
		JOIN users u ON u.id=e.user_id WHERE ($2 OR e.user_id=$3) ORDER BY e.waiting, e.id`, l.ID, all, uid)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		if err := rows.Scan(&e.ID, &e.UserID, &e.Name, &e.Email, &e.Deleted, &e.Values, &e.CreatedAt, &e.UpdatedAt, &e.Waiting, &e.Nr); err != nil {
			return nil, nil, err
		}
		e.Mine = e.UserID == uid
		if anon, _ := anonymity(l); anon && !l.CanRead && !l.CanManage && !e.Mine { // anonymous list: no names for participants
			e.Name, e.Email, e.Hidden = "", "", true
		} else if l.CanRead {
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

// MoveEntry moves an entry one place up (dir -1) or down (dir 1) in the order of
// the managers (managers only). Entries on the waiting list keep their order.
func (s *Service) MoveEntry(ctx context.Context, p *auth.Principal, pid string, eid int64, dir int) error {
	if dir != -1 && dir != 1 {
		return apperr.BadRequest("err.bad_request")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.load(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		if !l.CanManage {
			return apperr.Forbidden("err.forbidden")
		}
		var key int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(position, id) FROM entries WHERE id=$1 AND list_id=$2 AND NOT waiting`, eid, l.ID).Scan(&key); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("err.not_found")
			}
			return err
		}
		q := `SELECT id, coalesce(position, id) k FROM entries WHERE list_id=$1 AND NOT waiting AND coalesce(position, id) < $2 ORDER BY k DESC LIMIT 1`
		if dir == 1 {
			q = `SELECT id, coalesce(position, id) k FROM entries WHERE list_id=$1 AND NOT waiting AND coalesce(position, id) > $2 ORDER BY k LIMIT 1`
		}
		var other, okey int64
		if err := tx.QueryRow(ctx, q, l.ID, key).Scan(&other, &okey); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // already first or last
			}
			return err
		}
		// swap the keys: they stay unique, new entries (higher id) still come at the end
		_, err = tx.Exec(ctx, `UPDATE entries SET position = CASE WHEN id=$1 THEN $4::bigint ELSE $3::bigint END WHERE id IN ($1, $2)`, eid, other, key, okey)
		return err
	})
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
		if e.Deleted {
			continue
		}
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

// keepAnonymity refuses to switch "anonymous" or "secret" off once someone
// took part: names were promised to stay hidden.
func keepAnonymity(ctx context.Context, tx pgx.Tx, l *List, next map[string]any) error {
	anon, secret := anonymity(l)
	nextSecret, _ := next["secret"].(bool)
	nextAnon, _ := next["anonymous"].(bool)
	if !(anon && !nextAnon && !nextSecret) && !(secret && !nextSecret) {
		return nil
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM entries WHERE list_id=$1)
		OR EXISTS (SELECT 1 FROM item_marks m JOIN list_items i ON i.id=m.item_id WHERE i.list_id=$1)
		OR EXISTS (SELECT 1 FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id=$1)
		OR EXISTS (SELECT 1 FROM item_comments c JOIN list_items i ON i.id=c.item_id WHERE i.list_id=$1)`, l.ID).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return apperr.Conflict("err.anonymity_kept")
	}
	return nil
}
