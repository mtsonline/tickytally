package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/db"
)

const challengeTTL = 5 * time.Minute

type waUser struct {
	id     int64
	handle []byte
	email  string
	name   string
	creds  []webauthn.Credential
}

func (u *waUser) WebAuthnID() []byte                         { return u.handle }
func (u *waUser) WebAuthnName() string                       { return u.email }
func (u *waUser) WebAuthnCredentials() []webauthn.Credential { return u.creds }
func (u *waUser) WebAuthnDisplayName() string {
	if u.name != "" {
		return u.name
	}
	return u.email
}

func (s *Service) waUser(ctx context.Context, q db.Querier, where string, arg any) (*waUser, error) {
	u := &waUser{}
	if err := q.QueryRow(ctx, `SELECT id, webauthn_id, email, name FROM users WHERE disabled_at IS NULL AND kind='user' AND `+where, arg).
		Scan(&u.id, &u.handle, &u.email, &u.name); err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT credential FROM passkeys WHERE user_id=$1`, u.id)
	if err != nil {
		return nil, err
	}
	u.creds, err = pgx.CollectRows(rows, pgx.RowTo[webauthn.Credential])
	return u, err
}

func (s *Service) saveChallenge(ctx context.Context, uid *int64, sd *webauthn.SessionData) (string, error) {
	t, h := NewToken("")
	data, err := json.Marshal(sd)
	if err != nil {
		return "", err
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO webauthn_challenges (id, user_id, data, expires_at) VALUES ($1,$2,$3,$4)`, h, uid, data, time.Now().Add(challengeTTL))
	return t, err
}

func (s *Service) takeChallenge(ctx context.Context, tx pgx.Tx, token string, uid *int64) (webauthn.SessionData, error) {
	var sd webauthn.SessionData
	var data []byte
	var owner *int64
	err := tx.QueryRow(ctx, `DELETE FROM webauthn_challenges WHERE id=$1 AND expires_at > now() RETURNING user_id, data`, Hash(token)).Scan(&owner, &data)
	if err != nil || (uid != nil && (owner == nil || *owner != *uid)) || (uid == nil && owner != nil) {
		return sd, apperr.BadRequest("err.passkey")
	}
	return sd, json.Unmarshal(data, &sd)
}

// PasskeyRegisterBegin starts adding a passkey to the own account.
func (s *Service) PasskeyRegisterBegin(ctx context.Context, p *Principal) (any, string, error) {
	if p.Guest() {
		return nil, "", apperr.Forbidden("err.forbidden")
	}
	u, err := s.waUser(ctx, s.Pool, "id=$1", p.UserID)
	if err != nil {
		return nil, "", err
	}
	excl := make([]protocol.CredentialDescriptor, 0, len(u.creds))
	for _, c := range u.creds {
		excl = append(excl, c.Descriptor())
	}
	opts, sd, err := s.WA.BeginRegistration(u,
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
		webauthn.WithExclusions(excl))
	if err != nil {
		return nil, "", err
	}
	t, err := s.saveChallenge(ctx, &p.UserID, sd)
	return opts, t, err
}

// PasskeyRegisterFinish checks the browser's answer and stores the passkey.
func (s *Service) PasskeyRegisterFinish(ctx context.Context, p *Principal, challenge, name string, r *http.Request) error {
	name = strings.TrimSpace(name)
	if len(name) > 100 {
		return apperr.BadRequest("err.name")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		sd, err := s.takeChallenge(ctx, tx, challenge, &p.UserID)
		if err != nil {
			return err
		}
		u, err := s.waUser(ctx, tx, "id=$1", p.UserID)
		if err != nil {
			return err
		}
		cred, err := s.WA.FinishRegistration(u, sd, r)
		if err != nil {
			return apperr.BadRequest("err.passkey")
		}
		data, _ := json.Marshal(cred)
		if _, err := tx.Exec(ctx, `INSERT INTO passkeys (id, user_id, name, credential) VALUES ($1,$2,$3,$4)`, cred.ID, p.UserID, name, data); err != nil {
			if db.IsUniqueViolation(err) {
				return apperr.Conflict("err.passkey_exists")
			}
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "passkey.add", "user", p.UserID, nil, map[string]any{"name": name})
	})
}

// PasskeyLoginBegin starts a login without user name (discoverable passkey).
func (s *Service) PasskeyLoginBegin(ctx context.Context) (any, string, error) {
	opts, sd, err := s.WA.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, "", err
	}
	t, err := s.saveChallenge(ctx, nil, sd)
	return opts, t, err
}

// PasskeyLoginFinish checks the assertion and starts a session.
func (s *Service) PasskeyLoginFinish(ctx context.Context, challenge string, r *http.Request) (string, error) {
	var session string
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		sd, err := s.takeChallenge(ctx, tx, challenge, nil)
		if err != nil {
			return err
		}
		var found *waUser
		cred, err := s.WA.FinishDiscoverableLogin(func(_, handle []byte) (webauthn.User, error) {
			u, err := s.waUser(ctx, tx, "webauthn_id=$1", handle)
			found = u
			return u, err
		}, sd, r)
		if err != nil || found == nil {
			return apperr.Unauthorized("err.passkey")
		}
		if cred.Authenticator.CloneWarning {
			_ = audit.Log(ctx, tx, found.id, "passkey.clone_warning", "user", found.id, nil, nil)
			return apperr.Unauthorized("err.passkey")
		}
		data, _ := json.Marshal(cred)
		if _, err := tx.Exec(ctx, `UPDATE passkeys SET credential=$2, last_used=now() WHERE id=$1`, cred.ID, data); err != nil {
			return err
		}
		session, err = s.newSession(ctx, tx, found.id, true)
		return err
	})
	if err != nil && !errors.As(err, new(*apperr.Error)) {
		return "", err
	}
	return session, err
}
