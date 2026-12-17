package lists

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
)

// DateAnswer is one answer option of a date finding.
type DateAnswer struct {
	ID     string `json:"id"`
	Label  string `json:"label"`  // empty: built-in answer, translated by its id (yes, maybe, no)
	Counts bool   `json:"counts"` // a promise: counts for the places of a date and the best date
}

const maxAnswers = 6

var defaultAnswers = []DateAnswer{{ID: "yes", Counts: true}, {ID: "maybe"}, {ID: "no"}}

var builtinAnswer = map[string]bool{"yes": true, "maybe": true, "no": true}

// dateAnswers are the answer options of a list (the default ones if none are set).
func (l *List) dateAnswers() []DateAnswer {
	if len(l.Answers) > 0 {
		return l.Answers
	}
	return defaultAnswers
}

// itemAnswers are the answer options of a point: its own (complex survey) or those of the list.
func itemAnswers(l *List, it *Item) []DateAnswer {
	if len(it.Answers) > 0 {
		return it.Answers
	}
	return l.dateAnswers()
}

// score of an answer for the best date: promises 2, the built-in "maybe" 1.
func (a DateAnswer) score() int {
	if a.Counts {
		return 2
	}
	if a.ID == "maybe" {
		return 1
	}
	return 0
}

func findAnswer(list []DateAnswer, id string) (DateAnswer, bool) {
	for _, a := range list {
		if a.ID == id {
			return a, true
		}
	}
	return DateAnswer{}, false
}

// cleanAnswers checks new answer options. Known ids (old options, built-in
// ones) stay, new options get a new id; answers already given must stay.
// The default options are stored as nil.
func cleanAnswers(in, old []DateAnswer, used []string) ([]DateAnswer, error) {
	if len(in) == 0 || len(in) > maxAnswers {
		return nil, apperr.BadRequest("err.answers")
	}
	known := map[string]bool{}
	for _, a := range old {
		known[a.ID] = true
	}
	for id := range builtinAnswer {
		known[id] = true
	}
	out := make([]DateAnswer, 0, len(in))
	labels, ids := map[string]bool{}, map[string]bool{}
	counts := false
	for _, a := range in {
		a.Label = strings.TrimSpace(a.Label)
		if !known[a.ID] {
			b := make([]byte, 4)
			_, _ = rand.Read(b)
			a.ID = "a" + hex.EncodeToString(b)
		}
		if ids[a.ID] || len([]rune(a.Label)) > 40 || (a.Label == "" && !builtinAnswer[a.ID]) {
			return nil, apperr.BadRequest("err.answers")
		}
		key := strings.ToLower(a.Label)
		if a.Label == "" {
			key = "#" + a.ID
		}
		if labels[key] {
			return nil, apperr.BadRequest("err.answers")
		}
		ids[a.ID], labels[key] = true, true
		counts = counts || a.Counts
		out = append(out, a)
	}
	if !counts {
		return nil, apperr.BadRequest("err.answers_counts")
	}
	for _, u := range used {
		if !ids[u] {
			return nil, apperr.Conflict("err.answer_in_use")
		}
	}
	if len(out) == len(defaultAnswers) {
		same := true
		for i := range out {
			same = same && out[i] == defaultAnswers[i]
		}
		if same {
			return nil, nil
		}
	}
	return out, nil
}

// answersJSON is the value for lists.answers (SQL NULL for the default options).
func answersJSON(a []DateAnswer) any {
	if a == nil {
		return nil
	}
	b, _ := json.Marshal(a)
	return b
}

// usedItemAnswers are the answer ids given for one point.
func usedItemAnswers(ctx context.Context, tx pgx.Tx, item int64) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT answer FROM item_marks WHERE item_id=$1`, item)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// usedAnswers are the answer ids given in a list.
func usedAnswers(ctx context.Context, tx pgx.Tx, list int64) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT m.answer FROM item_marks m JOIN list_items i ON i.id=m.item_id WHERE i.list_id=$1`, list)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
