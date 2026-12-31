// Package push sends notifications to devices (Web Push, RFC 8030, with
// encryption RFC 8291 and server identification VAPID RFC 8292) and decides
// per person whether a notification goes by mail, to devices, or both.
// It needs no third-party service: the browsers' own push services deliver.
package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/db"
	imail "github.com/mtsonline/tickytally/internal/mail"
	"github.com/mtsonline/tickytally/internal/secret"
)

// Limits.
const (
	maxDevices  = 20 // per person; the oldest goes first
	maxAttempts = 5  // then the mail goes instead (if none went yet)
	maxBody     = 300
)

// pushHosts are the push services of the browsers. Only their addresses are
// accepted as endpoints, so the server never sends requests elsewhere (SSRF).
var pushHosts = []string{
	"fcm.googleapis.com",                // Chrome, Edge on Android, Samsung, Opera
	"updates.push.services.mozilla.com", // Firefox
	".push.apple.com",                   // Safari, iPhone and iPad (web.push.apple.com)
	".notify.windows.com",               // Edge on Windows
}

// allowedEndpoint checks the address of a push service.
func allowedEndpoint(raw string) bool {
	if len(raw) > 2000 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range pushHosts {
		if host == h || (strings.HasPrefix(h, ".") && strings.HasSuffix(host, h)) {
			return true
		}
	}
	return false
}

// Service holds the server key and sends the queued notifications.
type Service struct {
	Pool    *pgxpool.Pool
	Subject string       // contact for the push services (VAPID "sub"): the app's address
	Client  *http.Client // a client with time limit that follows no redirects
	// AllowEndpoint replaces the check of the push service address (tests only).
	AllowEndpoint func(string) bool
	wake          chan struct{}
}

func (s *Service) allowed(endpoint string) bool {
	if s.AllowEndpoint != nil {
		return s.AllowEndpoint(endpoint)
	}
	return allowedEndpoint(endpoint)
}

func New(pool *pgxpool.Pool, subject string) *Service {
	return &Service{Pool: pool, Subject: subject, wake: make(chan struct{}, 1), Client: &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Wake asks the worker to look at the queue now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// key loads the server key, creating it on first use.
func (s *Service) key(ctx context.Context) (*ecdsa.PrivateKey, []byte, error) {
	var sealed string
	var pub []byte
	err := s.Pool.QueryRow(ctx, `SELECT private_key, public_key FROM push_keys`).Scan(&sealed, &pub)
	if errors.Is(err, pgx.ErrNoRows) {
		k, err := newKey()
		if err != nil {
			return nil, nil, err
		}
		d, err := k.Bytes()
		if err != nil {
			return nil, nil, err
		}
		p, err := k.PublicKey.Bytes()
		if err != nil {
			return nil, nil, err
		}
		enc, err := secret.PushPrivateKey.Seal(b64.EncodeToString(d))
		if err != nil {
			return nil, nil, err
		}
		if _, err := s.Pool.Exec(ctx, `INSERT INTO push_keys (private_key, public_key) VALUES ($1,$2) ON CONFLICT DO NOTHING`, enc, p); err != nil {
			return nil, nil, err
		}
		err = s.Pool.QueryRow(ctx, `SELECT private_key, public_key FROM push_keys`).Scan(&sealed, &pub) // the first one wins
		if err != nil {
			return nil, nil, err
		}
	} else if err != nil {
		return nil, nil, err
	}
	plain, err := secret.PushPrivateKey.Open(sealed)
	if err != nil {
		return nil, nil, err
	}
	priv, err := b64.DecodeString(plain)
	if err != nil {
		return nil, nil, err
	}
	k, err := parseKey(priv)
	return k, pub, err
}

// PublicKey is the server key for the browser (applicationServerKey).
func (s *Service) PublicKey(ctx context.Context) (string, error) {
	_, pub, err := s.key(ctx)
	return b64.EncodeToString(pub), err
}

// Subscription is what the browser reports after the permission.
type Subscription struct {
	Endpoint       string   `json:"endpoint"`
	ExpirationTime *float64 `json:"expirationTime"` // sent by browsers (mostly null); not used
	Keys           struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// Subscribe stores a device of the person. An endpoint that belonged to
// another account (same device, other login) moves to this one.
func (s *Service) Subscribe(ctx context.Context, userID int64, sub Subscription) error {
	if !s.allowed(sub.Endpoint) {
		return apperr.BadRequest("err.push_endpoint")
	}
	p256, err := b64.DecodeString(strings.TrimRight(sub.Keys.P256dh, "="))
	if err != nil || len(p256) != 65 {
		return apperr.BadRequest("err.push_endpoint")
	}
	auth, err := b64.DecodeString(strings.TrimRight(sub.Keys.Auth, "="))
	if err != nil || len(auth) != 16 {
		return apperr.BadRequest("err.push_endpoint")
	}
	if _, err := encrypt(p256, auth, []byte("{}"), rand.Reader); err != nil { // the key must be a valid point
		return apperr.BadRequest("err.push_endpoint")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth) VALUES ($1,$2,$3,$4)
			ON CONFLICT (endpoint) DO UPDATE SET user_id=excluded.user_id, p256dh=excluded.p256dh, auth=excluded.auth, created_at=now()`,
			userID, sub.Endpoint, p256, auth); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM push_subscriptions WHERE user_id=$1 AND id NOT IN (
			SELECT id FROM push_subscriptions WHERE user_id=$1 ORDER BY created_at DESC, id DESC LIMIT $2)`, userID, maxDevices)
		return err
	})
}

// Unsubscribe removes a device of the person.
func (s *Service) Unsubscribe(ctx context.Context, userID int64, endpoint string) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE user_id=$1 AND endpoint=$2`, userID, endpoint)
	return err
}

// Devices counts the devices of the person and tells whether endpoint is one of
// them, with the urgency this device chose ("" = the default) and the default.
func (s *Service) Devices(ctx context.Context, userID int64, endpoint string) (n int, this bool, urgency, def string, err error) {
	err = s.Pool.QueryRow(ctx, `SELECT count(*), coalesce(bool_or(endpoint=$2), false),
		coalesce(max(urgency) FILTER (WHERE endpoint=$2), ''), (SELECT push_urgency FROM retention)
		FROM push_subscriptions WHERE user_id=$1`, userID, endpoint).Scan(&n, &this, &urgency, &def)
	return n, this, urgency, def, err
}

// ValidUrgency tells whether u is an urgency that can be chosen.
func ValidUrgency(u string) bool { return u == "high" || u == "normal" }

// SetUrgency sets the urgency of one device of the person ("" = the default).
func (s *Service) SetUrgency(ctx context.Context, userID int64, endpoint, urgency string) error {
	if urgency != "" && !ValidUrgency(urgency) {
		return apperr.BadRequest("err.push_urgency")
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE push_subscriptions SET urgency=NULLIF($3, '') WHERE user_id=$1 AND endpoint=$2`, userID, endpoint, urgency)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.NotFound("err.not_found")
	}
	return nil
}

// Notify delivers a notification as the person chose in the profile: by mail,
// to their devices, or both. Without a device it always goes by mail, so
// nothing is lost. Call it inside the transaction of the change.
func Notify(ctx context.Context, q db.Querier, to, subject, body, link, ics string) error {
	var uid int64
	var byMail, byPush, devices bool
	err := q.QueryRow(ctx, `SELECT id, notify_mail, notify_push, EXISTS (SELECT 1 FROM push_subscriptions s WHERE s.user_id=u.id)
		FROM users u WHERE email=$1 AND kind<>'deleted' AND disabled_at IS NULL`, to).Scan(&uid, &byMail, &byPush, &devices)
	if errors.Is(err, pgx.ErrNoRows) {
		return imail.EnqueueICS(ctx, q, to, subject, body, ics)
	} else if err != nil {
		return err
	}
	pushed := byPush && devices
	mailed := byMail || !pushed
	if mailed {
		if err := imail.EnqueueICS(ctx, q, to, subject, body, ics); err != nil {
			return err
		}
	}
	if !pushed {
		return nil
	}
	mailBody, mailICS := body, ics
	if mailed {
		mailBody, mailICS = "", "" // the mail went already
	}
	if link, err = secret.PushURL.Seal(link); err != nil {
		return err
	}
	if mailBody, err = secret.PushMailBody.Seal(mailBody); err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO push_outbox (user_id, to_addr, subject, url, mail_body, mail_ics) VALUES ($1,$2,$3,$4,$5,$6)`,
		uid, to, subject, link, mailBody, mailICS)
	return err
}

// Run sends due notifications until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		for {
			n, err := s.SendDue(ctx)
			if err != nil {
				slog.Error("push outbox", "err", err)
			}
			if n == 0 || err != nil {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

type device struct {
	id           int64
	endpoint     string
	p256dh, auth []byte
	urgency      string
}

// result of one delivery to a device
type result int

const (
	delivered result = iota
	gone             // the device no longer exists: remove it
	retry            // the push service is busy or unreachable: try again later
	refused          // other errors: do not try this device again for this message
)

// SendDue sends up to 20 due notifications and returns how many it handled.
func (s *Service) SendDue(ctx context.Context) (int, error) {
	n := 0
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT o.id, o.user_id, o.to_addr, o.subject, o.url, o.mail_body, o.mail_ics, o.attempts
			FROM push_outbox o WHERE o.next_try <= now() ORDER BY o.id LIMIT 20 FOR UPDATE SKIP LOCKED`)
		if err != nil {
			return err
		}
		type item struct {
			id, uid                           int64
			to, subject, url, mailBody, mailI string
			attempts                          int
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.id, &it.uid, &it.to, &it.subject, &it.url, &it.mailBody, &it.mailI, &it.attempts); err != nil {
				return err
			}
			items = append(items, it)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		key, _, err := s.key(ctx)
		if err != nil {
			return err
		}
		for _, it := range items {
			n++
			drows, err := tx.Query(ctx, `SELECT id, endpoint, p256dh, auth, coalesce(urgency, (SELECT push_urgency FROM retention), 'high')
				FROM push_subscriptions WHERE user_id=$1`, it.uid)
			if err != nil {
				return err
			}
			devs, err := pgx.CollectRows(drows, func(r pgx.CollectableRow) (device, error) {
				var d device
				return d, r.Scan(&d.id, &d.endpoint, &d.p256dh, &d.auth, &d.urgency)
			})
			if err != nil {
				return err
			}
			// the subject is the title; the system shows the app name itself (iOS: "from Tickytally")
			link, err := secret.PushURL.Open(it.url)
			if err != nil {
				return err
			}
			payload, err := json.Marshal(map[string]string{"title": cut(it.subject, maxBody), "url": link})
			if err != nil {
				return err
			}
			ok, again := false, false
			for _, d := range devs {
				switch s.deliver(ctx, key, d, payload) {
				case delivered:
					ok = true
					if _, err := tx.Exec(ctx, `UPDATE push_subscriptions SET last_ok=now() WHERE id=$1`, d.id); err != nil {
						return err
					}
				case gone:
					if _, err := tx.Exec(ctx, `DELETE FROM push_subscriptions WHERE id=$1`, d.id); err != nil {
						return err
					}
				case retry:
					again = true
				}
			}
			if !ok && again && it.attempts+1 < maxAttempts {
				wait := time.Duration(1<<it.attempts) * time.Minute
				if _, err := tx.Exec(ctx, `UPDATE push_outbox SET attempts=attempts+1, next_try=now()+$2::interval WHERE id=$1`,
					it.id, fmt.Sprintf("%d seconds", int(wait.Seconds()))); err != nil {
					return err
				}
				continue
			}
			// reached no device: the mail goes instead, if none went yet
			if !ok && it.mailBody != "" {
				body, err := secret.PushMailBody.Open(it.mailBody)
				if err != nil {
					return err
				}
				if err := imail.EnqueueICS(ctx, tx, it.to, it.subject, body, it.mailI); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `DELETE FROM push_outbox WHERE id=$1`, it.id); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

// deliver sends one encrypted message to one device.
func (s *Service) deliver(ctx context.Context, key *ecdsa.PrivateKey, d device, payload []byte) result {
	if !s.allowed(d.endpoint) {
		return gone
	}
	body, err := encrypt(d.p256dh, d.auth, payload, rand.Reader)
	if err != nil {
		slog.Warn("push: encrypt", "device", d.id, "err", err)
		return gone
	}
	auth, err := vapid(d.endpoint, s.Subject, key, time.Now())
	if err != nil {
		slog.Warn("push: vapid", "err", err)
		return retry
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.endpoint, bytes.NewReader(body))
	if err != nil {
		return gone
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "86400") // a day; after that a reminder is no longer useful
	urgency := d.urgency
	if !ValidUrgency(urgency) {
		urgency = "high"
	}
	req.Header.Set("Urgency", urgency) // "high": at once, also in power saving (RFC 8030)
	res, err := s.Client.Do(req)
	if err != nil {
		slog.Warn("push: not sent", "device", d.id, "err", err)
		return retry
	}
	_ = res.Body.Close() // only the status counts
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		slog.Info("push sent", "device", d.id)
		return delivered
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return gone
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		return retry
	default:
		slog.Warn("push: refused", "device", d.id, "status", res.StatusCode)
		return refused
	}
}

// cut shortens s to n characters.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
