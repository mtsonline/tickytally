package auth

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/db"
)

// Somebody must always be able to administer the app. Every change that can
// take the last administrator away checks this in its transaction, one
// change after the other: two at the same moment would each still see the
// administrator the other one removes.

// adminLock is the advisory lock of these changes.
const adminLock = 7_420_515_002

// LockAdmins lets only one transaction at a time change who is an
// administrator (until it ends). Take it before the first change.
func LockAdmins(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(adminLock))
	return err
}

// adminTx is db.Tx for changes that end with hasAdmin.
func (s *Service) adminTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := LockAdmins(ctx, tx); err != nil {
			return err
		}
		return fn(tx)
	})
}

// adminGroups selects the groups whose members are administrators.
const adminGroups = `SELECT m.group_id FROM role_members m JOIN roles r ON r.id=m.role_id
	WHERE m.group_id IS NOT NULL AND m.list_id IS NULL AND r.scope='global' AND 'core.admin' = ANY(r.perms)`

// Admins returns the active full accounts with core.admin.
func Admins(ctx context.Context, q db.Querier) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT u.id FROM users u WHERE `+activeAdmin+` ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// AdminGroups returns the groups whose members are administrators.
func AdminGroups(ctx context.Context, q db.Querier) ([]int64, error) {
	rows, err := q.Query(ctx, adminGroups)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

// LogAdminKept records that the directory or the provider would have taken
// the last administrator's rights away (at most once a day per account: the
// sync finds the same again on every run).
func LogAdminKept(ctx context.Context, tx pgx.Tx, uid int64, via string) error {
	var known bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_log WHERE action='user.admin_kept' AND entity='user' AND entity_id=$1
		AND after->>'via'=$2 AND at > now() - interval '1 day')`, uid, via).Scan(&known); err != nil || known {
		return err
	}
	return audit.Log(ctx, tx, 0, "user.admin_kept", "user", uid, nil, map[string]any{"via": via})
}
