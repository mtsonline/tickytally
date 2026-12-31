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
	"github.com/mtsonline/tickytally/internal/mailtpl"
)

type User struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Username  string    `json:"username"` // optional ("" = none)
	Kind      string    `json:"kind"`
	Lang      string    `json:"lang"`
	Disabled  bool      `json:"disabled"`
	Groups    []int64   `json:"groups"`
	Roles     []int64   `json:"roles"` // global roles given directly
	Created   time.Time `json:"created_at"`
	Confirmed bool      `json:"confirmed"` // has logged in at least once
}

// syncedGroup (SQL on groups g): the group comes from the directory (LDAP) or
// from the groups claim of OpenID Connect, and that is on; its name and
// members are then set from there only.
const syncedGroup = `coalesce(g.external_source = 'ldap' AND (SELECT enabled FROM directory_settings)
	OR g.external_source = 'oidc' AND (SELECT oidc_enabled AND oidc_claim_groups <> '' FROM login_settings), false)`

type Group struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Members int     `json:"members"`
	Roles   []int64 `json:"roles,omitempty"`  // global roles of the group (admins only)
	Private bool    `json:"private"`          // created by a person for themselves
	Synced  bool    `json:"synced"`           // from the directory or OIDC: name and members are set from there
	Source  string  `json:"source,omitempty"` // ldap or oidc (while Synced)
	Owner   string  `json:"owner,omitempty"`  // of a private group (admins only)
}

func needAdmin(p *Principal) error {
	if !p.Admin() {
		return apperr.Forbidden("err.forbidden")
	}
	return nil
}

// Users lists all accounts (admin).
func (s *Service) Users(ctx context.Context, p *Principal) ([]User, error) {
	if err := needAdmin(p); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT u.id, u.email, u.name, coalesce(u.username, ''), u.kind, u.lang, u.disabled_at IS NOT NULL,
		coalesce(array(SELECT group_id FROM user_groups g WHERE g.user_id=u.id ORDER BY 1), '{}'),
		coalesce(array(SELECT role_id FROM role_members m WHERE m.user_id=u.id AND m.list_id IS NULL ORDER BY 1), '{}'), u.created_at, u.confirmed_at IS NOT NULL
		FROM users u ORDER BY u.email LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (User, error) {
		var u User
		err := r.Scan(&u.ID, &u.Email, &u.Name, &u.Username, &u.Kind, &u.Lang, &u.Disabled, &u.Groups, &u.Roles, &u.Created, &u.Confirmed)
		return u, err
	})
}

// UserInput is what an admin sends to create or change an account.
type UserInput struct {
	Email    string  `json:"email"`
	Name     string  `json:"name"`
	Username *string `json:"username,omitempty"` // missing: keep; "": remove
	Lang     string  `json:"lang"`
	Disabled bool    `json:"disabled"`
	Groups   []int64 `json:"groups"`
	Roles    []int64 `json:"roles"` // global roles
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
	in.Lang = cleanLang(in.Lang)
	if in.Username != nil {
		v, ok := ValidUsername(*in.Username)
		if !ok {
			return 0, apperr.BadRequest("err.username")
		}
		in.Username = &v
	}
	err = s.adminTx(ctx, func(tx pgx.Tx) error {
		created := false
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
			created = true
		} else {
			// what an admin decides counts from now on: the sync no longer takes back a lock of its own
			if _, err := tx.Exec(ctx, `UPDATE user_identities i SET sync_disabled=false FROM users u WHERE i.user_id=$1 AND u.id=$1 AND i.sync_disabled
				AND (u.disabled_at IS NOT NULL) <> $2`, id, in.Disabled); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE users SET name=$2, lang=$3, kind='user', disabled_at = CASE WHEN $4 THEN coalesce(disabled_at, now()) END WHERE id=$1 AND kind <> 'deleted'`,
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
		if in.Username != nil {
			if _, err := tx.Exec(ctx, `UPDATE users SET username=nullif($2,'') WHERE id=$1`, id, *in.Username); err != nil {
				if db.IsUniqueViolation(err) {
					return apperr.Conflict("err.username_taken")
				}
				return err
			}
		}
		// only shared groups: private groups are kept as their owners set them
		// groups from the directory are kept as the sync sets them (while it is on)
		if _, err := tx.Exec(ctx, `DELETE FROM user_groups ug USING groups g WHERE ug.user_id=$1 AND g.id=ug.group_id AND g.owner_id IS NULL
			AND NOT (`+syncedGroup+`)`, id); err != nil {
			return err
		}
		for _, g := range in.Groups {
			tag, err := tx.Exec(ctx, `INSERT INTO user_groups (user_id, group_id) SELECT $1, g.id FROM groups g WHERE g.id=$2 AND g.owner_id IS NULL
				AND NOT (`+syncedGroup+`) ON CONFLICT DO NOTHING`, id, g)
			if err != nil {
				return apperr.BadRequest("err.groups")
			}
			if tag.RowsAffected() == 0 {
				var private bool
				if e := tx.QueryRow(ctx, `SELECT owner_id IS NOT NULL FROM groups WHERE id=$1`, g).Scan(&private); e != nil || private {
					return apperr.BadRequest("err.groups") // unknown, or private (a synced group is simply left as it is)
				}
			}
		}
		if err := setGlobalRoles(ctx, tx, "user_id", id, in.Roles); err != nil {
			return err
		}
		if !hasAdmin(ctx, tx) {
			return apperr.Conflict("err.last_admin")
		}
		if created && !in.Disabled {
			if err := s.sendWelcome(ctx, tx, id); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, p.UserID, "user.save", "user", id, nil, in)
	})
	return id, err
}

// Groups lists the groups. Everyone who may create lists sees names and
// ids (to choose groups for a list); roles only admins.
func (s *Service) Groups(ctx context.Context, p *Principal) ([]Group, error) {
	if p == nil || p.Guest() {
		return nil, apperr.Forbidden("err.forbidden")
	}
	rows, err := s.Pool.Query(ctx, `SELECT g.id, g.name, (SELECT count(*) FROM user_groups u WHERE u.group_id=g.id),
		coalesce(array(SELECT role_id FROM role_members m WHERE m.group_id=g.id AND m.list_id IS NULL ORDER BY 1), '{}'),
		g.owner_id IS NOT NULL, coalesce(nullif(o.name,''), o.email, ''), `+syncedGroup+`, coalesce(g.external_source, '')
		FROM groups g LEFT JOIN users o ON o.id=g.owner_id
		WHERE g.owner_id IS NULL OR g.owner_id=$1 OR $2 ORDER BY g.owner_id IS NOT NULL, lower(g.name) LIMIT 5000`, p.UserID, p.Admin())
	if err != nil {
		return nil, err
	}
	gs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Group, error) {
		var g Group
		err := r.Scan(&g.ID, &g.Name, &g.Members, &g.Roles, &g.Private, &g.Owner, &g.Synced, &g.Source)
		if !g.Synced {
			g.Source = ""
		}
		return g, err
	})
	if !p.Admin() {
		for i := range gs {
			gs[i].Roles, gs[i].Owner = nil, ""
		}
	}
	return gs, err
}

// SaveGroup creates (id 0) or renames a group and sets its global roles (admin).
func (s *Service) SaveGroup(ctx context.Context, p *Principal, id int64, name string, roles []int64) (int64, error) {
	if err := needAdmin(p); err != nil {
		return 0, err
	}
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 200 {
		return 0, apperr.BadRequest("err.name")
	}
	err := s.adminTx(ctx, func(tx pgx.Tx) error {
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO groups (name) VALUES ($1) RETURNING id`, name).Scan(&id)
		} else {
			// a group from the directory keeps its name; its roles can be changed
			var synced bool
			if e := tx.QueryRow(ctx, `SELECT `+syncedGroup+` FROM groups g WHERE g.id=$1 AND g.name <> $2`, id, name).Scan(&synced); e == nil && synced {
				return apperr.Conflict("err.group_synced")
			}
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
		var private bool
		if err := tx.QueryRow(ctx, `SELECT owner_id IS NOT NULL FROM groups WHERE id=$1`, id).Scan(&private); err != nil {
			return err
		}
		if private && len(roles) > 0 {
			return apperr.BadRequest("err.private_group_roles") // its owner picks the members
		}
		if err := setGlobalRoles(ctx, tx, "group_id", id, roles); err != nil {
			return err
		}
		if !hasAdmin(ctx, tx) {
			return apperr.Conflict("err.last_admin")
		}
		return audit.Log(ctx, tx, p.UserID, "group.save", "group", id, nil, map[string]any{"name": name, "roles": roles})
	})
	return id, err
}

// DeleteGroup removes a group (admin). Lists shared only with it are then
// visible to their owners and admins only.
func (s *Service) DeleteGroup(ctx context.Context, p *Principal, id int64) error {
	if err := needAdmin(p); err != nil {
		return err
	}
	return s.adminTx(ctx, func(tx pgx.Tx) error {
		var synced bool
		if e := tx.QueryRow(ctx, `SELECT `+syncedGroup+` FROM groups g WHERE g.id=$1`, id).Scan(&synced); e == nil && synced {
			return apperr.Conflict("err.group_synced")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM groups WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("err.not_found")
		}
		if !hasAdmin(ctx, tx) {
			return apperr.Conflict("err.last_admin")
		}
		return audit.Log(ctx, tx, p.UserID, "group.delete", "group", id, nil, nil)
	})
}

// UpdateProfile changes the own name and language.
// Profile is a change of the own profile; nil fields stay as they are.
type Profile struct {
	Name, Lang                      string
	Suggest, NotifyMail, NotifyPush *bool
	TimeZone                        *string // IANA name, '' = automatic
}

func (s *Service) UpdateProfile(ctx context.Context, p *Principal, in Profile) error {
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	if in.TimeZone != nil && !mailtpl.ValidZone(*in.TimeZone) {
		return apperr.BadRequest("err.time_zone")
	}
	_, err = s.Pool.Exec(ctx, `UPDATE users SET name=$2, lang=$3, suggest=coalesce($4, suggest),
		notify_mail=coalesce($5, notify_mail), notify_push=coalesce($6, notify_push), time_zone=coalesce($7, time_zone) WHERE id=$1`,
		p.UserID, name, cleanLang(in.Lang), in.Suggest, in.NotifyMail, in.NotifyPush, in.TimeZone)
	return err
}

// PushAsked notes that the one offer to allow notifications was shown.
func (s *Service) PushAsked(ctx context.Context, p *Principal) error {
	_, err := s.Pool.Exec(ctx, `UPDATE users SET push_asked=true WHERE id=$1`, p.UserID)
	return err
}

// KeyInfo describes an API key; the key itself is never stored.
type KeyInfo struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Created  time.Time  `json:"created_at"`
	LastUsed *time.Time `json:"last_used"`
	Expires  *time.Time `json:"expires_at"`
	ReadOnly bool       `json:"read_only"`
	Expired  bool       `json:"expired"`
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
	rows, err := s.Pool.Query(ctx, `SELECT id, name, created_at, last_used, expires_at, read_only, coalesce(expires_at <= now(), false) FROM api_keys WHERE user_id=$1 ORDER BY id`, p.UserID)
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
// BootstrapFirst makes email the administrator, but only if there is no
// administrator yet (TT_ADMIN_EMAIL at start). It reports whether it did.
func (s *Service) BootstrapFirst(ctx context.Context, email string) (bool, error) {
	if err := s.EnsureRoles(ctx); err != nil {
		return false, err
	}
	if hasAdmin(ctx, s.Pool) {
		return false, nil
	}
	_, err := s.Bootstrap(ctx, email, "")
	return err == nil, err
}

func (s *Service) Bootstrap(ctx context.Context, email, name string) (int64, error) {
	email, err := NormEmail(email)
	if err != nil {
		return 0, errors.New("invalid e-mail address")
	}
	if err := s.EnsureRoles(ctx); err != nil {
		return 0, err
	}
	var id int64
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO users (email, name) VALUES ($1,$2)
			ON CONFLICT (email) DO UPDATE SET kind='user', disabled_at=NULL RETURNING id`, email, name).Scan(&id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO role_members (role_id, user_id) SELECT id, $1 FROM roles WHERE builtin='admin' ON CONFLICT DO NOTHING`, id); err != nil {
			return err
		}
		if !hasAdmin(ctx, tx) {
			return errors.New("the admin role has no core.admin")
		}
		return audit.Log(ctx, tx, 0, "user.bootstrap_admin", "user", id, nil, map[string]any{"email": email})
	})
	return id, err
}
