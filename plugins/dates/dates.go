// Package dates is the list type "date finding": proposed dates (list_items)
// that people answer with yes, maybe or no; the managers fix the date.
package dates

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/plugin"
)

//go:embed plugin.json
var manifest []byte

func init() { plugin.Register(manifest, nil, map[string]plugin.ListType{"dates": listType{}}) }

type listType struct{}

// BeforeAdd refuses entries: a date finding has dates, no entries.
func (listType) BeforeAdd(context.Context, pgx.Tx, plugin.EntryCheck) error {
	return apperr.Conflict("err.no_entries")
}
