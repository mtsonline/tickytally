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

// BeforeAdd allows one entry per person: the answers to the extra questions
// (the columns of the list). Without extra questions there are no entries.
func (listType) BeforeAdd(_ context.Context, _ pgx.Tx, c plugin.EntryCheck) error {
	if c.Columns == 0 {
		return apperr.Conflict("err.no_entries")
	}
	if c.UserEntries > 0 {
		return apperr.Conflict("err.per_user_max")
	}
	return nil
}
