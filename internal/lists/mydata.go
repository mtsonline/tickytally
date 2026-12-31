package lists

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
)

// MyData is everything the app stores about one person (GDPR Art. 15 and
// 20), in a machine-readable form. Secrets (token hashes, passkey keys) are
// left out: they are no personal data in themselves and would only help an
// attacker.
type MyData struct {
	ExportedAt time.Time        `json:"exported_at"`
	Account    map[string]any   `json:"account"`
	Groups     []string         `json:"groups"`
	Roles      []map[string]any `json:"roles"`
	Passkeys   []map[string]any `json:"passkeys"`
	Identities []map[string]any `json:"identities"` // links to logins through OpenID Connect or a proxy
	APIKeys    []map[string]any `json:"api_keys"`
	Devices    []map[string]any `json:"devices"` // devices that get notifications (push service, not the full address)
	Sessions   []map[string]any `json:"sessions"`
	OwnLists   []map[string]any `json:"own_lists"`
	Templates  []map[string]any `json:"templates"` // own list templates with their content
	Entries    []map[string]any `json:"entries"`
	Reviews    []map[string]any `json:"reviews"`
	Checks     []map[string]any `json:"checks"`     // own checks in checklists
	Responses  []map[string]any `json:"responses"`  // own free answers in questionnaires
	Comments   []map[string]any `json:"comments"`   // own comments in checklists
	Assigned   []map[string]any `json:"assigned"`   // points assigned to the caller
	Proposed   []map[string]any `json:"proposed"`   // dates the caller proposed in others' date findings
	Invited    []map[string]any `json:"invited"`    // lists joined through an invitation link
	OwnGroups  []map[string]any `json:"own_groups"` // own private groups with their members
	Activity   []map[string]any `json:"activity"`   // own changes from the audit log (newest 10000)
}

func rowsToMaps(rows pgx.Rows, err error) ([]map[string]any, error) {
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToMap)
	if out == nil {
		out = []map[string]any{}
	}
	return out, err
}

// ExportMine collects the data of the caller.
func (s *Service) ExportMine(ctx context.Context, p *auth.Principal) (*MyData, error) {
	if p == nil {
		return nil, apperr.Unauthorized("err.login_needed")
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	d := &MyData{ExportedAt: time.Now().UTC()}
	acc, err := rowsToMaps(tx.Query(ctx, `SELECT email, name, username, kind, lang, time_zone, suggest, notify_mail, notify_push, created_at, confirmed_at, calendar_created FROM users WHERE id=$1`, p.UserID))
	if err != nil || len(acc) != 1 {
		return nil, err
	}
	d.Account = acc[0]
	rows, err := tx.Query(ctx, `SELECT g.name FROM user_groups u JOIN groups g ON g.id=u.group_id WHERE u.user_id=$1 ORDER BY lower(g.name)`, p.UserID)
	if err != nil {
		return nil, err
	}
	if d.Groups, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, err
	}
	if d.Groups == nil {
		d.Groups = []string{}
	}
	queries := []struct {
		dst *[]map[string]any
		sql string
	}{
		{&d.OwnGroups, `SELECT g.name, g.created_at, coalesce(array(SELECT u.email FROM user_groups ug JOIN users u ON u.id=ug.user_id
			WHERE ug.group_id=g.id AND u.kind <> 'deleted' ORDER BY u.email), '{}') AS members FROM groups g WHERE g.owner_id=$1 ORDER BY lower(g.name)`},
		{&d.Roles, `SELECT coalesce(r.builtin, r.name) AS role, r.scope, l.public_id AS list_id, l.title AS list_title, g.name AS via_group, r.perms
			FROM role_members m JOIN roles r ON r.id=m.role_id LEFT JOIN lists l ON l.id=m.list_id LEFT JOIN groups g ON g.id=m.group_id
			WHERE m.user_id=$1 OR m.group_id IN (SELECT group_id FROM user_groups WHERE user_id=$1) ORDER BY m.id`},
		{&d.Passkeys, `SELECT name, created_at, last_used FROM passkeys WHERE user_id=$1 ORDER BY created_at`},
		{&d.Identities, `SELECT provider, subject, created_at, last_login FROM user_identities WHERE user_id=$1 ORDER BY created_at`},
		{&d.APIKeys, `SELECT name, created_at, last_used, expires_at, read_only FROM api_keys WHERE user_id=$1 ORDER BY created_at`},
		{&d.Devices, `SELECT substring(endpoint from '^https://[^/]+') AS push_service, created_at, last_ok, urgency FROM push_subscriptions WHERE user_id=$1 ORDER BY created_at`},
		{&d.Sessions, `SELECT created_at, expires_at, oidc_issuer AS oidc_provider FROM sessions WHERE user_id=$1 AND expires_at > now() ORDER BY created_at`},
		{&d.OwnLists, `SELECT public_id AS id, title, type, created_at, updated_at, deleted_at FROM lists WHERE owner_id=$1 ORDER BY created_at`},
		{&d.Templates, `SELECT name, type, created_at, data FROM list_templates WHERE owner_id=$1 ORDER BY created_at`},
		{&d.Reviews, `SELECT l.public_id AS list_id, l.title AS list_title, r.requested_at, r.confirmed_at FROM reviews r JOIN lists l ON l.id=r.list_id
			WHERE r.user_id=$1 ORDER BY r.requested_at`},
		{&d.Checks, `SELECT l.public_id AS list_id, l.title AS list_title, i.title AS item, m.at FROM item_marks m
			JOIN list_items i ON i.id=m.item_id JOIN lists l ON l.id=i.list_id WHERE m.user_id=$1 ORDER BY m.at`},
		{&d.Responses, `SELECT l.public_id AS list_id, l.title AS list_title, i.title AS question, r.value, r.at FROM item_responses r
			JOIN list_items i ON i.id=r.item_id JOIN lists l ON l.id=i.list_id WHERE r.user_id=$1 ORDER BY r.at`},
		{&d.Comments, `SELECT l.public_id AS list_id, l.title AS list_title, i.title AS item, c.body, c.created_at FROM item_comments c
			JOIN list_items i ON i.id=c.item_id JOIN lists l ON l.id=i.list_id WHERE c.user_id=$1 ORDER BY c.created_at`},
		{&d.Assigned, `SELECT l.public_id AS list_id, l.title AS list_title, i.title AS item FROM item_assignees a
			JOIN list_items i ON i.id=a.item_id JOIN lists l ON l.id=i.list_id WHERE a.user_id=$1 ORDER BY l.id, i.pos`},
		{&d.Proposed, `SELECT l.public_id AS list_id, l.title AS list_title, i.title AS item, i.starts_at, i.ends_at, i.all_day, i.created_at FROM list_items i
			JOIN lists l ON l.id=i.list_id WHERE i.created_by=$1 AND l.owner_id<>$1 ORDER BY i.created_at`},
		{&d.Invited, `SELECT l.public_id AS list_id, l.title AS list_title, i.created_at FROM list_invitees i JOIN lists l ON l.id=i.list_id
			WHERE i.user_id=$1 ORDER BY i.created_at`},
		{&d.Activity, `SELECT at, action, entity FROM audit_log WHERE actor_id=$1 ORDER BY at DESC, id DESC LIMIT 10000`},
	}
	for _, q := range queries {
		if *q.dst, err = rowsToMaps(tx.Query(ctx, q.sql, p.UserID)); err != nil {
			return nil, err
		}
	}
	// entries with column labels (also of removed columns; unknown ids stay as they are)
	rows, err = tx.Query(ctx, `SELECT l.public_id, l.title, l.columns, l.removed_columns, e."values", e.created_at, e.updated_at, e.waiting
		FROM entries e JOIN lists l ON l.id=e.list_id WHERE e.user_id=$1 ORDER BY e.created_at, e.id`, p.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	d.Entries = []map[string]any{}
	for rows.Next() {
		var id, title string
		var cols, removed []Column
		var vals map[string]any
		var created, updated time.Time
		var waiting bool
		if err := rows.Scan(&id, &title, &cols, &removed, &vals, &created, &updated, &waiting); err != nil {
			return nil, err
		}
		label := map[string]string{}
		for _, c := range append(removed, cols...) {
			label[c.ID] = c.Label
		}
		named := map[string]any{}
		for k, v := range vals {
			if l, ok := label[k]; ok && l != "" {
				if _, dup := named[l]; !dup {
					named[l] = v
					continue
				}
			}
			named[k] = v
		}
		d.Entries = append(d.Entries, map[string]any{"list_id": id, "list_title": title, "values": named, "created_at": created, "updated_at": updated, "waiting_list": waiting})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := audit.Log(ctx, s.Pool, p.UserID, "user.export", "user", p.UserID, nil, nil); err != nil {
		return nil, err
	}
	return d, nil
}
