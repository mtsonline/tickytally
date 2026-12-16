package auth

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/plugin"
)

type User struct {
	ID       int64     `json:"id"`
	Email    string    `json:"email"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind"`
	Lang     string    `json:"lang"`
	Disabled bool      `json:"disabled"`
	Groups   []int64   `json:"groups"`
	Perms    []string  `json:"perms"` // granted directly
	Created  time.Time `json:"created_at"`
}

type Group struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Members int      `json:"members"`
	Perms   []string `json:"perms"`
}

func needAdmin(p *Principal) error {
	if !p.Admin() {
		return apperr.Forbidden("err.forbidden")
	}
	return nil
}

func checkPerms(keys []string) error {
	for _, k := range keys {
		if _, ok := plugin.PermissionDef(k); !ok {
			return apperr.BadRequest("err.permission")
		}
	}
	return nil
}

// Users lists all accounts (admin).
func (s *Service) Users(ctx context.Context, p *Principal) ([]User, error) {
	if err := needAdmin(p); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT u.id, u.email, u.name, u.kind, u.lang, u.disabled_at IS NOT NULL,
		coalesce(array(SELECT group_id FROM user_groups g WHERE g.user_id=u.id ORDER BY 1), '{}'),
		coalesce(array(SELECT perm FROM grants g WHERE g.user_id=u.id ORDER BY 1), '{}'), u.created_at
		FROM users u ORDER BY u.email LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) {
		var u User
		err := r.Scan(&u.ID, &u.Email, &u.Name, &u.Kind, &u.Lang, &u.Disabled, &u.Groups, &u.Perms, &u.Created)
		return u, err
	})
}

// UserInput is what an admin sends to create or change an account.
type UserInput struct {
	Email    string   `json:"email"`
	Name     string   `json:"name"`
	Lang     string   `json:"lang"`
	Disabled bool     `json:"disabled"`
	Groups   []int64  `json:"groups"`
	Perms    []string `json:"perms"`
}

func cleanName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if len([]rune(n)) > 200 || strings.ContainsAny(n, "\r\n") {
		return "", apperr.BadRequest("err.name")
	}
	return n, nil
}

func cleanLang(l string) string {
	if l == "en" {
		return "en"
	}
	return "de"
}

// SaveUser creates (id 0) or changes an account (admin). Guests become
// full accounts when an admin saves them.
func (s *Service) SaveUser(ctx context.Context, p *Principal, id int64, in UserInput) (int64, error) {
	if err := needAdmin(p); err != nil {
		return 0, err
	}
	var err error
	if in.Name, err = cleanName(in.Name); err != nil {
		return 0, err
	}
	if err := checkPerms(in.Perms); err != nil {
		return 0, err
	}
	if id == p.UserID && (in.Disabled || !contains(in.Perms, "core.admin")) && !s.otherAdmin(ctx, p.UserID) {
		return 0, apperr.Conflict("err.last_admin")
	}
	in.Lang = cleanLang(in.Lang)
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if id == 0 {
			email, err := NormEmail(in.Email)
			if err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO users (email, name, lang) VALUES ($1,$2,$3) RETURNING id`, email, in.Name, in.Lang).Scan(&id); err != nil {
				if db.IsUniqueViolation(err) {
					return apperr.Conflict("err.email_exists")
				}
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE users SET name=$2, lang=$3, kind='user', disabled_at = CASE WHEN $4 THEN coalesce(disabled_at, now()) END WHERE id=$1`,
				id, in.Name, in.Lang, in.Disabled)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return apperr.NotFound("err.not_found")
			}
			if in.Disabled {
				if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, id); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_groups WHERE user_id=$1; `, id); err != nil {
			return err
		}
		for _, g := range in.Groups {
			if _, err := tx.Exec(ctx, `INSERT INTO user_groups (user_id, group_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, g); err != nil {
				return apperr.BadRequest("err.groups")
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM grants WHERE user_id=$1`, id); err != nil {
			return err
		}
		for _, k := range in.Perms {
			if _, err := tx.Exec(ctx, `INSERT INTO grants (perm, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, k, id); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, p.UserID, "user.save", "user", id, nil, in)
	})
	return id, err
}

func (s *Service) otherAdmin(ctx context.Context, self int64) bool {
	var n int
	_ = s.Pool.QueryRow(ctx, `SELECT count(*) FROM users u WHERE u.id<>$1 AND u.disabled_at IS NULL AND u.kind='user' AND EXISTS (
		SELECT 1 FROM grants g WHERE g.perm='core.admin' AND (g.user_id=u.id OR g.group_id IN (SELECT group_id FROM user_groups WHERE user_id=u.id)))`, self).Scan(&n)
	return n > 0
}

func contains(l []string, k string) bool {
	for _, x := range l {
		if x == k {
			return true
		}
	}
	return false
}

// Groups lists the groups. Everyone who may create lists sees names and
// ids (to choose groups for a list); permissions only admins.
func (s *Service) Groups(ctx context.Context, p *Principal) ([]Group, error) {
	if p == nil || p.Guest() {
		return nil, apperr.Forbidden("err.forbidden")
	}
	rows, err := s.Pool.Query(ctx, `SELECT g.id, g.name, (SELECT count(*) FROM user_groups u WHERE u.group_id=g.id),
		coalesce(array(SELECT perm FROM grants x WHERE x.group_id=g.id ORDER BY 1), '{}') FROM groups g ORDER BY lower(g.name) LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	gs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Group, error) {
		var g Group
		err := r.Scan(&g.ID, &g.Name, &g.Members, &g.Perms)
		return g, err
	})
	if !p.Admin() {
		for i := range gs {
			gs[i].Perms = nil
		}
	}
	return gs, err
}

// SaveGroup creates (id 0) or renames a group and sets its permissions (admin).
func (s *Service) SaveGroup(ctx context.Context, p *Principal, id int64, name string, perms []string) (int64, error) {
	if err := needAdmin(p); err != nil {
		return 0, err
	}
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 200 {
		return 0, apperr.BadRequest("err.name")
	}
	if err := checkPerms(perms); err != nil {
		return 0, err
	}
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO groups (name) VALUES ($1) RETURNING id`, name).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE groups SET name=$2 WHERE id=$1 RETURNING id`, id, name).Scan(&id)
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
		if _, err := tx.Exec(ctx, `DELETE FROM grants WHERE group_id=$1`, id); err != nil {
			return err
		}
		for _, k := range perms {
			if _, err := tx.Exec(ctx, `INSERT INTO grants (perm, group_id) VALUES ($1,$2)`, k, id); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, p.UserID, "group.save", "group", id, nil, map[string]any{"name": name, "perms": perms})
	})
	return id, err
}

// DeleteGroup removes a group (admin). Lists shared only with it are then
// visible to their owners and admins only.
func (s *Service) DeleteGroup(ctx context.Context, p *Principal, id int64) error {
	if err := needAdmin(p); err != nil {
		return err
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM groups WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("err.not_found")
		}
		return audit.Log(ctx, tx, p.UserID, "group.delete", "group", id, nil, nil)
	})
}

// UpdateProfile changes the own name and language.
func (s *Service) UpdateProfile(ctx context.Context, p *Principal, name, lang string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `UPDATE users SET name=$2, lang=$3 WHERE id=$1`, p.UserID, name, cleanLang(lang))
	return err
}

type KeyInfo struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Created  time.Time  `json:"created_at"`
	LastUsed *time.Time `json:"last_used"`
}

// Passkeys lists the own passkeys.
func (s *Service) Passkeys(ctx context.Context, p *Principal) ([]map[string]any, error) {
	rows, err := s.Pool.Query(ctx, `SELECT encode(id,'hex'), name, created_at, last_used FROM passkeys WHERE user_id=$1 ORDER BY created_at`, p.UserID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (map[string]any, error) {
		var id, name string
		var c time.Time
		var l *time.Time
		err := r.Scan(&id, &name, &c, &l)
		return map[string]any{"id": id, "name": name, "created_at": c, "last_used": l}, err
	})
}

// DeletePasskey removes an own passkey.
func (s *Service) DeletePasskey(ctx context.Context, p *Principal, hexID string) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM passkeys WHERE user_id=$1 AND encode(id,'hex')=$2`, p.UserID, hexID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("err.not_found")
		}
		return audit.Log(ctx, tx, p.UserID, "passkey.delete", "user", p.UserID, nil, nil)
	})
}

// APIKeys lists the own API keys.
func (s *Service) APIKeys(ctx context.Context, p *Principal) ([]KeyInfo, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id, name, created_at, last_used FROM api_keys WHERE user_id=$1 ORDER BY id`, p.UserID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[KeyInfo])
}

// DeleteAPIKey removes an own API key.
func (s *Service) DeleteAPIKey(ctx context.Context, p *Principal, id int64) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM api_keys WHERE user_id=$1 AND id=$2`, p.UserID, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("err.not_found")
		}
		return audit.Log(ctx, tx, p.UserID, "apikey.delete", "api_key", id, nil, nil)
	})
}

// Bootstrap creates or promotes an administrator (command line, first start).
func (s *Service) Bootstrap(ctx context.Context, email, name string) (int64, error) {
	email, err := NormEmail(email)
	if err != nil {
		return 0, errors.New("invalid e-mail address")
	}
	var id int64
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO users (email, name) VALUES ($1,$2)
			ON CONFLICT (email) DO UPDATE SET kind='user', disabled_at=NULL RETURNING id`, email, name).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO grants (perm, user_id) VALUES ('core.admin',$1) ON CONFLICT DO NOTHING`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, 0, "user.bootstrap_admin", "user", id, nil, map[string]any{"email": email})
	})
	return id, err
}
