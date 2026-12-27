package auth

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/plugin"
)

// Role bundles permissions. Rights exist only through roles: global roles
// for the whole app, list roles inside one list (as a template for all
// lists, or as an own role of one list).
type Role struct {
	ID      int64    `json:"id"`
	Builtin string   `json:"builtin,omitempty"` // admin, everyone, co_manage, view
	Name    string   `json:"name"`              // empty for built-in roles (translated in the frontend)
	Scope   string   `json:"scope"`             // global | list
	ListID  *int64   `json:"-"`
	Perms   []string `json:"perms"`
	Members int      `json:"members"`
}

// RoleInput is what an admin sends for a global role or a list template.
type RoleInput struct {
	Name  string   `json:"name"`
	Scope string   `json:"scope"`
	Perms []string `json:"perms"`
}

// ListPerms are all permissions that apply inside a list.
func ListPerms() []string {
	out := []string{}
	for _, d := range plugin.Permissions() {
		if d.List() {
			out = append(out, d.Key)
		}
	}
	return out
}

// CheckPerms validates permission keys for a role of the given scope.
func CheckPerms(keys []string, scope string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, k := range keys {
		d, ok := plugin.PermissionDef(k)
		if !ok || d.List() != (scope == "list") {
			return nil, apperr.BadRequest("err.permission")
		}
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out, nil
}

// CleanRoleName trims a role name (1 to 100 characters, one line).
func CleanRoleName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 100 || strings.ContainsAny(name, "\r\n") {
		return "", apperr.BadRequest("err.role_name")
	}
	return name, nil
}

// EnsureRoles creates the built-in roles on the first start. Later changes
// by admins are kept (only missing roles are added).
func (s *Service) EnsureRoles(ctx context.Context) error {
	everyone := []string{}
	for _, d := range plugin.Permissions() {
		if d.Default {
			everyone = append(everyone, d.Key)
		}
	}
	builtin := []struct {
		key, scope string
		perms      []string
	}{
		{"admin", "global", []string{"core.admin"}},
		{"everyone", "global", everyone},
		{"co_manage", "list", []string{"core.entries.edit", "core.entries.read", "core.list.edit", "core.review.send"}},
		{"view", "list", []string{"core.entries.read"}},
	}
	for _, b := range builtin {
		if _, err := s.Pool.Exec(ctx, `INSERT INTO roles (builtin, scope, perms) VALUES ($1,$2,$3) ON CONFLICT (builtin) DO NOTHING`,
			b.key, b.scope, b.perms); err != nil {
			return err
		}
	}
	return nil
}

// Roles lists the global roles and the list templates (admin).
func (s *Service) Roles(ctx context.Context, p *Principal) ([]Role, error) {
	if err := needAdmin(p); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT r.id, coalesce(r.builtin,''), r.name, r.scope, r.list_id, r.perms,
		(SELECT count(*) FROM role_members m WHERE m.role_id=r.id)
		FROM roles r WHERE r.list_id IS NULL ORDER BY r.scope, r.builtin NULLS LAST, lower(r.name)`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Role])
}

// SaveRole creates (id 0) or changes a global role or a list template (admin).
// The admin role always keeps exactly core.admin.
func (s *Service) SaveRole(ctx context.Context, p *Principal, id int64, in RoleInput) (int64, error) {
	if err := needAdmin(p); err != nil {
		return 0, err
	}
	err := s.adminTx(ctx, func(tx pgx.Tx) error {
		var builtin, scope string
		if id != 0 {
			err := tx.QueryRow(ctx, `SELECT coalesce(builtin,''), scope FROM roles WHERE id=$1 AND list_id IS NULL FOR UPDATE`, id).Scan(&builtin, &scope)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("err.not_found")
			}
			if err != nil {
				return err
			}
			in.Scope = scope // the scope of a role never changes
		} else if in.Scope != "global" && in.Scope != "list" {
			return apperr.BadRequest("err.permission")
		}
		perms, err := CheckPerms(in.Perms, in.Scope)
		if err != nil {
			return err
		}
		if builtin == "admin" && !slices.Equal(perms, []string{"core.admin"}) {
			return apperr.Conflict("err.role_builtin")
		}
		name := ""
		if builtin == "" {
			if name, err = CleanRoleName(in.Name); err != nil {
				return err
			}
		}
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO roles (name, scope, perms) VALUES ($1,$2,$3) RETURNING id`, name, in.Scope, perms).Scan(&id)
		} else {
			_, err = tx.Exec(ctx, `UPDATE roles SET name=$2, perms=$3 WHERE id=$1`, id, name, perms)
		}
		if err != nil {
			return err
		}
		// nobody may take away the last way to administer the app
		if !hasAdmin(ctx, tx) {
			return apperr.Conflict("err.last_admin")
		}
		return audit.Log(ctx, tx, p.UserID, "role.save", "role", id, nil, map[string]any{"name": name, "scope": in.Scope, "perms": perms})
	})
	return id, err
}

// DeleteRole removes a global role or list template (admin), together with
// all its assignments. Built-in roles stay.
func (s *Service) DeleteRole(ctx context.Context, p *Principal, id int64) error {
	if err := needAdmin(p); err != nil {
		return err
	}
	return s.adminTx(ctx, func(tx pgx.Tx) error {
		var builtin string
		err := tx.QueryRow(ctx, `DELETE FROM roles WHERE id=$1 AND list_id IS NULL RETURNING coalesce(builtin,'')`, id).Scan(&builtin)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		if builtin != "" {
			return apperr.Conflict("err.role_builtin")
		}
		if !hasAdmin(ctx, tx) {
			return apperr.Conflict("err.last_admin")
		}
		return audit.Log(ctx, tx, p.UserID, "role.delete", "role", id, nil, nil)
	})
}

// activeAdmin: the account u is active, a full account and has core.admin.
const activeAdmin = `u.disabled_at IS NULL AND u.kind='user' AND EXISTS (
		SELECT 1 FROM role_members m JOIN roles r ON r.id=m.role_id
		WHERE m.list_id IS NULL AND r.scope='global' AND 'core.admin' = ANY(r.perms)
		  AND (m.user_id=u.id OR m.group_id IN (SELECT group_id FROM user_groups WHERE user_id=u.id)))`

// hasAdmin reports whether an active full account still has core.admin.
func hasAdmin(ctx context.Context, q db.Querier) bool {
	var ok bool
	_ = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users u WHERE `+activeAdmin+`)`).Scan(&ok)
	return ok
}

// setGlobalRoles replaces the global roles of a user or a group.
func setGlobalRoles(ctx context.Context, tx pgx.Tx, col string, id int64, roles []int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM role_members WHERE list_id IS NULL AND `+col+`=$1`, id); err != nil {
		return err
	}
	for _, r := range roles {
		tag, err := tx.Exec(ctx, `INSERT INTO role_members (role_id, `+col+`)
			SELECT id, $2 FROM roles WHERE id=$1 AND scope='global' AND coalesce(builtin,'') <> 'everyone' ON CONFLICT DO NOTHING`, r, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var dup bool
			_ = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role_members WHERE role_id=$1 AND list_id IS NULL AND `+col+`=$2)`, r, id).Scan(&dup)
			if !dup {
				return apperr.BadRequest("err.roles")
			}
		}
	}
	return nil
}
