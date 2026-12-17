package lists

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/plugin"
)

const (
	maxItems     = 500
	maxAssignees = 50
)

// Person is someone in an item (assignee, who checked, comment author).
// Name is empty for deleted accounts; Email only for those who may read.
type Person struct {
	Name    string     `json:"name"`
	Email   string     `json:"email,omitempty"`
	At      *time.Time `json:"at,omitempty"`
	Deleted bool       `json:"deleted,omitempty"` // the account was deleted
	id      int64
}

// Comment is a comment on an item.
type Comment struct {
	ID        int64     `json:"id"`
	Author    Person    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	Mine      bool      `json:"mine"`
	CanDelete bool      `json:"can_delete"`
}

// Item is a point of a checklist.
type Item struct {
	ID          int64      `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	DueAt       *time.Time `json:"due_at"`
	Assignees   []Person   `json:"assignees"`
	Marks       int        `json:"marks"`    // how many have checked
	Checkers    []Person   `json:"checkers"` // who checked (only if the caller may see names)
	Mine        bool       `json:"mine"`     // the caller checked
	Done        bool       `json:"done"`
	ForMe       bool       `json:"for_me"` // the point applies to the caller (not assigned to others)
	MayCheck    bool       `json:"may_check"`
	Comments    []Comment  `json:"comments"`
}

// ItemsView is a checklist with its points and the progress.
type ItemsView struct {
	List   *List  `json:"list"`
	Items  []Item `json:"items"`
	Needed int    `json:"needed"` // checks per point; 0 = each person for themselves
	Done   int    `json:"done"`   // done points (for needed 0: own)
	Total  int    `json:"total"`  // points that count (for needed 0: those for the caller)
}

// ItemInput is a new or changed point.
type ItemInput struct {
	Title       string     `json:"title"`
	Description string     `json:"description"`
	DueAt       *time.Time `json:"due_at"`
	Assignees   []string   `json:"assignees"` // e-mail addresses of existing accounts
}

func needed(l *List) int {
	n, _ := l.Settings["checks_needed"].(float64)
	return int(n)
}

func (s *Service) itemList(ctx context.Context, q db.Querier, p *auth.Principal, pid string, lock bool) (*List, error) {
	l, err := s.load(ctx, q, p, pid, lock)
	if err != nil {
		return nil, err
	}
	if def, _, ok := plugin.Type(l.Type); !ok || !def.Items() {
		return nil, apperr.BadRequest("err.no_items")
	}
	return l, nil
}

func uid(p *auth.Principal) int64 {
	if p == nil {
		return 0
	}
	return p.UserID
}

// Items returns the points of a checklist with the state for the caller.
func (s *Service) Items(ctx context.Context, p *auth.Principal, pid string) (*ItemsView, error) {
	l, err := s.itemList(ctx, s.Pool, p, pid, false)
	if err != nil {
		return nil, err
	}
	return s.itemsView(ctx, s.Pool, p, l)
}

func (s *Service) itemsView(ctx context.Context, q db.Querier, p *auth.Principal, l *List) (*ItemsView, error) {
	me := uid(p)
	names := l.CanRead || l.EntriesPublic || l.CanManage
	v := &ItemsView{List: l, Items: []Item{}, Needed: needed(l)}
	rows, err := q.Query(ctx, `SELECT id, title, description, due_at FROM list_items WHERE list_id=$1 ORDER BY pos, id`, l.ID)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Item, error) {
		it := Item{Assignees: []Person{}, Checkers: []Person{}, Comments: []Comment{}}
		err := r.Scan(&it.ID, &it.Title, &it.Description, &it.DueAt)
		return it, err
	})
	if err != nil {
		return nil, err
	}
	idx := map[int64]*Item{}
	for i := range items {
		idx[items[i].ID] = &items[i]
	}
	person := func(id int64, name, email string, kind string, at *time.Time) Person {
		pp := Person{id: id, Name: name, At: at}
		if kind == "deleted" {
			pp.Name, pp.Deleted = "", true
		} else if l.CanRead {
			pp.Email = email
		}
		return pp
	}
	// assignees
	rows, err = q.Query(ctx, `SELECT a.item_id, u.id, u.name, u.email, u.kind FROM item_assignees a JOIN list_items i ON i.id=a.item_id
		JOIN users u ON u.id=a.user_id WHERE i.list_id=$1 ORDER BY lower(coalesce(nullif(u.name,''), u.email))`, l.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item, id int64
		var name, email, kind string
		if err := rows.Scan(&item, &id, &name, &email, &kind); err != nil {
			rows.Close()
			return nil, err
		}
		if it := idx[item]; it != nil {
			it.Assignees = append(it.Assignees, person(id, name, email, kind, nil))
		}
	}
	rows.Close()
	// checks
	rows, err = q.Query(ctx, `SELECT m.item_id, u.id, u.name, u.email, u.kind, m.at FROM item_marks m JOIN list_items i ON i.id=m.item_id
		JOIN users u ON u.id=m.user_id WHERE i.list_id=$1 ORDER BY m.at`, l.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item, id int64
		var name, email, kind string
		var at time.Time
		if err := rows.Scan(&item, &id, &name, &email, &kind, &at); err != nil {
			rows.Close()
			return nil, err
		}
		it := idx[item]
		if it == nil {
			continue
		}
		it.Marks++
		if id == me {
			it.Mine = true
		}
		if names || id == me {
			it.Checkers = append(it.Checkers, person(id, name, email, kind, &at))
		}
	}
	rows.Close()
	// comments
	rows, err = q.Query(ctx, `SELECT c.id, c.item_id, u.id, u.name, u.email, u.kind, c.body, c.created_at FROM item_comments c
		JOIN list_items i ON i.id=c.item_id JOIN users u ON u.id=c.user_id WHERE i.list_id=$1 ORDER BY c.id`, l.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c Comment
		var item, id int64
		var name, email, kind string
		if err := rows.Scan(&c.ID, &item, &id, &name, &email, &kind, &c.Body, &c.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if it := idx[item]; it != nil {
			c.Author = person(id, name, email, kind, nil)
			c.Mine = id == me && me != 0
			c.CanDelete = c.Mine || l.CanManage
			it.Comments = append(it.Comments, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range items {
		it := &items[i]
		assigned := false
		for _, a := range it.Assignees {
			if a.id == me {
				assigned = true
			}
		}
		it.ForMe = len(it.Assignees) == 0 || assigned
		it.MayCheck = l.CanEnter && (it.ForMe || l.CanManage)
		if v.Needed == 0 {
			it.Done = it.Mine
			if it.ForMe {
				v.Total++
				if it.Done {
					v.Done++
				}
			}
		} else {
			need := v.Needed
			if n := len(it.Assignees); n > 0 && n < need {
				need = n
			}
			it.Done = it.Marks >= need
			v.Total++
			if it.Done {
				v.Done++
			}
			// once done, only those who checked may take their check back
			if it.Done && !it.Mine {
				it.MayCheck = false
			}
		}
	}
	v.Items = items
	return v, nil
}

func (s *Service) manageItems(ctx context.Context, tx pgx.Tx, p *auth.Principal, pid string) (*List, error) {
	l, err := s.itemList(ctx, tx, p, pid, true)
	if err != nil {
		return nil, err
	}
	if !l.CanManage {
		return nil, apperr.Forbidden("err.forbidden")
	}
	return l, nil
}

func cleanItem(in *ItemInput) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	if in.Title == "" || len([]rune(in.Title)) > 200 {
		return apperr.BadRequest("err.item_title")
	}
	if len([]rune(in.Description)) > 2000 {
		return apperr.BadRequest("err.description")
	}
	if len(in.Assignees) > maxAssignees {
		return apperr.BadRequest("err.assignees")
	}
	return nil
}

func (s *Service) setAssignees(ctx context.Context, tx pgx.Tx, item int64, emails []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM item_assignees WHERE item_id=$1`, item); err != nil {
		return err
	}
	for _, e := range emails {
		email, err := auth.NormEmail(e)
		if err != nil {
			return apperr.BadRequest("err.email")
		}
		var u int64
		err = tx.QueryRow(ctx, `SELECT id FROM users WHERE email=$1 AND kind='user' AND disabled_at IS NULL`, email).Scan(&u)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.BadRequest("err.user_unknown")
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO item_assignees (item_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, item, u); err != nil {
			return err
		}
	}
	return nil
}

// SaveItem creates (id 0) or changes a point (managers).
func (s *Service) SaveItem(ctx context.Context, p *auth.Principal, pid string, id int64, in ItemInput) (int64, error) {
	if err := cleanItem(&in); err != nil {
		return 0, err
	}
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.manageItems(ctx, tx, p, pid)
		if err != nil {
			return err
		}
		action := "item.update"
		if id == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM list_items WHERE list_id=$1`, l.ID).Scan(&n); err != nil {
				return err
			}
			if n >= maxItems {
				return apperr.Conflict("err.too_many_items")
			}
			action = "item.create"
			err = tx.QueryRow(ctx, `INSERT INTO list_items (list_id, pos, title, description, due_at)
				VALUES ($1, coalesce((SELECT max(pos)+1 FROM list_items WHERE list_id=$1), 0), $2, $3, $4) RETURNING id`,
				l.ID, in.Title, in.Description, in.DueAt).Scan(&id)
		} else {
			var tag interface{ RowsAffected() int64 }
			tag, err = tx.Exec(ctx, `UPDATE list_items SET title=$3, description=$4, due_at=$5, updated_at=now() WHERE id=$1 AND list_id=$2`,
				id, l.ID, in.Title, in.Description, in.DueAt)
			if err == nil && tag.RowsAffected() == 0 {
				return apperr.NotFound("err.not_found")
			}
		}
		if err != nil {
			return err
		}
		if err := s.setAssignees(ctx, tx, id, in.Assignees); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, action, "item", id, nil, map[string]any{"list": l.ID, "title": in.Title})
	})
	return id, err
}

// DeleteItem removes a point with its checks and comments (managers).
func (s *Service) DeleteItem(ctx context.Context, p *auth.Principal, pid string, id int64) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.manageItems(ctx, tx, p, pid)
		if err != nil {
			return err
		}
		var title string
		err = tx.QueryRow(ctx, `DELETE FROM list_items WHERE id=$1 AND list_id=$2 RETURNING title`, id, l.ID).Scan(&title)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "item.delete", "item", id, map[string]any{"list": l.ID, "title": title}, nil)
	})
}

// MoveItem moves a point one place up (-1) or down (+1) (managers).
func (s *Service) MoveItem(ctx context.Context, p *auth.Principal, pid string, id int64, dir int) error {
	if dir != -1 && dir != 1 {
		return apperr.BadRequest("err.bad_request")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.manageItems(ctx, tx, p, pid)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM list_items WHERE list_id=$1 ORDER BY pos, id`, l.ID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		at := -1
		for i, x := range ids {
			if x == id {
				at = i
			}
		}
		if at < 0 {
			return apperr.NotFound("err.not_found")
		}
		to := at + dir
		if to < 0 || to >= len(ids) {
			return nil
		}
		ids[at], ids[to] = ids[to], ids[at]
		_, err = tx.Exec(ctx, `UPDATE list_items i SET pos=o.n FROM unnest($1::bigint[]) WITH ORDINALITY AS o(id, n) WHERE i.id=o.id`, ids)
		return err
	})
}

// itemFor loads a point of a list the caller may see.
func (s *Service) itemFor(ctx context.Context, tx pgx.Tx, p *auth.Principal, pid string, id int64) (*List, *Item, error) {
	l, err := s.itemList(ctx, tx, p, pid, true)
	if err != nil {
		return nil, nil, err
	}
	v, err := s.itemsView(ctx, tx, p, l)
	if err != nil {
		return nil, nil, err
	}
	for i := range v.Items {
		if v.Items[i].ID == id {
			return l, &v.Items[i], nil
		}
	}
	return nil, nil, apperr.NotFound("err.not_found")
}

// Check sets or removes the caller's check on a point.
func (s *Service) Check(ctx context.Context, p *auth.Principal, pid string, id int64, on bool) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, it, err := s.itemFor(ctx, tx, p, pid, id)
		if err != nil {
			return err
		}
		if on == it.Mine {
			return nil
		}
		if !it.MayCheck {
			if it.Done {
				return apperr.Conflict("err.item_done")
			}
			return apperr.Forbidden("err.forbidden")
		}
		if on {
			_, err = tx.Exec(ctx, `INSERT INTO item_marks (item_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, p.UserID)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM item_marks WHERE item_id=$1 AND user_id=$2`, id, p.UserID)
		}
		return err
	})
}

// AddComment adds a comment to a point (whoever may take part in the list).
func (s *Service) AddComment(ctx context.Context, p *auth.Principal, pid string, id int64, body string) (int64, error) {
	if p == nil {
		return 0, apperr.Unauthorized("err.login_needed")
	}
	body = strings.TrimSpace(body)
	if body == "" || len([]rune(body)) > 2000 {
		return 0, apperr.BadRequest("err.comment")
	}
	var cid int64
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, _, err := s.itemFor(ctx, tx, p, pid, id)
		if err != nil {
			return err
		}
		if !l.CanEnter && !l.CanManage {
			return apperr.Forbidden("err.forbidden")
		}
		return tx.QueryRow(ctx, `INSERT INTO item_comments (item_id, user_id, body) VALUES ($1,$2,$3) RETURNING id`, id, p.UserID, body).Scan(&cid)
	})
	return cid, err
}

// DeleteComment removes a comment (author or managers).
func (s *Service) DeleteComment(ctx context.Context, p *auth.Principal, pid string, cid int64) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.itemList(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		var author int64
		err = tx.QueryRow(ctx, `SELECT c.user_id FROM item_comments c JOIN list_items i ON i.id=c.item_id WHERE c.id=$1 AND i.list_id=$2`, cid, l.ID).Scan(&author)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		if author != p.UserID && !l.CanManage {
			return apperr.Forbidden("err.forbidden")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM item_comments WHERE id=$1`, cid); err != nil {
			return err
		}
		if author != p.UserID {
			return audit.Log(ctx, tx, p.UserID, "comment.delete", "comment", cid, nil, map[string]any{"list": l.ID})
		}
		return nil
	})
}
