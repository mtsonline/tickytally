package lists

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/plugin"
)

// viewBuilder collects what one person sees of the points of a list. Names are
// decided only here: every query hands people to person, author or answerer.
type viewBuilder struct {
	q     db.Querier
	l     *List
	def   plugin.ListTypeDef
	v     *ItemsView
	me    int64 // 0 = no login
	names bool  // the caller may see who did what
	items []Item
	idx   map[int64]*Item
	refs  map[int64]int
}

// account is one person as read from the database.
type account struct {
	id                int64
	name, email, kind string
}

// itemsView builds the view of p on the points of l (access already checked).
func (s *Service) itemsView(ctx context.Context, q db.Querier, p *auth.Principal, l *List) (*ItemsView, error) {
	def, err := itemDef(l)
	if err != nil {
		return nil, err
	}
	b := &viewBuilder{q: q, l: l, def: def, me: uid(p), idx: map[int64]*Item{}, refs: map[int64]int{},
		v: &ItemsView{List: l, Items: []Item{}, Model: def.Model, Needed: needed(l)}}
	b.privacy()
	b.settings()
	steps := []func(context.Context) error{b.loadItems, b.loadAssignees, b.loadMarks, b.loadComments}
	if def.ItemAnswers {
		steps = append(steps, b.loadValues)
	}
	if b.poll() {
		steps = append(steps, b.loadBallots, b.countVoters)
	}
	for _, step := range steps {
		if err := step(ctx); err != nil {
			return nil, err
		}
	}
	switch {
	case b.poll():
		b.finishPoll()
	case b.dates():
		b.finishDates()
	default:
		b.finishChecklist()
	}
	b.v.Items = b.items
	return b.v, nil
}

func (b *viewBuilder) dates() bool { return b.def.Answers() }
func (b *viewBuilder) poll() bool  { return b.def.Model == "poll" }

// --- who may see whom ---

// privacy decides whether the caller sees names: in an anonymous list only its
// managers, in a secret list nobody. The caller always sees the own ones.
func (b *viewBuilder) privacy() {
	l := b.l
	b.v.Anonymous, b.v.Secret = anonymity(l)
	switch {
	case b.v.Secret:
		b.names = false
	case b.v.Anonymous:
		b.names = l.CanManage
	default:
		b.names = l.CanRead || l.EntriesPublic || l.CanManage
	}
}

func (b *viewBuilder) isMe(a account) bool { return b.me != 0 && a.id == b.me }

// person shows someone by name. Only author and mayName decide who gets here.
func (b *viewBuilder) person(a account, at *time.Time) Person {
	if b.refs[a.id] == 0 {
		b.refs[a.id] = len(b.refs) + 1
	}
	pp := Person{id: a.id, Name: a.name, At: at, Ref: b.refs[a.id], Me: b.isMe(a)}
	if a.kind == "deleted" {
		pp.Name, pp.Deleted = "", true
	} else if b.l.CanRead {
		pp.Email = a.email
	}
	return pp
}

// mayName: the caller may see that this person answered, voted or checked.
func (b *viewBuilder) mayName(a account) bool { return b.names || b.isMe(a) }

// author shows who is assigned to a point or wrote a comment: everyone may
// see that, except in an anonymous list.
func (b *viewBuilder) author(a account) Person {
	if b.v.Anonymous && !b.mayName(a) {
		return Person{Hidden: true, id: a.id}
	}
	return b.person(a, nil)
}

// --- reading ---

// settings copies what the interface needs from the settings of the list.
func (b *viewBuilder) settings() {
	l, v := b.l, b.v
	flag := func(key string) bool { on, _ := l.Settings[key].(bool); return on }
	if b.dates() {
		v.Answers = l.dateAnswers()
		v.DefaultView, _ = l.Settings["default_view"].(string)
		if flag("table_view") && v.DefaultView == "" { // setting before default_view
			v.DefaultView = "table"
		}
		v.Multiple = flag("multiple_answers")
	}
	if b.poll() {
		v.Method = pollMethod(l)
		if v.Method == methodPoints {
			v.PointsTotal = pointsTotal(l)
		}
		v.Multiple = flag("multiple") && v.Method == methodChoose
	}
	if b.dates() || b.poll() {
		v.ResultsHidden = flag("results_after_close") && !l.Closed && !l.Expired && !l.CanManage
	}
}

func (b *viewBuilder) loadItems(ctx context.Context) error {
	order := "pos, id"
	if b.def.Dates() {
		order = "starts_at, id"
	}
	rows, err := b.q.Query(ctx, `SELECT id, title, description, due_at, starts_at, ends_at, all_day, chosen, coalesce(created_by, 0), capacity, answers,
		kind, required, config FROM list_items WHERE list_id=$1 ORDER BY `+order, b.l.ID)
	if err != nil {
		return err
	}
	b.items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Item, error) {
		it := Item{Assignees: []Person{}, Checkers: []Person{}, Comments: []Comment{}}
		var by int64
		var answers, config []byte
		err := r.Scan(&it.ID, &it.Title, &it.Description, &it.DueAt, &it.StartsAt, &it.EndsAt, &it.AllDay, &it.Chosen, &by, &it.Capacity, &answers,
			&it.Kind, &it.Required, &config)
		it.Own = b.me != 0 && by == b.me
		if err == nil && len(config) > 0 {
			err = json.Unmarshal(config, &it.Config)
		}
		if err == nil && b.def.ItemAnswers && it.Kind == "yesno" {
			it.Answers = slices.Clone(yesNoAnswers)
		} else if err == nil && b.def.ItemAnswers && choiceKind(it.Kind) {
			if len(answers) > 0 {
				err = json.Unmarshal(answers, &it.Answers) // a fresh slice: defaultAnswers stays untouched
			} else {
				it.Answers = slices.Clone(defaultAnswers)
			}
		}
		return it, err
	})
	for i := range b.items {
		b.idx[b.items[i].ID] = &b.items[i]
	}
	return err
}

// each runs a query whose rows start with the point and a person; more are
// the targets of the other columns. Rows of unknown points are left out.
func (b *viewBuilder) each(ctx context.Context, sql string, more []any, fn func(it *Item, a account)) error {
	rows, err := b.q.Query(ctx, sql, b.l.ID)
	if err != nil {
		return err
	}
	var item int64
	var a account
	_, err = pgx.ForEachRow(rows, append([]any{&item, &a.id, &a.name, &a.email, &a.kind}, more...), func() error {
		if it := b.idx[item]; it != nil {
			fn(it, a)
		}
		return nil
	})
	return err
}

func (b *viewBuilder) loadAssignees(ctx context.Context) error {
	return b.each(ctx, `SELECT a.item_id, u.id, u.name, u.email, u.kind FROM item_assignees a JOIN list_items i ON i.id=a.item_id
		JOIN users u ON u.id=a.user_id WHERE i.list_id=$1 ORDER BY lower(coalesce(nullif(u.name,''), u.email))`, nil, func(it *Item, a account) {
		it.Assignees = append(it.Assignees, b.author(a))
	})
}

// loadMarks reads checks, votes and answers to proposed dates.
func (b *viewBuilder) loadMarks(ctx context.Context) error {
	type key struct{ item, person int64 }
	promised := map[key]bool{} // date finding: already counted as a promise
	seen := map[key]int{}      // date finding: position in Checkers + 1
	var at time.Time
	var answer string
	return b.each(ctx, `SELECT m.item_id, u.id, u.name, u.email, u.kind, m.at, m.answer FROM item_marks m JOIN list_items i ON i.id=m.item_id
		JOIN users u ON u.id=m.user_id WHERE i.list_id=$1 ORDER BY m.at`, []any{&at, &answer}, func(it *Item, a account) {
		k := key{it.ID, a.id}
		if b.dates() {
			counts := b.countAnswer(it, answer, promised[k])
			promised[k] = promised[k] || counts
		} else { // checklist checks and poll votes are stored as "yes"
			it.Yes++
			it.Marks++
		}
		if b.isMe(a) {
			if !it.Mine {
				it.MyAnswer = answer
			}
			it.Mine = true
			if b.dates() {
				it.MyAnswers = append(it.MyAnswers, answer)
			}
		}
		if !b.mayName(a) {
			return
		}
		if n := seen[k]; b.dates() && n > 0 {
			c := &it.Checkers[n-1]
			c.Answers = append(c.Answers, answer)
			return
		}
		when := at
		pp := b.person(a, &when)
		if b.dates() {
			pp.Answer, pp.Answers = answer, []string{answer}
		}
		it.Checkers = append(it.Checkers, pp)
		seen[k] = len(it.Checkers)
	})
}

// countAnswer adds an answer to a proposed date and says whether it is a
// promise. A person takes one place, also with several answers.
func (b *viewBuilder) countAnswer(it *Item, answer string, promised bool) bool {
	if it.Counts == nil {
		it.Counts = map[string]int{}
	}
	it.Counts[answer]++
	a, _ := findAnswer(itemAnswers(b.l, it), answer)
	switch {
	case a.Counts && !promised:
		it.Yes++
		it.Marks++
	case a.Counts:
	case answer == "maybe":
		it.Maybe++
	default:
		it.No++
	}
	return a.Counts
}

func (b *viewBuilder) loadComments(ctx context.Context) error {
	var c Comment
	return b.each(ctx, `SELECT c.item_id, u.id, u.name, u.email, u.kind, c.id, c.body, c.created_at FROM item_comments c
		JOIN list_items i ON i.id=c.item_id JOIN users u ON u.id=c.user_id WHERE i.list_id=$1 ORDER BY c.id`, []any{&c.ID, &c.Body, &c.CreatedAt}, func(it *Item, a account) {
		x := c
		x.Author = b.author(a) // hidden: written before the list became anonymous
		x.Mine = b.isMe(a)
		x.CanDelete = x.Mine || b.l.CanManage
		it.Comments = append(it.Comments, x)
	})
}

// loadValues reads the free answers of a questionnaire. Without names they are
// sorted by their text: in the order of time, the same place in every question
// would tell which answers belong together.
func (b *viewBuilder) loadValues(ctx context.Context) error {
	var at time.Time
	var value string
	err := b.each(ctx, `SELECT r.item_id, u.id, u.name, u.email, u.kind, r.at, r.value FROM item_responses r JOIN list_items i ON i.id=r.item_id
		JOIN users u ON u.id=r.user_id WHERE i.list_id=$1 ORDER BY r.at, r.item_id`, []any{&at, &value}, func(it *Item, a account) {
		if !valueKind(it.Kind) {
			return
		}
		if b.isMe(a) {
			it.MyValue = value
		} else if b.v.ResultsHidden {
			return // only the own answer until the end
		}
		who := Person{Hidden: true}
		if b.mayName(a) {
			when := at
			who = b.person(a, &when)
		}
		it.Values = append(it.Values, Response{Who: who, Value: value})
	})
	if !b.names {
		for i := range b.items {
			slices.SortStableFunc(b.items[i].Values, func(x, y Response) int { return strings.Compare(x.Value, y.Value) })
		}
	}
	return err
}

func (b *viewBuilder) countVoters(ctx context.Context) error {
	if b.v.ResultsHidden {
		return nil
	}
	return b.q.QueryRow(ctx, `SELECT count(*) FROM (SELECT m.user_id FROM item_marks m JOIN list_items i ON i.id=m.item_id WHERE i.list_id=$1
		UNION SELECT r.user_id FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id=$1) x`, b.l.ID).Scan(&b.v.Voters)
}

// --- results and what the caller may do ---

// mayAdd: the caller may add points, dates or answer options.
func (b *viewBuilder) mayAdd() bool {
	return b.me != 0 && (b.l.CanManage || (othersPropose(b.l) && b.l.CanEnter))
}

// ownOnly leaves only what the caller did.
func ownOnly(all []Person) []Person {
	return slices.DeleteFunc(all, func(p Person) bool { return !p.Me })
}

func (b *viewBuilder) finishPoll() {
	best := 0
	for i := range b.items {
		it := &b.items[i]
		it.ForMe, it.MayCheck, it.MyAnswer = true, b.l.CanEnter, ""
		it.Own = it.Own && othersPropose(b.l) && b.l.CanEnter // own answer options (others may add)
		if b.v.ResultsHidden {                                // only the own vote
			it.Yes, it.Marks = 0, 0
			it.Values = slices.DeleteFunc(it.Values, func(r Response) bool { return !r.Who.Me })
			it.Checkers = ownOnly(it.Checkers)
		}
		best = max(best, it.Yes)
	}
	for i := range b.items {
		b.items[i].Best = !b.v.ResultsHidden && best > 0 && b.items[i].Yes == best
	}
	b.v.MayPropose = b.mayAdd()
}

func (b *viewBuilder) finishDates() {
	score := func(it *Item) int {
		n := 0
		for _, a := range itemAnswers(b.l, it) {
			n += a.score() * it.Counts[a.ID]
		}
		return n
	}
	chosen, best := false, 0
	for i := range b.items {
		best = max(best, score(&b.items[i]))
		chosen = chosen || b.items[i].Chosen
	}
	for i := range b.items {
		it := &b.items[i]
		it.Full = it.Capacity > 0 && it.Marks >= it.Capacity
		it.Best = best > 0 && score(it) == best && !b.def.ItemAnswers // points with own answers are not compared
		if b.v.ResultsHidden {                                        // only the own answer until the end
			it.Yes, it.Maybe, it.No, it.Marks, it.Counts, it.Best = 0, 0, 0, 0, nil, false
			it.Checkers = ownOnly(it.Checkers)
		}
		it.ForMe = true
		it.MayCheck = b.l.CanEnter && !chosen && it.Kind != "section" && it.Kind != "page" // answers are closed once the date is fixed
		it.Done = it.Chosen
		it.Own = it.Own && !chosen && othersPropose(b.l) && b.l.CanEnter
	}
	b.v.MayPropose = !chosen && b.mayAdd()
}

// pointState is the rule of a checklist for one point: whether it is done for
// the caller and whether it counts for the progress. needed: checks needed for
// a point (0: each person for themselves), assignees and marks: how many.
func pointState(needed, assignees, marks int, mine, forMe bool) (done, counts bool) {
	if needed == 0 {
		return mine, forMe
	}
	if assignees > 0 && assignees < needed {
		needed = assignees
	}
	return marks >= needed, true
}

func (b *viewBuilder) finishChecklist() {
	v := b.v
	for i := range b.items {
		it := &b.items[i]
		it.Own = it.Own && othersPropose(b.l) && b.l.CanEnter
		it.ForMe = len(it.Assignees) == 0 || slices.ContainsFunc(it.Assignees, func(a Person) bool { return a.id == b.me })
		it.MayCheck = b.l.CanEnter && (it.ForMe || b.l.CanManage)
		var counts bool
		it.Done, counts = pointState(v.Needed, len(it.Assignees), it.Marks, it.Mine, it.ForMe)
		if v.Needed > 0 {
			it.MayCheck = it.MayCheck && (!it.Done || it.Mine) // once done, only those who checked may take their check back
		}
		if counts {
			v.Total++
			if it.Done {
				v.Done++
			}
		}
	}
	v.MayPropose = b.mayAdd()
}
