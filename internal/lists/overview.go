package lists

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/plugin"
)

// MaxPage is the largest (and usual) number of lists on one page of the overview.
const MaxPage = 500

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
	PublishAt  *time.Time `json:"publish_at"`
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

// OverviewFilter narrows the overview. The zero value means all lists, newest first.
type OverviewFilter struct {
	Part  string // mine (own lists or a role in them), other, or empty for both
	Text  string // part of the title, in any case
	State string // open, closed, scheduled, confirmed, or empty for all
	Todo  bool   // only lists where the caller still has to do something
	Page  int    // from 1
	Size  int    // lists on one page, 1 to MaxPage
}

func (f *OverviewFilter) check() error {
	f.Text = strings.ToLower(strings.TrimSpace(f.Text))
	f.Page = max(f.Page, 1)
	if f.Size == 0 {
		f.Size = MaxPage
	}
	okPart := f.Part == "" || f.Part == "mine" || f.Part == "other"
	okState := f.State == "" || f.State == "open" || f.State == "closed" || f.State == "scheduled" || f.State == "confirmed"
	if !okPart || !okState || f.Size < 1 || f.Size > MaxPage {
		return apperr.BadRequest("err.list_filter")
	}
	return nil
}

func (f *OverviewFilter) matches(l *List, me int64) bool {
	if mine := l.OwnerID == me || len(myRoles(l)) > 0; f.Part != "" && mine != (f.Part == "mine") {
		return false
	}
	if !strings.Contains(strings.ToLower(l.Title), f.Text) || f.Todo && !l.open() {
		return false
	}
	switch f.State {
	case "confirmed":
		return l.Review.Done()
	case "scheduled":
		return !l.Published
	case "closed":
		return l.Published && !l.open()
	case "open":
		return l.open()
	}
	return true
}

// Overview returns one page of the lists of the caller (own ones, ones with own
// entries and open ones the caller may see), newest first, and the number of
// all that match. Who may see a list is decided for every list before the
// pages are cut; the costly parts are read only for what is needed.
func (s *Service) Overview(ctx context.Context, p *auth.Principal, f OverviewFilter) ([]Summary, int, error) {
	if err := f.check(); err != nil {
		return nil, 0, err
	}
	ls, err := s.visible(ctx, p)
	if err != nil {
		return nil, 0, err
	}
	match := []*List{}
	for _, l := range ls {
		if f.matches(l, p.UserID) {
			match = append(match, l)
		}
	}
	if !f.Todo {
		out, err := s.summaries(ctx, p, cut(match, f))
		return out, len(match), err
	}
	// what is still to do: only lists addressed to the caller or with points for the caller can have something
	addressed, err := s.addressed(ctx, p, idsOf(match))
	if err != nil {
		return nil, 0, err
	}
	assigned, err := s.idSet(ctx, `SELECT DISTINCT i.list_id FROM item_assignees a JOIN list_items i ON i.id=a.item_id
		WHERE i.list_id = ANY($1) AND a.user_id=$2`, idsOf(match), p.UserID)
	if err != nil {
		return nil, 0, err
	}
	maybe := []*List{}
	for _, l := range match {
		if addressed[l.ID] || assigned[l.ID] {
			maybe = append(maybe, l)
		}
	}
	all, err := s.summaries(ctx, p, maybe)
	if err != nil {
		return nil, 0, err
	}
	out := []Summary{}
	for _, x := range all {
		if x.Todo != nil {
			out = append(out, x)
		}
	}
	return cut(out, f), len(out), nil
}

// cut returns the page of f.
func cut[T any](all []T, f OverviewFilter) []T {
	from := min((f.Page-1)*f.Size, len(all))
	return all[from:min(from+f.Size, len(all))]
}

func idsOf(ls []*List) []int64 {
	ids := make([]int64, len(ls))
	for i, l := range ls {
		ids[i] = l.ID
	}
	return ids
}

// idSet runs a query for list IDs.
func (s *Service) idSet(ctx context.Context, sql string, args ...any) (map[int64]bool, error) {
	rows, err := s.Pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	set := make(map[int64]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, err
}

// visible returns all lists the overview of the caller shows, newest first.
func (s *Service) visible(ctx context.Context, p *auth.Principal) ([]*List, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+listCols+` FROM lists l JOIN users u ON u.id=l.owner_id
		WHERE l.deleted_at IS NULL AND (l.owner_id=$1 OR $2 OR l.visibility IN ('public','authenticated')
		  OR EXISTS (SELECT 1 FROM list_groups g WHERE g.list_id=l.id AND g.group_id = ANY($3))
		  OR EXISTS (SELECT 1 FROM role_members m WHERE m.list_id=l.id AND (m.user_id=$1 OR m.group_id = ANY($3)))
		  OR EXISTS (SELECT 1 FROM entries e WHERE e.list_id=l.id AND e.user_id=$1)
		  OR EXISTS (SELECT 1 FROM list_invitees i WHERE i.list_id=l.id AND i.user_id=$1))
		ORDER BY l.updated_at DESC, l.id DESC`, p.UserID, p.Admin(), p.Groups)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*List, error) { return scanList(r) })
	if err != nil {
		return nil, err
	}
	acc, err := accessOf(ctx, s.Pool, p, 0)
	if err != nil {
		return nil, err
	}
	invited, err := s.idSet(ctx, `SELECT list_id FROM list_invitees WHERE user_id=$1`, p.UserID)
	if err != nil {
		return nil, err
	}
	var entered map[int64]bool
	if p.Guest() {
		if entered, err = s.idSet(ctx, `SELECT DISTINCT list_id FROM entries WHERE user_id=$1`, p.UserID); err != nil {
			return nil, err
		}
	}
	out := []*List{}
	for _, l := range all {
		l.setAccess(p, acc[l.ID])
		l.Invited = invited[l.ID]
		if !l.canView(p) {
			continue
		}
		// guests see only lists where they take part or were invited (public lists are found by link)
		if p.Guest() && l.OwnerID != p.UserID && !l.Invited && !entered[l.ID] {
			continue
		}
		out = append(out, l)
	}
	return out, nil
}

// summaries describes the lists for the overview of the caller.
func (s *Service) summaries(ctx context.Context, p *auth.Principal, ls []*List) ([]Summary, error) {
	out := make([]Summary, len(ls))
	if len(ls) == 0 {
		return out, nil
	}
	at := map[int64]*Summary{}
	for i, l := range ls {
		out[i] = Summary{ID: l.PublicID, Type: l.Type, Title: l.Title, Owner: l.OwnerName, Visibility: l.Visibility,
			Closed: l.Closed, Expired: l.Expired, Published: l.Published, Confirmed: l.Review.Done(), PublishAt: l.PublishAt, ClosesAt: l.ClosesAt,
			Mine: l.OwnerID == p.UserID, MyRoles: myRoles(l), UpdatedAt: l.UpdatedAt}
		at[l.ID] = &out[i]
	}
	if err := s.points(ctx, p, ls, at); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT list_id, count(*) FILTER (WHERE NOT waiting), count(*) FILTER (WHERE waiting), count(*) FILTER (WHERE user_id=$2)
		FROM entries WHERE list_id = ANY($1) GROUP BY list_id`, idsOf(ls), p.UserID)
	if err != nil {
		return nil, err
	}
	var id int64
	var placed, waiting, mine int
	if _, err := pgx.ForEachRow(rows, []any{&id, &placed, &waiting, &mine}, func() error {
		x := at[id]
		x.EntryCount, x.Waiting, x.MyEntries = placed, waiting, mine
		return nil
	}); err != nil {
		return nil, err
	}
	return out, s.todos(ctx, p, ls, out)
}

func (l *List) open() bool { return l.Published && !l.Closed && !l.Expired }

// points reads the progress of the checklists and how many points assigned to
// the caller are still open, for all of them at once.
func (s *Service) points(ctx context.Context, p *auth.Principal, ls []*List, at map[int64]*Summary) error {
	checklists := map[int64]*List{}
	ids := []int64{}
	for _, l := range ls {
		if def, _, ok := plugin.Type(l.Type); ok && def.Model == "items" {
			checklists[l.ID], ids = l, append(ids, l.ID)
			at[l.ID].Progress = &Progress{}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT i.list_id,
		  (SELECT count(*) FROM item_assignees a WHERE a.item_id=i.id), EXISTS (SELECT 1 FROM item_assignees a WHERE a.item_id=i.id AND a.user_id=$2),
		  (SELECT count(*) FROM item_marks m WHERE m.item_id=i.id), EXISTS (SELECT 1 FROM item_marks m WHERE m.item_id=i.id AND m.user_id=$2)
		FROM list_items i WHERE i.list_id = ANY($1)`, ids, p.UserID)
	if err != nil {
		return err
	}
	var id int64
	var assignees, marks int
	var assigned, mine bool
	_, err = pgx.ForEachRow(rows, []any{&id, &assignees, &assigned, &marks, &mine}, func() error {
		l, x := checklists[id], at[id]
		done, counts := pointState(needed(l), assignees, marks, mine, assignees == 0 || assigned)
		if counts {
			x.Progress.Total++
			if done {
				x.Progress.Done++
			}
		}
		if assigned && !done && !mine && l.open() {
			if x.Todo == nil {
				x.Todo = &Todo{Kind: "items"}
			}
			x.Todo.N++
		}
		return nil
	})
	return err
}

// addressed returns which of the lists are addressed to the caller: groups of
// the list, invitation, a role without edit right; same people as for reminders.
func (s *Service) addressed(ctx context.Context, p *auth.Principal, ids []int64) (map[int64]bool, error) {
	return s.idSet(ctx, `SELECT l.id FROM lists l WHERE l.id = ANY($1) AND l.owner_id <> $2 AND (
		  (l.visibility = 'groups' AND EXISTS (SELECT 1 FROM list_groups lg JOIN user_groups ug ON ug.group_id=lg.group_id
		    WHERE lg.list_id=l.id AND ug.user_id=$2))
		  OR EXISTS (SELECT 1 FROM list_invitees i WHERE i.list_id=l.id AND i.user_id=$2)
		  OR EXISTS (SELECT 1 FROM role_members m JOIN roles r ON r.id=m.role_id WHERE m.list_id=l.id
		    AND NOT ('core.list.edit' = ANY(r.perms))
		    AND (m.user_id=$2 OR m.group_id IN (SELECT group_id FROM user_groups WHERE user_id=$2))))`, ids, p.UserID)
}

// todos marks the open lists addressed to the caller where the caller has not
// reacted yet.
func (s *Service) todos(ctx context.Context, p *auth.Principal, ls []*List, out []Summary) error {
	addressed, err := s.addressed(ctx, p, idsOf(ls))
	if err != nil {
		return err
	}
	if len(addressed) == 0 {
		return nil
	}
	marked, err := s.idSet(ctx, `SELECT DISTINCT i.list_id FROM item_marks m JOIN list_items i ON i.id=m.item_id
		WHERE i.list_id = ANY($1) AND m.user_id=$2
		UNION SELECT i.list_id FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id = ANY($1) AND r.user_id=$2`, idsOf(ls), p.UserID)
	if err != nil {
		return err
	}
	for i, l := range ls {
		if !addressed[l.ID] || !l.open() || out[i].Todo != nil {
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
			if !marked[l.ID] {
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
