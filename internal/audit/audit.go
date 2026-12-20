// Package audit writes the change log (who changed what, before and after).
package audit

import (
	"context"
	"encoding/json"

	"github.com/mtsonline/tickytally/internal/db"
)

// Log writes one entry; call it in the transaction of the change. The list
// it belongs to (for the filter of the log view) is found from the entity
// (a list itself, an entry of a list) or from a field "list" in after or before.
func Log(ctx context.Context, q db.Querier, actor int64, action, entity string, id int64, before, after any) error {
	return LogList(ctx, q, actor, listOf(entity, id, before, after), action, entity, id, before, after)
}

// LogList is Log with the list given, for changes whose entity is gone
// already (e.g. a deleted entry). listID 0 means: none or find it as Log does.
func LogList(ctx context.Context, q db.Querier, actor, listID int64, action, entity string, id int64, before, after any) error {
	var a, l *int64
	if actor != 0 {
		a = &actor
	}
	if listID != 0 {
		l = &listID
	}
	_, err := q.Exec(ctx, `INSERT INTO audit_log (actor_id, action, entity, entity_id, before, after, list_id)
		VALUES ($1,$2,$3,$4,$5,$6, coalesce($7, CASE WHEN $3 = 'entry' THEN (SELECT list_id FROM entries WHERE id=$4) END))`,
		a, action, entity, id, js(before), js(after), l)
	return err
}

func listOf(entity string, id int64, before, after any) int64 {
	if entity == "list" {
		return id
	}
	for _, v := range []any{after, before} {
		if m, ok := v.(map[string]any); ok {
			switch n := m["list"].(type) {
			case int64:
				return n
			case int:
				return int64(n)
			}
		}
	}
	return 0
}

func js(v any) []byte {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}
