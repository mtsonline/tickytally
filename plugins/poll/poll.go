// Package poll is the list type "poll": answers (list_items) that people vote
// for, one or several; results right away or after the end, anonymous if wanted.
package poll

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/plugin"
)

//go:embed plugin.json
var manifest []byte

func init() { plugin.Register(manifest, nil, map[string]plugin.ListType{"poll": listType{}}) }

type listType struct{}

// BeforeAdd refuses entries: a poll has answers, no entries.
func (listType) BeforeAdd(context.Context, pgx.Tx, plugin.EntryCheck) error {
	return apperr.Conflict("err.no_entries")
}
