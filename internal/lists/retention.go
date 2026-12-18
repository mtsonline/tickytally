package lists

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
)

// Retention are the retention periods in days.
type Retention struct {
	TrashDays int `json:"trash_days"` // deleted lists stay restorable this long
	AuditDays int `json:"audit_days"` // change log
	MailDays  int `json:"mail_days"`  // recipient and subject of sent mails
}

// Trashed is a deleted list that can still be restored.
type Trashed struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Owner     string    `json:"owner"`
	Entries   int       `json:"entries"`
	DeletedAt time.Time `json:"deleted_at"`
	PurgeAt   time.Time `json:"purge_at"` // final deletion
}

func adminOnly(p *auth.Principal) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	if !p.Admin() {
		return apperr.Forbidden("err.forbidden")
	}
	return nil
}

func getRetention(ctx context.Context, q db.Querier) (Retention, error) {
	var r Retention
	err := q.QueryRow(ctx, `SELECT trash_days, audit_days, mail_days FROM retention`).Scan(&r.TrashDays, &r.AuditDays, &r.MailDays)
	return r, err
}

// Retention returns the retention periods (admin).
func (s *Service) Retention(ctx context.Context, p *auth.Principal) (Retention, error) {
	if err := adminOnly(p); err != nil {
		return Retention{}, err
	}
	return getRetention(ctx, s.Pool)
}

// SaveRetention changes the retention periods (admin).
func (s *Service) SaveRetention(ctx context.Context, p *auth.Principal, in Retention) error {
	if err := adminOnly(p); err != nil {
		return err
	}
	if in.TrashDays < 1 || in.TrashDays > 3650 || in.MailDays < 1 || in.MailDays > 3650 || in.AuditDays < 30 || in.AuditDays > 3650 {
		return apperr.BadRequest("err.retention_range")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		before, err := getRetention(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE retention SET trash_days=$1, audit_days=$2, mail_days=$3`, in.TrashDays, in.AuditDays, in.MailDays); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "retention.save", "retention", 0, before, in)
	})
}

// Trash lists the deleted lists that can still be restored (admin).
func (s *Service) Trash(ctx context.Context, p *auth.Principal) ([]Trashed, error) {
	if err := adminOnly(p); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT l.public_id, l.title, CASE WHEN u.kind='deleted' THEN '' ELSE coalesce(nullif(u.name,''), u.email) END,
		(SELECT count(*) FROM entries e WHERE e.list_id=l.id), l.deleted_at, l.deleted_at + make_interval(days => r.trash_days)
		FROM lists l JOIN users u ON u.id=l.owner_id CROSS JOIN retention r WHERE l.deleted_at IS NOT NULL ORDER BY l.deleted_at DESC LIMIT 1000`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Trashed, error) {
		var t Trashed
		err := row.Scan(&t.ID, &t.Title, &t.Owner, &t.Entries, &t.DeletedAt, &t.PurgeAt)
		return t, err
	})
}

// Restore takes a list out of the trash (admin). If the owner deleted the
// account in the meantime, the admin becomes the owner.
func (s *Service) Restore(ctx context.Context, p *auth.Principal, pid string) error {
	if err := adminOnly(p); err != nil {
		return err
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `UPDATE lists l SET deleted_at=NULL,
			owner_id = CASE WHEN (SELECT kind FROM users WHERE id=l.owner_id)='deleted' THEN $2 ELSE l.owner_id END
			WHERE public_id=$1 AND deleted_at IS NOT NULL RETURNING id`, pid, p.UserID).Scan(&id)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "list.restore", "list", id, nil, nil)
	})
}

// Purge deletes for good what is older than the retention periods: lists
// in the trash (with their entries), the change log, recipient and subject
// of sent (or given up) mails, and deleted accounts that nothing refers to any more.
func (s *Service) Purge(ctx context.Context) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			DELETE FROM lists WHERE deleted_at < now() - make_interval(days => (SELECT trash_days FROM retention));
			DELETE FROM audit_log WHERE at < now() - make_interval(days => (SELECT audit_days FROM retention));
			DELETE FROM mail_outbox WHERE coalesce(sent_at, CASE WHEN body = '' THEN created_at END) < now() - make_interval(days => (SELECT mail_days FROM retention));
			DELETE FROM users u WHERE u.kind='deleted'
				AND NOT EXISTS (SELECT 1 FROM entries e WHERE e.user_id=u.id)
				AND NOT EXISTS (SELECT 1 FROM lists l WHERE l.owner_id=u.id)
				AND NOT EXISTS (SELECT 1 FROM reviews r WHERE r.requested_by=u.id)
				AND NOT EXISTS (SELECT 1 FROM item_marks m WHERE m.user_id=u.id)
				AND NOT EXISTS (SELECT 1 FROM item_responses r WHERE r.user_id=u.id)
				AND NOT EXISTS (SELECT 1 FROM item_comments c WHERE c.user_id=u.id)`)
		return err
	})
}
