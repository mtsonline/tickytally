package lists

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/mailtpl"
	"github.com/mtsonline/tickytally/internal/push"
)

// moveUp gives free places to waiting entries, oldest first, and tells their
// people. It runs in the transaction that freed places (entry deleted, more
// places, no limit any more); the list row is locked there.
func (s *Service) moveUp(ctx context.Context, tx pgx.Tx, p *auth.Principal, listID int64) error {
	var settings map[string]any
	var title, pid string
	if err := tx.QueryRow(ctx, `SELECT settings, title, public_id FROM lists WHERE id=$1`, listID).Scan(&settings, &title, &pid); err != nil {
		return err
	}
	capa, _ := settings["capacity"].(float64)
	// LIMIT NULL: no limit, every waiting entry gets a place
	rows, err := tx.Query(ctx, `UPDATE entries SET waiting=false, updated_at=now() WHERE id IN (
		  SELECT id FROM entries WHERE list_id=$1 AND waiting ORDER BY id
		  LIMIT CASE WHEN $2::int <= 0 THEN NULL ELSE greatest($2::int - (SELECT count(*) FROM entries WHERE list_id=$1 AND NOT waiting), 0) END)
		RETURNING id, user_id`, listID, int(capa))
	if err != nil {
		return err
	}
	type moved struct{ entry, user int64 }
	up, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (moved, error) {
		var m moved
		return m, r.Scan(&m.entry, &m.user)
	})
	if err != nil {
		return err
	}
	users := []int64{}
	for _, m := range up {
		if err := audit.Log(ctx, tx, p.UserID, "entry.move_up", "entry", m.entry, nil, map[string]any{"list": listID}); err != nil {
			return err
		}
		users = append(users, m.user)
	}
	if len(users) == 0 {
		return nil
	}
	rows, err = tx.Query(ctx, `SELECT u.email, u.lang FROM users u
		WHERE u.id = ANY($1) AND u.id <> $2 AND u.kind IN ('user','guest') AND u.disabled_at IS NULL ORDER BY u.id`, users, p.UserID)
	if err != nil {
		return err
	}
	type rcpt struct{ email, lang string }
	to, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rcpt, error) {
		var x rcpt
		return x, r.Scan(&x.email, &x.lang)
	})
	if err != nil {
		return err
	}
	link := s.BaseURL + "/#/l/" + pid
	for _, r := range to {
		subj, body, err := mailtpl.Render(ctx, tx, "waitlist_up", langOf(r.lang), r.email, map[string]string{"title": title, "link": link})
		if err != nil {
			return err
		}
		if err := push.Notify(ctx, tx, r.email, subj, body, link, ""); err != nil {
			return err
		}
	}
	return nil
}
