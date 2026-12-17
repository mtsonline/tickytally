package lists

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/mailtpl"
)

// MailTemplate is one mail text in one language, as the admin sees it.
type MailTemplate struct {
	Key     string       `json:"key"`
	Lang    string       `json:"lang"`
	Vars    []string     `json:"vars"`
	Custom  bool         `json:"custom"` // changed by an admin
	Text    mailtpl.Text `json:"text"`
	Default mailtpl.Text `json:"default"`
}

// MailTemplates lists all mail texts (admin).
func (s *Service) MailTemplates(ctx context.Context, p *auth.Principal) ([]MailTemplate, error) {
	if err := adminOnly(p); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT key, lang, subject, body FROM mail_templates`)
	if err != nil {
		return nil, err
	}
	custom := map[[2]string]mailtpl.Text{}
	for rows.Next() {
		var k, l string
		var t mailtpl.Text
		if err := rows.Scan(&k, &l, &t.Subject, &t.Body); err != nil {
			return nil, err
		}
		custom[[2]string{k, l}] = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []MailTemplate{}
	for _, k := range mailtpl.Kinds {
		for _, l := range mailtpl.Langs {
			m := MailTemplate{Key: k.Key, Lang: l, Vars: k.Vars, Text: k.Default[l], Default: k.Default[l]}
			if t, ok := custom[[2]string{k.Key, l}]; ok {
				m.Text, m.Custom = t, true
			}
			out = append(out, m)
		}
	}
	return out, nil
}

func mailKind(key, lang string) (mailtpl.Kind, error) {
	k, ok := mailtpl.Get(key)
	if !ok || !slices.Contains(mailtpl.Langs, lang) {
		return k, apperr.NotFound("err.not_found")
	}
	return k, nil
}

func currentText(ctx context.Context, q db.Querier, k mailtpl.Kind, lang string) (mailtpl.Text, error) {
	t := k.Default[lang]
	err := q.QueryRow(ctx, `SELECT subject, body FROM mail_templates WHERE key=$1 AND lang=$2`, k.Key, lang).Scan(&t.Subject, &t.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return t, err
}

// SaveMailTemplate replaces a mail text (admin).
func (s *Service) SaveMailTemplate(ctx context.Context, p *auth.Principal, key, lang string, in mailtpl.Text) error {
	if err := adminOnly(p); err != nil {
		return err
	}
	k, err := mailKind(key, lang)
	if err != nil {
		return err
	}
	if err := mailtpl.Check(k, in); err != nil {
		return err
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		before, err := currentText(ctx, tx, k, lang)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO mail_templates (key, lang, subject, body) VALUES ($1,$2,$3,$4)
			ON CONFLICT (key, lang) DO UPDATE SET subject=excluded.subject, body=excluded.body, updated_at=now()`, key, lang, in.Subject, in.Body); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "mailtpl.save", "mail_template", 0, map[string]any{"key": key, "lang": lang, "text": before},
			map[string]any{"key": key, "lang": lang, "text": in})
	})
}

// ResetMailTemplate brings back the built-in text (admin).
func (s *Service) ResetMailTemplate(ctx context.Context, p *auth.Principal, key, lang string) error {
	if err := adminOnly(p); err != nil {
		return err
	}
	k, err := mailKind(key, lang)
	if err != nil {
		return err
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		before, err := currentText(ctx, tx, k, lang)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM mail_templates WHERE key=$1 AND lang=$2`, key, lang); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "mailtpl.reset", "mail_template", 0, map[string]any{"key": key, "lang": lang, "text": before}, nil)
	})
}
