// Package checklist is the list type "checklist": points (list_items) that
// people check off; the setting checks_needed says how many must check.
package checklist

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/plugin"
)

//go:embed plugin.json
var manifest []byte

func init() { plugin.Register(manifest, nil, map[string]plugin.ListType{"checklist": listType{}}) }

type listType struct{}

// BeforeAdd refuses entries: a checklist has points, no entries.
func (listType) BeforeAdd(context.Context, pgx.Tx, plugin.EntryCheck) error {
	return apperr.Conflict("err.no_entries")
}
