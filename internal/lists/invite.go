package lists

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
)

// Invitation links: whoever has the link of a list (with its token, also as
// QR code) may register and take part in that list, even without open
// registration. Accounts created this way are guests: they see only the
// lists they were invited to and public lists.

func inviteToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// SetInvite creates or renews (on) or removes (off) the invitation link.
// A renewed link makes the old one invalid. Returns the new token.
func (s *Service) SetInvite(ctx context.Context, p *auth.Principal, pid string, on bool) (string, error) {
	tok := ""
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.load(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		if !l.CanManage {
			return apperr.Forbidden("err.forbidden")
		}
		var val *string
		if on {
			tok = inviteToken()
			val = &tok
		}
		if _, err := tx.Exec(ctx, `UPDATE lists SET invite_token=$2, updated_at=now() WHERE id=$1`, l.ID, val); err != nil {
			return err
		}
		action := "list.invite_off"
		if on {
			action = "list.invite_on"
		}
		return audit.Log(ctx, tx, p.UserID, action, "list", l.ID, nil, nil)
	})
	return tok, err
}

// InviteInfo is what a visitor sees about a list before joining.
type InviteInfo struct {
	Title string `json:"title"`
	Type  string `json:"type"`
}

// inviteList finds the list of a valid invitation (not deleted).
func inviteList(ctx context.Context, q db.Querier, pid, token string) (int64, *InviteInfo, error) {
	if pid == "" || len(token) < 20 {
		return 0, nil, apperr.NotFound("err.invite_invalid")
	}
	var id int64
	in := &InviteInfo{}
	err := q.QueryRow(ctx, `SELECT id, title, type FROM lists WHERE public_id=$1 AND invite_token=$2 AND deleted_at IS NULL`, pid, token).
		Scan(&id, &in.Title, &in.Type)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, apperr.NotFound("err.invite_invalid")
	}
	return id, in, err
}

// Invite returns the title of a list for a valid invitation link.
func (s *Service) Invite(ctx context.Context, pid, token string) (*InviteInfo, error) {
	_, in, err := inviteList(ctx, s.Pool, pid, token)
	return in, err
}

// InviteListID checks an invitation link and returns the internal list id
// (for a login link that registers through it).
func (s *Service) InviteListID(ctx context.Context, pid, token string) (int64, error) {
	id, _, err := inviteList(ctx, s.Pool, pid, token)
	return id, err
}

// Join records that the caller came through the invitation link.
func (s *Service) Join(ctx context.Context, p *auth.Principal, pid, token string) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		id, _, err := inviteList(ctx, tx, pid, token)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO list_invitees (list_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, p.UserID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "list.join", "list", id, nil, nil)
	})
}

func invited(ctx context.Context, q db.Querier, p *auth.Principal, listID int64) (bool, error) {
	if p == nil {
		return false, nil
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM list_invitees WHERE list_id=$1 AND user_id=$2)`, listID, p.UserID).Scan(&ok)
	return ok, err
}
