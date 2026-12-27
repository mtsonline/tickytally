package auth

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/db"
)

// DeleteSelf deletes the own account (GDPR Art. 17). Entries stay in the
// lists (counts and choices are not lost), but anonymised: the account keeps
// no name, no e-mail address and no way to log in, and the values of free
// text and e-mail columns (which may hold names or addresses), free text
// answers and own comments are removed; checks and other answers stay anonymous. Whoever still owns lists has to delete them first,
// so no list is left without an owner. confirm must be the own e-mail.
func (s *Service) DeleteSelf(ctx context.Context, p *Principal, confirm string) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	if email, err := NormEmail(confirm); err != nil || email != p.Email {
		return apperr.BadRequest("err.delete_confirm")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var owned int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM lists WHERE owner_id=$1 AND deleted_at IS NULL`, p.UserID).Scan(&owned); err != nil {
			return err
		}
		if owned > 0 {
			return apperr.Conflict("err.delete_owns_lists")
		}
		steps := []string{
			`UPDATE entries e SET "values" = e."values" - coalesce((SELECT array_agg(c->>'id') FROM lists l, jsonb_array_elements(l.columns || l.removed_columns) c
				WHERE l.id=e.list_id AND c->>'type' IN ('text', 'email')), '{}') WHERE e.user_id=$1`,
			`DELETE FROM sessions WHERE user_id=$1`,
			`DELETE FROM passkeys WHERE user_id=$1`,
			`DELETE FROM user_identities WHERE user_id=$1`, // links to OIDC / proxy logins
			`DELETE FROM api_keys WHERE user_id=$1`,
			`DELETE FROM list_templates WHERE owner_id=$1`,
			`DELETE FROM push_subscriptions WHERE user_id=$1`,
			`DELETE FROM push_outbox WHERE user_id=$1`,
			`DELETE FROM webauthn_challenges WHERE user_id=$1`,
			`DELETE FROM user_groups WHERE user_id=$1`,
			`DELETE FROM groups WHERE owner_id=$1`, // own private groups (lists shared with them stay with their owners)
			`DELETE FROM role_members WHERE user_id=$1`,
			`DELETE FROM reviews WHERE user_id=$1`,
			`DELETE FROM item_comments WHERE user_id=$1`,
			`DELETE FROM item_responses r USING list_items i WHERE i.id=r.item_id AND r.user_id=$1 AND i.kind IN ('text', 'textarea')`, // free text
			`DELETE FROM item_assignees WHERE user_id=$1`,
			`UPDATE list_items SET created_by=NULL WHERE created_by=$1`, // proposed dates stay, without author
			`DELETE FROM list_invitees WHERE user_id=$1`,
			`DELETE FROM login_links WHERE email=(SELECT email FROM users WHERE id=$1)`,
			`DELETE FROM mail_outbox WHERE to_addr=(SELECT email FROM users WHERE id=$1) AND sent_at IS NULL`,
		}
		for _, q := range steps {
			if _, err := tx.Exec(ctx, q, p.UserID); err != nil {
				return err
			}
		}
		anon := fmt.Sprintf("deleted-%d@deleted.invalid", p.UserID)
		if _, err := tx.Exec(ctx, `UPDATE mail_outbox SET to_addr=$2 WHERE to_addr=(SELECT email FROM users WHERE id=$1)`, p.UserID, anon); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET kind='deleted', name='', username=NULL, email=$2, disabled_at=now(), calendar_hash=NULL, calendar_created=NULL, time_zone='',
			webauthn_id=decode(replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', ''), 'hex') WHERE id=$1`,
			p.UserID, anon); err != nil {
			return err
		}
		if !hasAdmin(ctx, tx) {
			return apperr.Conflict("err.last_admin")
		}
		return audit.Log(ctx, tx, p.UserID, "user.delete_self", "user", p.UserID, nil, nil)
	})
}
