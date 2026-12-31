// Package mail queues e-mails in the database (in the transaction of the
// change that causes them) and sends them in the background via SMTP.
package mail

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/secret"
)

const maxAttempts = 12

// Enqueue stores a mail in the outbox. Call it inside the transaction of
// the change, so the mail exists exactly when the change does.
func Enqueue(ctx context.Context, q db.Querier, to, subject, body string) error {
	return EnqueueICS(ctx, q, to, subject, body, "")
}

// EnqueueICS is Enqueue with a calendar file (text/calendar) as attachment.
func EnqueueICS(ctx context.Context, q db.Querier, to, subject, body, ics string) error {
	a, err := mail.ParseAddress(to)
	if err != nil || a.Address != to {
		return fmt.Errorf("invalid recipient")
	}
	sealed, err := secret.MailBody.Seal(body)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO mail_outbox (to_addr, subject, body, ics) VALUES ($1,$2,$3,$4)`, to, subject, sealed, ics)
	return err
}

// Sender delivers queued mails.
type Sender struct {
	pool *pgxpool.Pool
	url  *url.URL
	from *mail.Address
	host string // for Message-ID
	wake chan struct{}
}

func NewSender(pool *pgxpool.Pool, rawURL, from, host string) (*Sender, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "smtp" && u.Scheme != "smtps" && u.Scheme != "file") {
		return nil, errors.New("TT_SMTP_URL: use smtp://, smtps:// or file://")
	}
	f, err := mail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("TT_MAIL_FROM: %w", err)
	}
	return &Sender{pool: pool, url: u, from: f, host: host, wake: make(chan struct{}, 1)}, nil
}

// Wake asks the worker to look at the outbox now.
func (s *Sender) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run sends due mails until ctx ends.
func (s *Sender) Run(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		for {
			n, err := s.SendDue(ctx)
			if err != nil {
				slog.Error("mail outbox", "err", err)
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

// SendDue sends up to 20 due mails and returns how many it handled.
func (s *Sender) SendDue(ctx context.Context) (int, error) {
	n := 0
	err := db.Tx(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, to_addr, subject, body, ics, attempts FROM mail_outbox
			WHERE sent_at IS NULL AND attempts < $1 AND next_try <= now() ORDER BY id LIMIT 20 FOR UPDATE SKIP LOCKED`, maxAttempts)
		if err != nil {
			return err
		}
		type item struct {
			id             int64
			to, subj, body string
			ics            string
			attempts       int
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.id, &it.to, &it.subj, &it.body, &it.ics, &it.attempts); err != nil {
				return err
			}
			items = append(items, it)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, it := range items {
			n++
			body, err := secret.MailBody.Open(it.body)
			if err == nil {
				err = s.send(it.to, it.subj, body, it.ics)
			}
			if err != nil {
				slog.Warn("mail not sent", "id", it.id, "attempt", it.attempts+1, "err", err)
				wait := time.Duration(1<<min(it.attempts, 10)) * time.Minute
				// Give up after maxAttempts; the body (it may hold a login link) is then removed.
				_, err = tx.Exec(ctx, `UPDATE mail_outbox SET attempts = attempts + 1, last_error = $2,
					next_try = now() + $3::interval, body = CASE WHEN attempts + 1 >= $4 THEN '' ELSE body END,
					ics = CASE WHEN attempts + 1 >= $4 THEN '' ELSE ics END WHERE id = $1`,
					it.id, truncate(err.Error(), 500), fmt.Sprintf("%d seconds", int(wait.Seconds())), maxAttempts)
				if err != nil {
					return err
				}
				continue
			}
			slog.Info("mail sent", "id", it.id, "attempt", it.attempts+1)
			// Sent: keep the record, drop the body (login links must not stay in the database).
			if _, err := tx.Exec(ctx, `UPDATE mail_outbox SET sent_at = now(), attempts = attempts + 1, body = '', ics = '', last_error = '' WHERE id = $1`, it.id); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Message builds an RFC 5322 text mail.
func (s *Sender) Message(to, subject, body string) ([]byte, error) {
	return s.message(to, subject, body, "")
}

// message builds the mail; with ics it is multipart/mixed with the text and
// a calendar file (termin.ics).
func (s *Sender) message(to, subject, body, ics string) ([]byte, error) {
	t, err := mail.ParseAddress(to)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(subject, "\r\n") {
		return nil, errors.New("invalid subject")
	}
	id := make([]byte, 16)
	_, _ = rand.Read(id)
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\n",
		s.from.String(), t.String(), mime.QEncoding.Encode("utf-8", subject),
		time.Now().UTC().Format(time.RFC1123Z), hex.EncodeToString(id), s.host)
	b.WriteString("Auto-Submitted: auto-generated\r\nMIME-Version: 1.0\r\n")
	boundary := ""
	if ics != "" {
		boundary = "tt-" + hex.EncodeToString(id)
		fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=\"%s\"\r\n\r\n--%s\r\n", boundary, boundary)
	}
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	w := quotedprintable.NewWriter(&b)
	if _, err := w.Write([]byte(strings.ReplaceAll(body, "\n", "\r\n"))); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if ics != "" {
		fmt.Fprintf(&b, "\r\n--%s\r\nContent-Type: text/calendar; charset=utf-8; method=PUBLISH; name=\"termin.ics\"\r\n"+
			"Content-Disposition: attachment; filename=\"termin.ics\"\r\nContent-Transfer-Encoding: base64\r\n\r\n", boundary)
		enc := base64.StdEncoding.EncodeToString([]byte(ics))
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		fmt.Fprintf(&b, "%s\r\n--%s--\r\n", enc, boundary)
	}
	return b.Bytes(), nil
}

// implicitTLS: smtps, and port 465 always speaks TLS right away (RFC 8314),
// also when written as smtp://…:465.
func implicitTLS(scheme, port string) bool { return scheme == "smtps" || port == "465" }

// sessionTimeout limits one SMTP session (greeting to QUIT).
var sessionTimeout = 2 * time.Minute

func (s *Sender) send(to, subject, body, ics string) error {
	msg, err := s.message(to, subject, body, ics)
	if err != nil {
		return err
	}
	if s.url.Scheme == "file" {
		// Development and tests: write .eml files instead of sending.
		dir := s.url.Path
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		name := fmt.Sprintf("%d-%s.eml", time.Now().UnixNano(), hex.EncodeToString(msg[len(msg)-4:]))
		return os.WriteFile(filepath.Join(dir, name), msg, 0o600)
	}
	host := s.url.Hostname()
	port := s.url.Port()
	if port == "" {
		port = map[string]string{"smtp": "587", "smtps": "465"}[s.url.Scheme]
	}
	addr := net.JoinHostPort(host, port)
	tlsCfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	var c *smtp.Client
	d := net.Dialer{Timeout: 30 * time.Second}
	if implicitTLS(s.url.Scheme, port) {
		conn, err := tls.DialWithDialer(&d, "tcp", addr, tlsCfg)
		if err != nil {
			return err
		}
		// A server that stops answering must not block the outbox (it holds row locks).
		_ = conn.SetDeadline(time.Now().Add(sessionTimeout))
		c, err = smtp.NewClient(conn, host)
		if err != nil {
			_ = conn.Close()
			return err
		}
	} else {
		conn, err := d.Dial("tcp", addr)
		if err != nil {
			return err
		}
		_ = conn.SetDeadline(time.Now().Add(sessionTimeout))
		c, err = smtp.NewClient(conn, host)
		if err != nil {
			_ = conn.Close()
			return err
		}
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return err
			}
		} else if host != "localhost" && host != "127.0.0.1" {
			_ = c.Close()
			return errors.New("SMTP server offers no STARTTLS")
		}
	}
	defer func() { _ = c.Close() }()
	if u := s.url.User; u != nil {
		pw, _ := u.Password()
		if err := c.Auth(smtp.PlainAuth("", u.Username(), pw, host)); err != nil {
			return err
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
