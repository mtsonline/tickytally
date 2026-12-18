// Package signup is the list type "sign-up list": entries with the columns
// the creator defined, limited per person and in total.
package signup

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/plugin"
)

//go:embed plugin.json
var manifest []byte

func init() { plugin.Register(manifest, nil, map[string]plugin.ListType{"signup": listType{}}) }

type listType struct{}

func (listType) BeforeAdd(_ context.Context, _ pgx.Tx, c plugin.EntryCheck) error {
	if max, _ := c.Settings["per_user_max"].(float64); max > 0 && c.UserEntries >= int(max) {
		return apperr.Conflict("err.per_user_max")
	}
	if capa, _ := c.Settings["capacity"].(float64); capa > 0 && c.AllEntries >= int(capa) {
		if wait, _ := c.Settings["waitlist"].(bool); wait {
			return plugin.ErrWaitlist
		}
		return apperr.Conflict("err.full")
	}
	return nil
}
