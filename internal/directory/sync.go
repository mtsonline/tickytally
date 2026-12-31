package directory

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
)

// Provider names the directory in user_identities.
const Provider = "ldap"

// Report is the result of a run. Counts only; Notes name what was skipped
// and are returned to the admin, never stored.
type Report struct {
	ID       int64          `json:"id"`
	Status   string         `json:"status"` // ok | preview | refused | failed
	Counts   map[string]int `json:"counts"`
	Message  string         `json:"message,omitempty"` // translation key
	Notes    []string       `json:"notes"`
	Started  time.Time      `json:"started_at"`
	Finished *time.Time     `json:"finished_at"`
}

// Run is a stored run (for the list in the administration).
type Run struct {
	ID          int64          `json:"id"`
	Started     time.Time      `json:"started_at"`
	Finished    *time.Time     `json:"finished_at"`
	Status      string         `json:"status"`
	Manual      bool           `json:"manual"`       // false: by the schedule
	TriggeredBy string         `json:"triggered_by"` // name or address; '' with manual: account deleted since
	Counts      map[string]int `json:"counts"`
	Message     string         `json:"message"`
}

// Runs lists the newest runs (admin).
func (s *Service) Runs(ctx context.Context, p *auth.Principal) ([]Run, error) {
	if err := needAdmin(p); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT r.id, r.started_at, r.finished_at, r.status, r.manual, coalesce(nullif(u.name,''), u.email, ''), r.counts, r.message
		FROM directory_runs r LEFT JOIN users u ON u.id=r.triggered_by ORDER BY r.id DESC LIMIT 20`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Run, error) {
		var x Run
		err := r.Scan(&x.ID, &x.Started, &x.Finished, &x.Status, &x.Manual, &x.TriggeredBy, &x.Counts, &x.Message)
		return x, err
	})
	if out == nil {
		out = []Run{}
	}
	return out, err
}

// RunNow runs the sync at once (admin). preview: nothing is changed.
// force: also when more accounts would be disabled than allowed.
func (s *Service) RunNow(ctx context.Context, p *auth.Principal, preview, force bool) (*Report, error) {
	if err := needAdmin(p); err != nil {
		return nil, err
	}
	return s.run(ctx, p.UserID, preview, force)
}

// RunDue runs the sync when it is on and its interval has passed (the
// scheduler calls it every minute).
func (s *Service) RunDue(ctx context.Context) error {
	var due bool
	err := s.Pool.QueryRow(ctx, `SELECT enabled AND url <> '' AND (last_run_at IS NULL OR last_run_at < now() - make_interval(mins => interval_minutes))
		FROM directory_settings`).Scan(&due)
	if err != nil || !due {
		return err
	}
	rep, err := s.run(ctx, 0, false, false)
	if err != nil {
		return err
	}
	if rep.Status != "ok" {
		slog.Warn("directory sync", "status", rep.Status, "message", rep.Message)
	}
	return nil
}

// lockKey keeps two runs from overlapping (several instances, a click while
// the schedule runs).
const lockKey = 7_420_515_001

func (s *Service) run(ctx context.Context, actor int64, preview, force bool) (*Report, error) {
	st, err := s.settings(ctx, s.Pool)
	if err != nil {
		return nil, err
	}
	if st.URL == "" && !st.URLMissing || st.BaseDN == "" {
		return nil, apperr.BadRequest("err.ldap_incomplete")
	}
	rep := &Report{Status: "running", Counts: map[string]int{}, Notes: []string{}, Started: time.Now()}
	if err := s.Pool.QueryRow(ctx, `INSERT INTO directory_runs (status, manual, triggered_by) VALUES ('running', $1::bigint <> 0, nullif($1::bigint, 0)) RETURNING id`, actor).Scan(&rep.ID); err != nil {
		return nil, err
	}
	finish := func() (*Report, error) {
		now := time.Now()
		rep.Finished = &now
		_, err := s.Pool.Exec(context.WithoutCancel(ctx), `UPDATE directory_runs SET finished_at=now(), status=$2, counts=$3, message=$4 WHERE id=$1;`,
			rep.ID, rep.Status, rep.Counts, rep.Message)
		if err == nil && !preview {
			_, err = s.Pool.Exec(context.WithoutCancel(ctx), `UPDATE directory_settings SET last_run_at=now(); DELETE FROM directory_runs WHERE id <= (SELECT max(id) - 100 FROM directory_runs)`)
		}
		return rep, err
	}
	if st.URLMissing {
		rep.Status, rep.Message = "failed", "err.ldap_env_url"
		return finish()
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	entries, disabled, err := s.reader().Read(rctx, st)
	if err != nil {
		rep.Status, rep.Message = "failed", apperr.As(err).Message
		if rep.Message == "err.internal" {
			slog.Error("directory read", "err", err)
			rep.Message = "err.ldap_unreachable"
		}
		return finish()
	}
	err = db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, int64(lockKey)).Scan(&locked); err != nil {
			return err
		}
		if !locked {
			return apperr.Conflict("err.ldap_running")
		}
		if err := s.applyKeepingAdmin(ctx, tx, st, entries, disabled, force, rep); err != nil {
			return err
		}
		if rep.Status == "refused" {
			return errDryRun // nothing changes
		}
		if err := audit.Log(ctx, tx, actor, "directory.sync", "directory", rep.ID, nil, rep.Counts); err != nil {
			return err
		}
		if preview {
			return errDryRun
		}
		return nil
	})
	switch {
	case errors.Is(err, errDryRun):
		if rep.Status != "refused" {
			rep.Status = "preview"
		}
	case err != nil:
		e := apperr.As(err)
		if e.Message == "err.internal" {
			slog.Error("directory sync", "err", err)
		}
		rep.Status, rep.Message = "failed", e.Message
	default:
		rep.Status = "ok"
	}
	return finish()
}

// keep are the administrators the sync leaves alone, and their groups.
type keep struct{ users, groups []int64 }

// applyKeepingAdmin is apply, but never leaves the app without an
// administrator: if nobody would be left, everything is applied again and
// those who are administrators now keep their account and the groups that
// make them one. The next run with another administrator catches up.
func (s *Service) applyKeepingAdmin(ctx context.Context, tx pgx.Tx, st Settings, entries []Entry, disabled []string, force bool, rep *Report) error {
	if err := auth.LockAdmins(ctx, tx); err != nil {
		return err
	}
	var k keep
	var err error
	if k.users, err = auth.Admins(ctx, tx); err != nil {
		return err
	}
	if k.groups, err = auth.AdminGroups(ctx, tx); err != nil {
		return err
	}
	try, err := tx.Begin(ctx) // savepoint
	if err != nil {
		return err
	}
	if err := s.apply(ctx, try, st, entries, disabled, force, keep{}, rep); err != nil {
		return err
	}
	left, err := auth.Admins(ctx, try)
	if err != nil {
		return err
	}
	if len(left) > 0 || len(k.users) == 0 {
		return try.Commit(ctx)
	}
	if err := try.Rollback(ctx); err != nil {
		return err
	}
	rep.Counts, rep.Notes = map[string]int{}, []string{}
	if err := s.apply(ctx, tx, st, entries, disabled, force, k, rep); err != nil {
		return err
	}
	for _, uid := range k.users {
		var email string
		if err := tx.QueryRow(ctx, `SELECT email FROM users WHERE id=$1`, uid).Scan(&email); err != nil {
			return err
		}
		rep.Notes = append(rep.Notes, "admin_kept:"+email)
		rep.Counts["admins_kept"]++
		if err := auth.LogAdminKept(ctx, tx, uid, "directory"); err != nil {
			return err
		}
	}
	slog.Warn("directory sync: nobody else is an administrator, account and rights kept", "accounts", len(k.users))
	return nil
}

// apply makes the accounts and groups match the directory (in tx), except
// for the administrators in k.
func (s *Service) apply(ctx context.Context, tx pgx.Tx, st Settings, entries []Entry, disabledSubjects []string, force bool, k keep, rep *Report) error {
	c := rep.Counts
	c["entries"] = len(entries)
	off := map[string]bool{}
	for _, d := range disabledSubjects {
		off[d] = true
	}
	// the accounts linked to the directory, and all that are active
	have, active := map[string]int64{}, map[int64]bool{}
	// locked by the directory: a new entry with the same address may be somebody
	// else, so it does not get the account (an admin can enable it first)
	held := map[int64]bool{}
	var sub string
	var id int64
	var marked bool
	rows, err := tx.Query(ctx, `SELECT i.subject, u.id, i.sync_disabled FROM user_identities i JOIN users u ON u.id=i.user_id WHERE i.provider=$1 AND u.kind <> 'deleted'`, Provider)
	if err != nil {
		return err
	}
	if _, err = pgx.ForEachRow(rows, []any{&sub, &id, &marked}, func() error {
		have[sub] = id
		held[id] = held[id] || marked || off[sub]
		return nil
	}); err != nil {
		return err
	}
	if rows, err = tx.Query(ctx, `SELECT id FROM users WHERE disabled_at IS NULL AND kind <> 'deleted'`); err != nil {
		return err
	}
	if _, err = pgx.ForEachRow(rows, []any{&id}, func() error { active[id] = true; return nil }); err != nil {
		return err
	}
	// what the directory says about them: there, disabled or gone
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.Subject] = true
	}
	people := map[int64]*standing{}
	at := func(uid int64) *standing {
		if people[uid] == nil {
			people[uid] = &standing{}
		}
		return people[uid]
	}
	for sub, uid := range have {
		at(uid).add(seen[sub], off[sub])
	}
	members := map[string][]int64{} // group DN -> accounts
	names := map[string]string{}
	for _, e := range entries {
		uid, err := s.account(ctx, tx, st, e, have, held, off[e.Subject], rep)
		if err != nil {
			return err
		}
		if uid == 0 {
			continue
		}
		if _, known := have[e.Subject]; !known { // linked just now
			at(uid).add(true, off[e.Subject])
		}
		for _, g := range e.Groups {
			members[g.DN] = append(members[g.DN], uid)
			names[g.DN] = g.Name
		}
	}
	// how many would be disabled, of the accounts that were there and active before
	toDisable, before := 0, 0
	for uid, p := range people {
		if !active[uid] {
			continue
		}
		before++
		if p.lock(st) && !slices.Contains(k.users, uid) {
			toDisable++
		}
	}
	if before > 0 && toDisable*100 > before*st.MaxDisablePercent && !force {
		// the caller takes back what this run has linked and changed
		rep.Status, rep.Message, rep.Notes = "refused", "err.ldap_too_many_disabled", []string{}
		rep.Counts = map[string]int{"entries": len(entries), "would_disable": toDisable, "active": before}
		return nil
	}
	// only now, with the entries linked in this run: one decision per account
	for _, uid := range slices.Sorted(maps.Keys(people)) {
		p := people[uid]
		var err error
		switch {
		case p.lock(st) && !slices.Contains(k.users, uid):
			err = disable(ctx, tx, uid, c)
		case p.present && !p.off:
			err = enable(ctx, tx, uid, c)
		}
		if err != nil {
			return err
		}
	}
	if st.GroupMode != "none" {
		if err := syncGroups(ctx, tx, members, names, k, rep); err != nil {
			return err
		}
	}
	return nil
}

// standing is what the directory says about one account, over all entries
// linked to it (a replaced entry leaves the old one behind).
type standing struct{ present, missing, off bool }

func (p *standing) add(seen, off bool) {
	p.present, p.missing, p.off = p.present || seen, p.missing || !seen, p.off || off
}

// lock: an entry disabled in the directory locks the account; a missing one
// only when no other entry of the person is there.
func (p *standing) lock(st Settings) bool {
	return p.off || (st.DisableMissing && p.missing && !p.present)
}

// enable takes back a lock of the sync, never one of an admin.
func enable(ctx context.Context, tx pgx.Tx, uid int64, counts map[string]int) error {
	tag, err := tx.Exec(ctx, `UPDATE user_identities SET sync_disabled=false WHERE user_id=$1 AND provider=$2 AND sync_disabled`, uid, Provider)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if tag, err = tx.Exec(ctx, `UPDATE users SET disabled_at=NULL WHERE id=$1 AND disabled_at IS NOT NULL`, uid); err != nil || tag.RowsAffected() == 0 {
		return err
	}
	counts["enabled"]++
	return audit.Log(ctx, tx, 0, "user.enable", "user", uid, nil, map[string]any{"via": "directory"})
}

// disable locks an account and remembers that the sync did it. An account that
// is locked already stays the decision of the admin.
func disable(ctx context.Context, tx pgx.Tx, uid int64, counts map[string]int) error {
	tag, err := tx.Exec(ctx, `UPDATE users SET disabled_at=now() WHERE id=$1 AND disabled_at IS NULL`, uid)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	counts["disabled"]++
	if _, err := tx.Exec(ctx, `UPDATE user_identities SET sync_disabled=true WHERE user_id=$1 AND provider=$2`, uid, Provider); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, uid); err != nil {
		return err
	}
	return audit.Log(ctx, tx, 0, "user.disable", "user", uid, nil, map[string]any{"via": "directory"})
}

// account finds, links or creates the account of a directory entry and
// brings name and address up to date. It returns 0 for entries that are
// skipped (no valid address, no account and none to be created, or one that
// the directory has locked for another entry).
func (s *Service) account(ctx context.Context, tx pgx.Tx, st Settings, e Entry, have map[string]int64, held map[int64]bool, off bool, rep *Report) (int64, error) {
	uname, ok := auth.ValidUsername(e.Username)
	if !ok {
		rep.Notes = append(rep.Notes, "username_invalid:"+e.Subject)
		uname = ""
	}
	uid, err := s.findAccount(ctx, tx, st, e, uname, have, held, off, rep)
	if err != nil || uid == 0 || uname == "" {
		return uid, err
	}
	// the directory gives the user name (unless another account has it)
	tag, err := tx.Exec(ctx, `UPDATE users SET username=$2 WHERE id=$1 AND username IS DISTINCT FROM $2
		AND NOT EXISTS (SELECT 1 FROM users o WHERE lower(o.username)=lower($2) AND o.id<>$1)`, uid, uname)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		var cur *string
		if err := tx.QueryRow(ctx, `SELECT username FROM users WHERE id=$1`, uid).Scan(&cur); err != nil {
			return 0, err
		}
		if cur == nil || !strings.EqualFold(*cur, uname) {
			rep.Notes = append(rep.Notes, "username_taken:"+uname)
		} else if *cur != uname { // only the case differs
			if _, err := tx.Exec(ctx, `UPDATE users SET username=$2 WHERE id=$1`, uid, uname); err != nil {
				return 0, err
			}
		}
	}
	return uid, nil
}

func (s *Service) findAccount(ctx context.Context, tx pgx.Tx, st Settings, e Entry, uname string, have map[string]int64, held map[int64]bool, off bool, rep *Report) (int64, error) {
	c := rep.Counts
	email, err := auth.NormEmail(e.Email)
	if uid, ok := have[e.Subject]; ok {
		// known: name and address from the directory (the address only if no other account has it)
		var curEmail, curName string
		if err := tx.QueryRow(ctx, `SELECT email, name FROM users WHERE id=$1`, uid).Scan(&curEmail, &curName); err != nil {
			return 0, err
		}
		if err == nil && email != curEmail {
			tag, e2 := tx.Exec(ctx, `UPDATE users SET email=$2 WHERE id=$1 AND NOT EXISTS (SELECT 1 FROM users WHERE email=$2)`, uid, email)
			if e2 != nil {
				return 0, e2
			}
			if tag.RowsAffected() == 0 {
				rep.Notes = append(rep.Notes, "email_taken:"+email)
			} else {
				c["updated"]++
				if e2 = audit.Log(ctx, tx, 0, "user.email", "user", uid, map[string]any{"email": curEmail}, map[string]any{"email": email, "via": "directory"}); e2 != nil {
					return 0, e2
				}
			}
		}
		if e.Name != "" && e.Name != curName {
			if _, err := tx.Exec(ctx, `UPDATE users SET name=$2 WHERE id=$1`, uid, e.Name); err != nil {
				return 0, err
			}
			c["updated"]++
		}
		return uid, nil
	}
	if err != nil {
		rep.Notes = append(rep.Notes, "no_email:"+e.Subject)
		c["skipped"]++
		return 0, nil
	}
	// not linked yet: an account with this address or user name, else a new one
	var uid int64
	err = tx.QueryRow(ctx, `SELECT id FROM users WHERE email=$1 AND kind <> 'deleted'`, email).Scan(&uid)
	if errors.Is(err, pgx.ErrNoRows) && uname != "" {
		err = tx.QueryRow(ctx, `SELECT id FROM users WHERE lower(username)=lower($1) AND kind <> 'deleted'`, uname).Scan(&uid)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if !st.CreateUsers || off {
			c["skipped"]++
			return 0, nil
		}
		if err := tx.QueryRow(ctx, `INSERT INTO users (email, name, kind) VALUES ($1,$2,$3) RETURNING id`, email, e.Name, st.NewKind).Scan(&uid); err != nil {
			return 0, err
		}
		if err := audit.Log(ctx, tx, 0, "user.create", "user", uid, nil, map[string]any{"email": email, "kind": st.NewKind, "via": "directory"}); err != nil {
			return 0, err
		}
		c["created"]++
	case err != nil:
		return 0, err
	case held[uid]:
		var cur string // found by its user name, it can have another address
		if err := tx.QueryRow(ctx, `SELECT email FROM users WHERE id=$1`, uid).Scan(&cur); err != nil {
			return 0, err
		}
		rep.Notes = append(rep.Notes, "locked:"+cur)
		c["held"]++
		return 0, nil
	default:
		c["linked"]++
		// from now on the directory gives the name
		if _, err := tx.Exec(ctx, `UPDATE users SET name=$2 WHERE id=$1 AND $2 <> '' AND name <> $2`, uid, e.Name); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO user_identities (provider, subject, user_id) VALUES ($1,$2,$3)`, Provider, e.Subject, uid); err != nil {
		return 0, err
	}
	return uid, nil
}

// syncGroups creates the groups of the directory and sets their members.
// A group name that a group of the administration already has is not
// taken over (Notes). Groups no longer in the directory stay without members.
func syncGroups(ctx context.Context, tx pgx.Tx, members map[string][]int64, names map[string]string, k keep, rep *Report) error {
	c := rep.Counts
	// not nil: with NULL nothing would be removed
	keepUsers, keepGroups := append([]int64{}, k.users...), append([]int64{}, k.groups...)
	const kept = ` AND NOT (ug.user_id = ANY($2) AND ug.group_id = ANY($3))`
	dns := make([]string, 0, len(members))
	for dn := range members {
		dns = append(dns, dn)
	}
	slices.Sort(dns)
	for _, dn := range dns {
		name := strings.TrimSpace(names[dn])
		if name == "" || len([]rune(name)) > 200 {
			rep.Notes = append(rep.Notes, "group_name:"+dn)
			continue
		}
		var gid int64
		var cur string
		err := tx.QueryRow(ctx, `SELECT id, name FROM groups WHERE external_source='ldap' AND external_id=$1`, dn).Scan(&gid, &cur)
		if errors.Is(err, pgx.ErrNoRows) {
			var taken bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM groups WHERE lower(name)=lower($1))`, name).Scan(&taken); err != nil {
				return err
			}
			if taken {
				rep.Notes = append(rep.Notes, "group_exists:"+name)
				c["groups_skipped"]++
				continue
			}
			if err := tx.QueryRow(ctx, `INSERT INTO groups (name, external_source, external_id) VALUES ($1,'ldap',$2) RETURNING id`, name, dn).Scan(&gid); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, 0, "group.save", "group", gid, nil, map[string]any{"name": name, "via": "directory"}); err != nil {
				return err
			}
			c["groups_created"]++
		} else if err != nil {
			return err
		} else if cur != name {
			var taken bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM groups WHERE lower(name)=lower($1) AND id<>$2)`, name, gid).Scan(&taken); err != nil {
				return err
			}
			if taken {
				rep.Notes = append(rep.Notes, "group_exists:"+name)
			} else {
				if _, err := tx.Exec(ctx, `UPDATE groups SET name=$2 WHERE id=$1`, gid, name); err != nil {
					return err
				}
				c["groups_renamed"]++
			}
		}
		want := members[dn]
		tag, err := tx.Exec(ctx, `DELETE FROM user_groups ug WHERE ug.group_id=$1 AND NOT (ug.user_id = ANY($4))`+kept, gid, keepUsers, keepGroups, want)
		if err != nil {
			return err
		}
		c["members_removed"] += int(tag.RowsAffected())
		tag, err = tx.Exec(ctx, `INSERT INTO user_groups (user_id, group_id) SELECT u, $1 FROM unnest($2::bigint[]) u ON CONFLICT DO NOTHING`, gid, want)
		if err != nil {
			return err
		}
		c["members_added"] += int(tag.RowsAffected())
	}
	// groups no person of the directory is in any more: the group stays (lists
	// may be shared with it), its members go
	tag, err := tx.Exec(ctx, `DELETE FROM user_groups ug USING groups g WHERE g.id=ug.group_id AND g.external_source='ldap'
		AND NOT (g.external_id = ANY($1))`+kept, dns, keepUsers, keepGroups)
	if err != nil {
		return err
	}
	c["members_removed"] += int(tag.RowsAffected())
	c["groups"] = len(dns)
	return nil
}
