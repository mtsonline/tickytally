package lists

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
)

// Kinds of polls: choose (one or several answers, item_marks), rank (each
// person orders the answers) and points (each person spreads a number of
// points). Rankings and points are stored in item_responses (one number per
// answer and person).
const (
	methodChoose = "choose"
	methodRank   = "rank"
	methodPoints = "points"
)

func pollMethod(l *List) string {
	if m, _ := l.Settings["method"].(string); m == methodRank || m == methodPoints {
		return m
	}
	return methodChoose
}

func pointsTotal(l *List) int {
	if n, _ := l.Settings["points_total"].(float64); n >= 1 {
		return int(n)
	}
	return 10
}

// bordaPoints: place 1 of n answers gets n points, place n gets 1.
func bordaPoints(rank, n int) int {
	if rank < 1 || rank > n {
		return 0
	}
	return n - rank + 1
}

// Ballot stores the own ranking or points of a poll at once; values maps
// answer ids to the place (1, 2, …) or the points. Empty: no vote (any more).
func (s *Service) Ballot(ctx context.Context, p *auth.Principal, pid string, values map[string]int) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.load(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		def, err := itemDef(l)
		if err != nil {
			return err
		}
		method := pollMethod(l)
		if def.Model != "poll" || method == methodChoose {
			return apperr.BadRequest("err.vote_method")
		}
		if !l.CanEnter {
			if l.Closed || l.Expired {
				return apperr.Conflict("err.closed")
			}
			return apperr.Forbidden("err.forbidden")
		}
		rows, err := tx.Query(ctx, `SELECT id FROM list_items WHERE list_id=$1`, l.ID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		known := map[int64]bool{}
		for _, id := range ids {
			known[id] = true
		}
		vote := map[int64]int{}
		sum, places := 0, map[int]bool{}
		for k, v := range values {
			id, err := strconv.ParseInt(k, 10, 64)
			if err != nil || !known[id] {
				return apperr.BadRequest("err.vote")
			}
			switch method {
			case methodRank:
				if v < 1 || v > len(ids) || places[v] {
					return apperr.BadRequest("err.vote_rank")
				}
				places[v] = true
			case methodPoints:
				if v < 0 || v > pointsTotal(l) {
					return apperr.BadRequest("err.vote_points")
				}
				sum += v
				if v == 0 {
					continue // no points: nothing to store
				}
			}
			vote[id] = v
		}
		if method == methodRank && len(places) > 0 && !places[len(places)] { // places 1..k without gaps
			return apperr.BadRequest("err.vote_rank")
		}
		if sum > pointsTotal(l) {
			return apperr.BadRequest("err.vote_points")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM item_responses r USING list_items i WHERE i.id=r.item_id AND i.list_id=$1 AND r.user_id=$2`, l.ID, p.UserID); err != nil {
			return err
		}
		for id, v := range vote {
			if _, err := tx.Exec(ctx, `INSERT INTO item_responses (item_id, user_id, value) VALUES ($1,$2,$3)`, id, p.UserID, strconv.Itoa(v)); err != nil {
				return err
			}
		}
		return nil
	})
}

// keepMethod: the kind of a poll and its points stay once someone voted,
// so no vote changes its meaning.
func keepMethod(ctx context.Context, tx pgx.Tx, l *List, next map[string]any) error {
	nm, _ := next["method"].(string)
	np, _ := next["points_total"].(float64)
	if nm == "" {
		nm = methodChoose
	}
	if nm == pollMethod(l) && (pollMethod(l) != methodPoints || int(np) == pointsTotal(l)) {
		return nil
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM item_marks m JOIN list_items i ON i.id=m.item_id WHERE i.list_id=$1)
		OR EXISTS (SELECT 1 FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id=$1)`, l.ID).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return apperr.Conflict("err.vote_method_kept")
	}
	return nil
}

// loadBallots adds the rankings (Borda points: place 1 of n answers gets n) or
// the distributed points to the answers of a poll: Yes = points, Marks =
// people who gave the answer a place or points, MyValue = own place or points,
// Values = place or points per person (where names may be shown).
// Places count in their order per person, so a deleted answer leaves no gap.
func (b *viewBuilder) loadBallots(ctx context.Context) error {
	if b.v.Method == methodChoose {
		return nil
	}
	type vote struct {
		it    *Item
		who   account
		at    time.Time
		value int
	}
	byUser := map[int64][]vote{}
	order := []int64{}
	var at time.Time
	var value string
	if err := b.each(ctx, `SELECT r.item_id, u.id, u.name, u.email, u.kind, r.at, r.value FROM item_responses r JOIN list_items i ON i.id=r.item_id
		JOIN users u ON u.id=r.user_id WHERE i.list_id=$1 ORDER BY u.id, r.item_id`, []any{&at, &value}, func(it *Item, a account) {
		n, err := strconv.Atoi(value)
		if err != nil {
			return // not a vote of this kind
		}
		if _, ok := byUser[a.id]; !ok {
			order = append(order, a.id)
		}
		byUser[a.id] = append(byUser[a.id], vote{it, a, at, n})
	}); err != nil {
		return err
	}
	for _, u := range order {
		votes := byUser[u]
		if b.v.Method == methodRank {
			slices.SortStableFunc(votes, func(x, y vote) int { return x.value - y.value })
		}
		for pos, x := range votes {
			value, points := x.value, x.value
			if b.v.Method == methodRank {
				value = pos + 1
				points = bordaPoints(value, len(b.items))
			}
			x.it.Yes += points
			x.it.Marks++
			if b.isMe(x.who) {
				x.it.MyValue, x.it.Mine = strconv.Itoa(value), true
			}
			if b.mayName(x.who) {
				x.it.Values = append(x.it.Values, Response{Who: b.person(x.who, &x.at), Value: strconv.Itoa(value)})
			}
		}
	}
	return nil
}
