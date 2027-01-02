package auth

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/mailtpl"
	"github.com/mtsonline/tickytally/internal/push"
)

// Limits for private groups.
const (
	MaxOwnGroups     = 50  // per person
	MaxGroupMembers  = 200 // per group
	MaxAddedPerDay   = 100 // new members (each gets a mail) per person and day
	permOwnGroups    = "core.groups.own"
	auditMemberAdded = "mygroup.member_add"
)

// GroupMember is a person in a private group, as its owner sees it.
type GroupMember struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// MyGroup is a private group of the caller.
type MyGroup struct {
	ID      int64         `json:"id"`
	Name    string        `json:"name"`
	Members []GroupMember `json:"members"`
}

// Membership is a private group of someone else that the caller is in.
type Membership struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Owner string `json:"owner"`
}

// MyGroups lists the caller's private groups with their members. Owners
// whose permission was taken away still see and can delete them.
func (s *Service) MyGroups(ctx context.Context, p *Principal) ([]MyGroup, error) {
	if p == nil || p.Guest() {
		return nil, apperr.Forbidden("err.forbidden")
	}
	rows, err := s.Pool.Query(ctx, `SELECT g.id, g.name, coalesce(u.email, ''), coalesce(u.name, '') FROM groups g
		LEFT JOIN user_groups ug ON ug.group_id=g.id LEFT JOIN users u ON u.id=ug.user_id AND u.kind <> 'deleted'
		WHERE g.owner_id=$1 ORDER BY lower(g.name), g.id, u.email`, p.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MyGroup{}
	for rows.Next() {
		var id int64
		var name string
		var m GroupMember
		if err := rows.Scan(&id, &name, &m.Email, &m.Name); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != id {
			out = append(out, MyGroup{ID: id, Name: name, Members: []GroupMember{}})
		}
		if m.Email != "" {
			out[len(out)-1].Members = append(out[len(out)-1].Members, m)
		}
	}
	return out, rows.Err()
}

// Memberships lists the private groups of others that the caller is in.
func (s *Service) Memberships(ctx context.Context, p *Principal) ([]Membership, error) {
	if p == nil {
		return nil, apperr.Unauthorized("err.login_needed")
	}
	rows, err := s.Pool.Query(ctx, `SELECT g.id, g.name, CASE WHEN o.kind='deleted' THEN '' ELSE coalesce(nullif(o.name,''), o.email) END
		FROM user_groups ug JOIN groups g ON g.id=ug.group_id JOIN users o ON o.id=g.owner_id
		WHERE ug.user_id=$1 AND g.owner_id <> $1 ORDER BY lower(g.name), g.id`, p.UserID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Membership, error) {
		var m Membership
		return m, r.Scan(&m.ID, &m.Name, &m.Owner)
	})
}

// SaveMyGroup creates (id 0) or changes a private group: name and the full
// list of members. Unknown addresses get a restricted account (they only
// see lists shared with them and public lists). New members get a mail.
func (s *Service) SaveMyGroup(ctx context.Context, p *Principal, id int64, name string, members []GroupMember) (int64, error) {
	if !p.Has(permOwnGroups) {
		return 0, apperr.Forbidden("err.forbidden")
	}
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return 0, apperr.BadRequest("err.name")
	}
	if len(members) > MaxGroupMembers {
		return 0, apperr.BadRequest("err.group_too_big")
	}
	want := map[string]string{} // email -> name
	var order []string
	for _, m := range members {
		email, err := NormEmail(m.Email)
		if err != nil {
			return 0, err
		}
		n := strings.Join(strings.Fields(m.Name), " ")
		if utf8.RuneCountInString(n) > 200 {
			return 0, apperr.BadRequest("err.name")
		}
		if _, dup := want[email]; !dup {
			order = append(order, email)
		}
		want[email] = n
	}
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		// one person's groups are changed one after the other (limits stay exact)
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id=$1 FOR UPDATE`, p.UserID); err != nil {
			return err
		}
		var err error
		if id == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM groups WHERE owner_id=$1`, p.UserID).Scan(&n); err != nil {
				return err
			}
			if n >= MaxOwnGroups {
				return apperr.Conflict("err.too_many_groups")
			}
			err = tx.QueryRow(ctx, `INSERT INTO groups (name, owner_id) VALUES ($1,$2) RETURNING id`, name, p.UserID).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE groups SET name=$2 WHERE id=$1 AND owner_id=$3 RETURNING id`, id, name, p.UserID).Scan(&id)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.not_found")
		}
		if db.IsUniqueViolation(err) {
			return apperr.Conflict("err.group_exists")
		}
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT u.email FROM user_groups ug JOIN users u ON u.id=ug.user_id WHERE ug.group_id=$1`, id)
		if err != nil {
			return err
		}
		before, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		var added []string
		for _, e := range order {
			if !slices.Contains(before, e) {
				added = append(added, e)
			}
		}
		var removed []string
		for _, e := range before {
			if _, ok := want[e]; !ok {
				removed = append(removed, e)
			}
		}
		if len(added) > 0 {
			// unknown addresses get an account, which stays; the answer is the same for known ones
			if p.Expiring() {
				return apperr.Forbidden("err.api_key_lasting")
			}
			var today int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_id=$1 AND action=$2 AND at > now() - interval '1 day'`,
				p.UserID, auditMemberAdded).Scan(&today); err != nil {
				return err
			}
			if today+len(added) > MaxAddedPerDay {
				return apperr.Conflict("err.too_many_added")
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_groups ug USING users u WHERE ug.group_id=$1 AND u.id=ug.user_id AND u.email = ANY($2)`, id, removed); err != nil {
			return err
		}
		link := s.BaseURL.String() + "/#/"
		owner := p.Name
		if owner == "" {
			owner = p.Email
		}
		for _, e := range added {
			var uid int64
			var lang, kind string
			var disabled bool
			err := tx.QueryRow(ctx, `SELECT id, lang, kind, disabled_at IS NOT NULL FROM users WHERE email=$1`, e).Scan(&uid, &lang, &kind, &disabled)
			if errors.Is(err, pgx.ErrNoRows) {
				lang = p.Lang
				err = tx.QueryRow(ctx, `INSERT INTO users (email, name, kind, lang) VALUES ($1,$2,'guest',$3) RETURNING id`, e, want[e], lang).Scan(&uid)
				if err == nil {
					err = audit.Log(ctx, tx, p.UserID, "user.create_guest", "user", uid, nil, map[string]any{"group": id})
				}
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO user_groups (user_id, group_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, uid, id); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, p.UserID, auditMemberAdded, "group", id, nil, map[string]any{"user": uid}); err != nil {
				return err
			}
			if uid == p.UserID || disabled || kind == "deleted" {
				continue // no mail; the answer is the same, so nobody learns about other accounts
			}
			subj, body, err := mailtpl.Render(ctx, tx, "group_added", lang, e, map[string]string{"owner": owner, "group": name, "email": e, "link": link})
			if err != nil {
				return err
			}
			if err := push.Notify(ctx, tx, e, subj, body, link, ""); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, p.UserID, "mygroup.save", "group", id, nil, map[string]any{"name": name, "added": len(added), "removed": len(removed)})
	})
	return id, err
}

// DeleteMyGroup removes a private group of the caller. Lists shared only
// with it are then visible to their owners and managers only.
func (s *Service) DeleteMyGroup(ctx context.Context, p *Principal, id int64) error {
	if p == nil || p.Guest() {
		return apperr.Forbidden("err.forbidden")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM groups WHERE id=$1 AND owner_id=$2`, id, p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("err.not_found")
		}
		return audit.Log(ctx, tx, p.UserID, "mygroup.delete", "group", id, nil, nil)
	})
}

// LeaveGroup takes the caller out of someone else's private group.
func (s *Service) LeaveGroup(ctx context.Context, p *Principal, id int64) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM user_groups ug USING groups g WHERE ug.group_id=$1 AND ug.user_id=$2 AND g.id=ug.group_id AND g.owner_id IS NOT NULL`, id, p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("err.not_found")
		}
		return audit.Log(ctx, tx, p.UserID, "mygroup.leave", "group", id, nil, nil)
	})
}

// GroupUsable tells whether the caller may share a list with the group or
// give it a role: shared groups always, private groups only their owner
// (and admins).
func GroupUsable(ctx context.Context, q db.Querier, p *Principal, gid int64) (bool, error) {
	var owner *int64
	err := q.QueryRow(ctx, `SELECT owner_id FROM groups WHERE id=$1`, gid).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return owner == nil || p.Admin() || (p != nil && *owner == p.UserID), nil
}
