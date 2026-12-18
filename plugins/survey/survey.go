// Package survey has the list types "simple survey" (points answered with the
// same answer options), "complex survey" (each point with its own options) and
// "questionnaire" (a complex survey filled in page by page).
package survey

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/plugin"
)

//go:embed plugin.json
var manifest []byte

func init() {
	plugin.Register(manifest, nil, map[string]plugin.ListType{"survey": listType{}, "survey_complex": listType{}, "questionnaire": listType{}})
}

type listType struct{}

// BeforeAdd refuses entries: a survey has points, no entries.
func (listType) BeforeAdd(context.Context, pgx.Tx, plugin.EntryCheck) error {
	return apperr.Conflict("err.no_entries")
}
