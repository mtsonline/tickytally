package lists

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/plugin"
)

const (
	maxTemplates    = 100
	maxTemplateData = 256 << 10 // bytes of the snapshot
)

// Template is an own list template. Data is the snapshot the app fills a new
// list form with; it is checked like any list when that list is saved.
type Template struct {
	ID      int64           `json:"id"`
	Name    string          `json:"name"`
	Type    string          `json:"type"`
	Created time.Time       `json:"created_at"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// Templates lists the own templates (without their data), by name.
func (s *Service) Templates(ctx context.Context, p *auth.Principal) ([]Template, error) {
	if p == nil || p.Guest() {
		return nil, apperr.Forbidden("err.forbidden")
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, name, type, created_at FROM list_templates WHERE owner_id=$1 ORDER BY lower(name), id`, p.UserID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Template, error) {
		var t Template
		return t, r.Scan(&t.ID, &t.Name, &t.Type, &t.Created)
	})
}

// GetTemplate returns an own template with its data.
func (s *Service) GetTemplate(ctx context.Context, p *auth.Principal, id int64) (*Template, error) {
	if p == nil || p.Guest() {
		return nil, apperr.Forbidden("err.forbidden")
	}
	var t Template
	err := s.Pool.QueryRow(ctx, `SELECT id, name, type, created_at, data FROM list_templates WHERE id=$1 AND owner_id=$2`, id, p.UserID).
		Scan(&t.ID, &t.Name, &t.Type, &t.Created, &t.Data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("err.not_found")
	}
	return &t, err
}

// SaveTemplate stores a new own template. Only who may create lists of the
// type may keep templates of it.
func (s *Service) SaveTemplate(ctx context.Context, p *auth.Principal, name, typ string, data json.RawMessage) (int64, error) {
	if p == nil || p.Guest() {
		return 0, apperr.Forbidden("err.forbidden")
	}
	def, _, ok := plugin.Type(typ)
	if !ok {
		return 0, apperr.BadRequest("err.type")
	}
	if !p.Has(def.CreatePerm) {
		return 0, apperr.Forbidden("err.forbidden")
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 200 || strings.ContainsAny(name, "\r\n") {
		return 0, apperr.BadRequest("err.name")
	}
	var obj map[string]any
	if len(data) > maxTemplateData {
		return 0, apperr.BadRequest("err.too_large")
	}
	if err := json.Unmarshal(data, &obj); err != nil || obj == nil {
		return 0, apperr.BadRequest("err.json")
	}
	if t, _ := obj["type"].(string); t != typ {
		return 0, apperr.BadRequest("err.type")
	}
	var id int64
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		// one at a time per person, so the limit holds
		if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id=$1 FOR UPDATE`, p.UserID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM list_templates WHERE owner_id=$1`, p.UserID).Scan(&n); err != nil {
			return err
		}
		if n >= maxTemplates {
			return apperr.Conflict("err.templates_max")
		}
		if err := tx.QueryRow(ctx, `INSERT INTO list_templates (owner_id, name, type, data) VALUES ($1,$2,$3,$4) RETURNING id`,
			p.UserID, name, typ, data).Scan(&id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "template.create", "template", id, nil, map[string]any{"name": name, "type": typ})
	})
	return id, err
}

// DeleteTemplate removes an own template.
func (s *Service) DeleteTemplate(ctx context.Context, p *auth.Principal, id int64) error {
	if p == nil || p.Guest() {
		return apperr.Forbidden("err.forbidden")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var name string
		err := tx.QueryRow(ctx, `DELETE FROM list_templates WHERE id=$1 AND owner_id=$2 RETURNING name`, id, p.UserID).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "template.delete", "template", id, map[string]any{"name": name}, nil)
	})
}
