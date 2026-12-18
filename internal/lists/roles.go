package lists

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
)

// ListRole is a role that can be given in a list: a template of the admins
// (for all lists) or an own role of this list.
type ListRole struct {
	ID      int64    `json:"id"`
	Builtin string   `json:"builtin,omitempty"`
	Name    string   `json:"name"`
	Perms   []string `json:"perms"`
	Own     bool     `json:"own"` // own role of this list (can be changed here)
}

// Member is a person or a group with a role in a list.
type Member struct {
	ID         int64  `json:"id"`
	RoleID     int64  `json:"role_id"`
	UserID     *int64 `json:"user_id,omitempty"`
	GroupID    *int64 `json:"group_id,omitempty"`
	Name       string `json:"name"`            // person or group
	Email      string `json:"email,omitempty"` // persons only
	Assignable bool   `json:"assignable"`      // the caller may remove it
}

// RolesView is what the role page of a list shows.
type RolesView struct {
	Roles   []ListRole `json:"roles"`
	Members []Member   `json:"members"`
	Perms   []string   `json:"perms"` // permissions the caller may hand out here
}

// MemberInput adds a person (by e-mail) or a group to a role.
type MemberInput struct {
	RoleID  int64  `json:"role_id"`
	Email   string `json:"email"`
	GroupID int64  `json:"group_id"`
	Notify  *bool  `json:"notify"` // tell the person or the group members (default true)
}

// covers reports that the caller holds every permission in perms here:
// nobody hands out more than they have.
func (l *List) covers(perms []string) bool {
	for _, k := range perms {
		if !l.has(k) {
			return false
		}
	}
	return true
}

func (s *Service) rolesList(ctx context.Context, q db.Querier, p *auth.Principal, pid string, lock bool) (*List, error) {
	l, err := s.load(ctx, q, p, pid, lock)
	if err != nil {
		return nil, err
	}
	if !l.CanRoles {
		return nil, apperr.Forbidden("err.forbidden")
	}
	return l, nil
}

// Roles returns the roles and members of a list (core.list.roles).
func (s *Service) Roles(ctx context.Context, p *auth.Principal, pid string) (*RolesView, error) {
	l, err := s.rolesList(ctx, s.Pool, p, pid, false)
	if err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, coalesce(builtin,''), name, perms, list_id IS NOT NULL FROM roles
		WHERE scope='list' AND (list_id IS NULL OR list_id=$1) ORDER BY list_id NULLS FIRST, builtin NULLS LAST, lower(name)`, l.ID)
	if err != nil {
		return nil, err
	}
	roles, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ListRole])
	if err != nil {
		return nil, err
	}
	perms := map[int64][]string{}
	for _, r := range roles {
		perms[r.ID] = r.Perms
	}
	rows, err = s.Pool.Query(ctx, `SELECT m.id, m.role_id, m.user_id, m.group_id, coalesce(nullif(u.name,''), u.email, g.name), coalesce(u.email,''), false
		FROM role_members m LEFT JOIN users u ON u.id=m.user_id LEFT JOIN groups g ON g.id=m.group_id
		WHERE m.list_id=$1 ORDER BY lower(coalesce(nullif(u.name,''), u.email, g.name))`, l.ID)
	if err != nil {
		return nil, err
	}
	members, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Member])
	if err != nil {
		return nil, err
	}
	for i := range members {
		members[i].Assignable = l.covers(perms[members[i].RoleID])
	}
	return &RolesView{Roles: roles, Members: members, Perms: l.Perms}, nil
}

// SaveRole creates (id 0) or changes an own role of the list.
func (s *Service) SaveRole(ctx context.Context, p *auth.Principal, pid string, id int64, in auth.RoleInput) (int64, error) {
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.rolesList(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		name, err := auth.CleanRoleName(in.Name)
		if err != nil {
			return err
		}
		perms, err := auth.CheckPerms(in.Perms, "list")
		if err != nil {
			return err
		}
		if !l.covers(perms) {
			return apperr.Forbidden("err.role_perms")
		}
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO roles (name, scope, list_id, perms) VALUES ($1,'list',$2,$3) RETURNING id`, name, l.ID, perms).Scan(&id)
		} else {
			var old []string
			err = tx.QueryRow(ctx, `SELECT perms FROM roles WHERE id=$1 AND list_id=$2 FOR UPDATE`, id, l.ID).Scan(&old)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("err.not_found")
			}
			if err == nil && !l.covers(old) {
				return apperr.Forbidden("err.role_perms")
			}
			if err == nil {
				_, err = tx.Exec(ctx, `UPDATE roles SET name=$2, perms=$3 WHERE id=$1`, id, name, perms)
			}
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "list.role_save", "role", id, nil, map[string]any{"list": l.ID, "name": name, "perms": perms})
	})
	return id, err
}

// DeleteRole removes an own role of the list with its members.
func (s *Service) DeleteRole(ctx context.Context, p *auth.Principal, pid string, id int64) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.rolesList(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		var perms []string
		err = tx.QueryRow(ctx, `SELECT perms FROM roles WHERE id=$1 AND list_id=$2 FOR UPDATE`, id, l.ID).Scan(&perms)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		if !l.covers(perms) {
			return apperr.Forbidden("err.role_perms")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM roles WHERE id=$1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "list.role_delete", "role", id, map[string]any{"list": l.ID, "perms": perms}, nil)
	})
}

// AddMember gives a person (existing full account, by e-mail) or a group a
// role in the list.
func (s *Service) AddMember(ctx context.Context, p *auth.Principal, pid string, in MemberInput) (int64, error) {
	var id int64
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.rolesList(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		var perms []string
		err = tx.QueryRow(ctx, `SELECT perms FROM roles WHERE id=$1 AND scope='list' AND (list_id IS NULL OR list_id=$2)`, in.RoleID, l.ID).Scan(&perms)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.BadRequest("err.roles")
		}
		if err != nil {
			return err
		}
		if !l.covers(perms) {
			return apperr.Forbidden("err.role_perms")
		}
		var uid, gid *int64
		switch {
		case in.Email != "" && in.GroupID == 0:
			email, err := auth.NormEmail(in.Email)
			if err != nil {
				return err
			}
			var u int64
			err = tx.QueryRow(ctx, `SELECT id FROM users WHERE email=$1 AND kind='user' AND disabled_at IS NULL`, email).Scan(&u)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.BadRequest("err.user_unknown")
			}
			if err != nil {
				return err
			}
			uid = &u
		case in.Email == "" && in.GroupID != 0:
			ok, err := auth.GroupUsable(ctx, tx, p, in.GroupID)
			if err != nil {
				return err
			}
			if !ok {
				return apperr.BadRequest("err.groups")
			}
			gid = &in.GroupID
		default:
			return apperr.BadRequest("err.member")
		}
		err = tx.QueryRow(ctx, `INSERT INTO role_members (role_id, list_id, user_id, group_id) VALUES ($1,$2,$3,$4) RETURNING id`,
			in.RoleID, l.ID, uid, gid).Scan(&id)
		if db.IsUniqueViolation(err) {
			return apperr.Conflict("err.member_exists")
		}
		if err != nil {
			if db.IsForeignKeyViolation(err) {
				return apperr.BadRequest("err.groups")
			}
			return err
		}
		if notifyOn(in.Notify) {
			var users, groups []int64
			if uid != nil {
				users = []int64{*uid}
			}
			if gid != nil {
				groups = []int64{*gid}
			}
			if _, err := s.notifyAddedByID(ctx, tx, p, l.ID, users, groups); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, p.UserID, "list.member_add", "role_member", id, nil, map[string]any{"list": l.ID, "role": in.RoleID, "user": uid, "group": gid})
	})
	return id, err
}

// DeleteMember takes a role away again.
func (s *Service) DeleteMember(ctx context.Context, p *auth.Principal, pid string, id int64) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.rolesList(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		var perms []string
		var role int64
		err = tx.QueryRow(ctx, `SELECT r.id, r.perms FROM role_members m JOIN roles r ON r.id=m.role_id WHERE m.id=$1 AND m.list_id=$2`, id, l.ID).Scan(&role, &perms)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		if !l.covers(perms) {
			return apperr.Forbidden("err.role_perms")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM role_members WHERE id=$1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "list.member_delete", "role_member", id, map[string]any{"list": l.ID, "role": role}, nil)
	})
}
