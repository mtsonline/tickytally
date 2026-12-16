// Package audit writes the change log (who changed what, before and after).
package audit

import (
	"context"
	"encoding/json"

	"github.com/mtsonline/tickytally/internal/db"
)

// Log writes one entry; call it in the transaction of the change.
func Log(ctx context.Context, q db.Querier, actor int64, action, entity string, id int64, before, after any) error {
	var a *int64
	if actor != 0 {
		a = &actor
	}
	_, err := q.Exec(ctx, `INSERT INTO audit_log (actor_id, action, entity, entity_id, before, after) VALUES ($1,$2,$3,$4,$5,$6)`,
		a, action, entity, id, js(before), js(after))
	return err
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
