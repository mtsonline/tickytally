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
)

// calPrefix marks calendar tokens, so they are never mistaken for others.
const calPrefix = "cal_"

// CalendarState says whether the caller has a calendar link and since when.
type CalendarState struct {
	Active  bool       `json:"active"`
	Created *time.Time `json:"created_at"`
}

func needAccount(p *Principal) error {
	if p == nil || p.Guest() {
		return apperr.Forbidden("err.forbidden")
	}
	return nil
}

// Calendar returns the state of the caller's calendar link.
func (s *Service) Calendar(ctx context.Context, p *Principal) (CalendarState, error) {
	var st CalendarState
	if err := needAccount(p); err != nil {
		return st, err
	}
	err := s.Pool.QueryRow(ctx, `SELECT calendar_hash IS NOT NULL, calendar_created FROM users WHERE id=$1`, p.UserID).Scan(&st.Active, &st.Created)
	return st, err
}

// NewCalendar creates the caller's secret calendar link; an earlier link
// stops working. Only the hash is stored, so the link is shown once.
func (s *Service) NewCalendar(ctx context.Context, p *Principal) (string, error) {
	if err := needAccount(p); err != nil {
		return "", err
	}
	token, hash := NewToken(calPrefix)
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET calendar_hash=$2, calendar_created=now() WHERE id=$1`, p.UserID, hash); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "user.calendar_new", "user", p.UserID, nil, nil)
	})
	if err != nil {
		return "", err
	}
	return s.BaseURL.String() + "/cal/" + token + ".ics", nil
}

// DeleteCalendar ends the caller's calendar link.
func (s *Service) DeleteCalendar(ctx context.Context, p *Principal) error {
	if err := needAccount(p); err != nil {
		return err
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE users SET calendar_hash=NULL, calendar_created=NULL WHERE id=$1`, p.UserID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "user.calendar_delete", "user", p.UserID, nil, nil)
	})
}

// FromCalendar returns the account of a calendar token (file name with or
// without ".ics"). Unknown, disabled or guest: not found.
func (s *Service) FromCalendar(ctx context.Context, file string) (*Principal, error) {
	token := strings.TrimSuffix(file, ".ics")
	if !strings.HasPrefix(token, calPrefix) || len(token) > 100 {
		return nil, apperr.NotFound("err.not_found")
	}
	var uid int64
	err := s.Pool.QueryRow(ctx, `SELECT id FROM users WHERE calendar_hash=$1 AND kind='user' AND disabled_at IS NULL`, Hash(token)).Scan(&uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("err.not_found")
	}
	if err != nil {
		return nil, err
	}
	return s.Load(ctx, uid)
}
