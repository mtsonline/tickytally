package lists

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/mailtpl"
	"github.com/mtsonline/tickytally/internal/plugin"
	"github.com/mtsonline/tickytally/internal/push"
)

const (
	maxItems     = 500
	maxAssignees = 50
)

// Person is someone in an item (assignee, who checked, comment author).
// Name is empty for deleted accounts; Email only for those who may read.
type Person struct {
	Name    string     `json:"name"`
	Email   string     `json:"email,omitempty"`
	At      *time.Time `json:"at,omitempty"`
	Answer  string     `json:"answer,omitempty"`  // date finding: id of the (first) answer option
	Answers []string   `json:"answers,omitempty"` // date finding: all answers of the person (several with multiple answers)
	Deleted bool       `json:"deleted,omitempty"` // the account was deleted
	Hidden  bool       `json:"hidden,omitempty"`  // anonymous list: someone else, without name
	Ref     int        `json:"ref,omitempty"`     // the same number for the same person within one view
	Me      bool       `json:"me,omitempty"`      // the caller
	id      int64
}

// Comment is a comment on an item.
type Comment struct {
	ID        int64     `json:"id"`
	Author    Person    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	Mine      bool      `json:"mine"`
	CanDelete bool      `json:"can_delete"`
}

// Item is a point of a checklist.
type Item struct {
	ID          int64          `json:"id"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	DueAt       *time.Time     `json:"due_at"`
	StartsAt    *time.Time     `json:"starts_at"` // date finding
	EndsAt      *time.Time     `json:"ends_at"`
	AllDay      bool           `json:"all_day"`           // date finding: whole days (00:00 UTC, ends_at = last day)
	Chosen      bool           `json:"chosen"`            // the final date
	Yes         int            `json:"yes"`               // date finding: promises (answers that count)
	Maybe       int            `json:"maybe"`             // the built-in "maybe"
	No          int            `json:"no"`                // all other answers
	Counts      map[string]int `json:"counts,omitempty"`  // date finding: number per answer option
	Answers     []DateAnswer   `json:"answers,omitempty"` // complex survey: the answer options of the point
	Capacity    int            `json:"capacity"`          // date finding: places (0 = unlimited)
	Full        bool           `json:"full"`              // all places are taken
	MyAnswer    string         `json:"my_answer"`         // date finding: own (first) answer (empty: none)
	MyAnswers   []string       `json:"my_answers"`        // date finding: all own answers
	Best        bool           `json:"best"`              // most promises (the built-in "maybe" counts half)
	Assignees   []Person       `json:"assignees"`
	Marks       int            `json:"marks"`    // how many have checked
	Checkers    []Person       `json:"checkers"` // who checked (only if the caller may see names)
	Mine        bool           `json:"mine"`     // the caller checked
	Done        bool           `json:"done"`
	ForMe       bool           `json:"for_me"` // the point applies to the caller (not assigned to others)
	MayCheck    bool           `json:"may_check"`
	Own         bool           `json:"own"` // date finding: the caller proposed it (may change and delete it)
	Comments    []Comment      `json:"comments"`
	// questionnaire (complex survey)
	Kind     string          `json:"kind"`               // choice, choices, yesno, scale, number, date, text, textarea, section, page
	Required bool            `json:"required"`           // must be answered before going on
	Config   *QuestionConfig `json:"config,omitempty"`   // scale and number limits
	MyValue  string          `json:"my_value,omitempty"` // own free answer
	Values   []Response      `json:"values,omitempty"`   // free answers (names as for checks)
}

// ItemsView is a checklist with its points and the progress.
type ItemsView struct {
	List  *List  `json:"list"`
	Items []Item `json:"items"`
	Model string `json:"model"` // items (checklist), dates (date finding) or poll
	// polls
	Method        string       `json:"method,omitempty"`       // choose, rank or points
	PointsTotal   int          `json:"points_total,omitempty"` // points per person (method points)
	Multiple      bool         `json:"multiple"`               // several answers allowed
	Anonymous     bool         `json:"anonymous"`              // names only for managers
	Secret        bool         `json:"secret"`                 // poll, survey: names for nobody, not even managers
	ResultsHidden bool         `json:"results_hidden"`         // results only after the poll closes
	Voters        int          `json:"voters"`                 // people who voted (0 while hidden)
	Needed        int          `json:"needed"`                 // checks per point; 0 = each person for themselves
	Done          int          `json:"done"`                   // done points (for needed 0: own)
	Total         int          `json:"total"`                  // points that count (for needed 0: those for the caller)
	MayPropose    bool         `json:"may_propose"`            // date finding: the caller may add own proposed dates
	Answers       []DateAnswer `json:"answers,omitempty"`      // date finding: answer options
	DefaultView   string       `json:"default_view"`           // date finding: list, grid or table
}

// othersPropose: in a date finding everyone who may take part may propose
// dates, in a checklist add points.
func othersPropose(l *List) bool {
	v, _ := l.Settings["others_propose"].(bool)
	w, _ := l.Settings["others_add"].(bool)
	return v || w
}

// ItemInput is a new or changed point.
type ItemInput struct {
	Title       string       `json:"title"`
	Description string       `json:"description"`
	DueAt       *time.Time   `json:"due_at"`
	StartsAt    *time.Time   `json:"starts_at"` // date finding: required
	EndsAt      *time.Time   `json:"ends_at"`
	AllDay      bool         `json:"all_day"`   // date finding: whole days, ends_at is the last day (or null)
	Capacity    int          `json:"capacity"`  // date finding, survey: places (0 = unlimited)
	Assignees   []string     `json:"assignees"` // e-mail addresses of existing accounts
	Answers     []DateAnswer `json:"answers"`   // complex survey: answer options of the point (nil keeps them)
	// questionnaire (complex survey)
	Kind     string          `json:"kind"`
	Required bool            `json:"required"`
	Config   *QuestionConfig `json:"config"`
}

// anonymity of a list: anonymous (names only for managers) and secret
// (names for nobody; secret includes anonymous).
func anonymity(l *List) (anonymous, secret bool) {
	anonymous, _ = l.Settings["anonymous"].(bool)
	secret, _ = l.Settings["secret"].(bool)
	return anonymous || secret, secret
}

func needed(l *List) int {
	n, _ := l.Settings["checks_needed"].(float64)
	return int(n)
}

func (s *Service) itemList(ctx context.Context, q db.Querier, p *auth.Principal, pid string, lock bool) (*List, error) {
	l, err := s.load(ctx, q, p, pid, lock)
	if err != nil {
		return nil, err
	}
	if _, err := itemDef(l); err != nil {
		return nil, err
	}
	return l, nil
}

func itemDef(l *List) (plugin.ListTypeDef, error) {
	def, _, ok := plugin.Type(l.Type)
	if !ok || !def.Items() {
		return def, apperr.BadRequest("err.no_items")
	}
	return def, nil
}

func uid(p *auth.Principal) int64 {
	if p == nil {
		return 0
	}
	return p.UserID
}

// Items returns the points of a checklist with the state for the caller.
func (s *Service) Items(ctx context.Context, p *auth.Principal, pid string) (*ItemsView, error) {
	l, err := s.itemList(ctx, s.Pool, p, pid, false)
	if err != nil {
		return nil, err
	}
	return s.itemsView(ctx, s.Pool, p, l)
}

func (s *Service) itemsView(ctx context.Context, q db.Querier, p *auth.Principal, l *List) (*ItemsView, error) {
	me := uid(p)
	names := l.CanRead || l.EntriesPublic || l.CanManage
	def, err := itemDef(l)
	if err != nil {
		return nil, err
	}
	dates, poll := def.Answers(), def.Model == "poll"
	v := &ItemsView{List: l, Items: []Item{}, Model: def.Model, Needed: needed(l)}
	v.Anonymous, v.Secret = anonymity(l)
	if v.Anonymous {
		names = l.CanManage
	}
	if v.Secret {
		names = false
	}
	if dates {
		v.Answers = l.dateAnswers()
		v.DefaultView, _ = l.Settings["default_view"].(string)
		if old, _ := l.Settings["table_view"].(bool); old && v.DefaultView == "" { // setting before default_view
			v.DefaultView = "table"
		}
		v.Multiple, _ = l.Settings["multiple_answers"].(bool)
		after, _ := l.Settings["results_after_close"].(bool)
		v.ResultsHidden = after && !l.Closed && !l.Expired && !l.CanManage
	}
	if poll {
		v.Method = pollMethod(l)
		if v.Method == methodPoints {
			v.PointsTotal = pointsTotal(l)
		}
		v.Multiple, _ = l.Settings["multiple"].(bool)
		v.Multiple = v.Multiple && v.Method == methodChoose
		after, _ := l.Settings["results_after_close"].(bool)
		v.ResultsHidden = after && !l.Closed && !l.Expired && !l.CanManage
	}
	order := "pos, id"
	if def.Dates() {
		order = "starts_at, id"
	}
	rows, err := q.Query(ctx, `SELECT id, title, description, due_at, starts_at, ends_at, all_day, chosen, coalesce(created_by, 0), capacity, answers,
		kind, required, config FROM list_items WHERE list_id=$1 ORDER BY `+order, l.ID)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Item, error) {
		it := Item{Assignees: []Person{}, Checkers: []Person{}, Comments: []Comment{}}
		var by int64
		var answers, config []byte
		err := r.Scan(&it.ID, &it.Title, &it.Description, &it.DueAt, &it.StartsAt, &it.EndsAt, &it.AllDay, &it.Chosen, &by, &it.Capacity, &answers,
			&it.Kind, &it.Required, &config)
		it.Own = me != 0 && by == me
		if err == nil && len(config) > 0 {
			err = json.Unmarshal(config, &it.Config)
		}
		if err == nil && def.ItemAnswers && it.Kind == "yesno" {
			it.Answers = slices.Clone(yesNoAnswers)
		} else if err == nil && def.ItemAnswers && choiceKind(it.Kind) {
			if len(answers) > 0 {
				err = json.Unmarshal(answers, &it.Answers) // a fresh slice: defaultAnswers stays untouched
			} else {
				it.Answers = slices.Clone(defaultAnswers)
			}
		}
		return it, err
	})
	if err != nil {
		return nil, err
	}
	idx := map[int64]*Item{}
	for i := range items {
		idx[items[i].ID] = &items[i]
	}
	refs := map[int64]int{}
	person := func(id int64, name, email string, kind string, at *time.Time) Person {
		if refs[id] == 0 {
			refs[id] = len(refs) + 1
		}
		pp := Person{id: id, Name: name, At: at, Ref: refs[id], Me: me != 0 && id == me}
		if kind == "deleted" {
			pp.Name, pp.Deleted = "", true
		} else if l.CanRead {
			pp.Email = email
		}
		return pp
	}
	// assignees
	rows, err = q.Query(ctx, `SELECT a.item_id, u.id, u.name, u.email, u.kind FROM item_assignees a JOIN list_items i ON i.id=a.item_id
		JOIN users u ON u.id=a.user_id WHERE i.list_id=$1 ORDER BY lower(coalesce(nullif(u.name,''), u.email))`, l.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item, id int64
		var name, email, kind string
		if err := rows.Scan(&item, &id, &name, &email, &kind); err != nil {
			rows.Close()
			return nil, err
		}
		if it := idx[item]; it != nil {
			pp := person(id, name, email, kind, nil)
			if v.Anonymous && !names && id != me { // participants of anonymous lists see no names
				pp = Person{Hidden: true, id: id}
			}
			it.Assignees = append(it.Assignees, pp)
		}
	}
	rows.Close()
	// checks
	rows, err = q.Query(ctx, `SELECT m.item_id, u.id, u.name, u.email, u.kind, m.at, m.answer FROM item_marks m JOIN list_items i ON i.id=m.item_id
		JOIN users u ON u.id=m.user_id WHERE i.list_id=$1 ORDER BY m.at`, l.ID)
	if err != nil {
		return nil, err
	}
	promised := map[[2]int64]bool{} // date finding: (item, person) already counted as a promise
	seen := map[[2]int64]int{}      // date finding: (item, person) -> position in Checkers + 1
	for rows.Next() {
		var item, id int64
		var name, email, kind, answer string
		var at time.Time
		if err := rows.Scan(&item, &id, &name, &email, &kind, &at, &answer); err != nil {
			rows.Close()
			return nil, err
		}
		it := idx[item]
		if it == nil {
			continue
		}
		promise := !dates
		if !dates { // checklist checks and poll votes are stored as "yes"
			it.Yes++
		} else {
			a, _ := findAnswer(itemAnswers(l, it), answer)
			key := [2]int64{item, id}
			promise = a.Counts && !promised[key] // a person takes one place, also with several answers
			promised[key] = promised[key] || a.Counts
			if it.Counts == nil {
				it.Counts = map[string]int{}
			}
			it.Counts[answer]++
			switch {
			case a.Counts:
				if promise {
					it.Yes++
				}
			case answer == "maybe":
				it.Maybe++
			default:
				it.No++
			}
		}
		if promise {
			it.Marks++
		}
		if id == me {
			if !it.Mine {
				it.MyAnswer = answer
			}
			it.Mine = true
			if dates {
				it.MyAnswers = append(it.MyAnswers, answer)
			}
		}
		if names || id == me {
			if n := seen[[2]int64{item, id}]; dates && n > 0 {
				c := &it.Checkers[n-1]
				c.Answers = append(c.Answers, answer)
				continue
			}
			pp := person(id, name, email, kind, &at)
			if dates {
				pp.Answer, pp.Answers = answer, []string{answer}
			}
			it.Checkers = append(it.Checkers, pp)
			seen[[2]int64{item, id}] = len(it.Checkers)
		}
	}
	rows.Close()
	// comments
	rows, err = q.Query(ctx, `SELECT c.id, c.item_id, u.id, u.name, u.email, u.kind, c.body, c.created_at FROM item_comments c
		JOIN list_items i ON i.id=c.item_id JOIN users u ON u.id=c.user_id WHERE i.list_id=$1 ORDER BY c.id`, l.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c Comment
		var item, id int64
		var name, email, kind string
		if err := rows.Scan(&c.ID, &item, &id, &name, &email, &kind, &c.Body, &c.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		if it := idx[item]; it != nil {
			c.Author = person(id, name, email, kind, nil)
			if !names && id != me && v.Anonymous { // written before the list became anonymous
				c.Author = Person{Hidden: true}
			}
			c.Mine = id == me && me != 0
			c.CanDelete = c.Mine || l.CanManage
			it.Comments = append(it.Comments, c)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if def.ItemAnswers { // free answers of a questionnaire
		rows, err = q.Query(ctx, `SELECT r.item_id, u.id, u.name, u.email, u.kind, r.at, r.value FROM item_responses r JOIN list_items i ON i.id=r.item_id
			JOIN users u ON u.id=r.user_id WHERE i.list_id=$1 ORDER BY r.at, r.item_id`, l.ID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var item, id int64
			var name, email, kind, value string
			var at time.Time
			if err := rows.Scan(&item, &id, &name, &email, &kind, &at, &value); err != nil {
				rows.Close()
				return nil, err
			}
			it := idx[item]
			if it == nil || !valueKind(it.Kind) {
				continue
			}
			if id == me {
				it.MyValue = value
			} else if v.ResultsHidden {
				continue // only the own answer until the end
			}
			who := Person{Hidden: true}
			if names || id == me {
				who = person(id, name, email, kind, &at)
			}
			it.Values = append(it.Values, Response{Who: who, Value: value})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if poll {
		best, voters := 0, map[int64]bool{}
		if v.Method != methodChoose {
			if err := ballots(ctx, q, l, v, items, idx, me, names, person); err != nil {
				return nil, err
			}
		}
		rows, err := q.Query(ctx, `SELECT DISTINCT m.user_id FROM item_marks m JOIN list_items i ON i.id=m.item_id WHERE i.list_id=$1
			UNION SELECT DISTINCT r.user_id FROM item_responses r JOIN list_items i ON i.id=r.item_id WHERE i.list_id=$1`, l.ID)
		if err != nil {
			return nil, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return nil, err
		}
		for _, x := range ids {
			voters[x] = true
		}
		for i := range items {
			it := &items[i]
			it.ForMe, it.MayCheck, it.MyAnswer = true, l.CanEnter, ""
			it.Own = it.Own && othersPropose(l) && l.CanEnter // own answer options (others may add)
			if v.ResultsHidden {                              // only the own vote
				it.Yes, it.Marks = 0, 0
				it.Values = slices.DeleteFunc(it.Values, func(r Response) bool { return !r.Who.Me })
				mine := []Person{}
				for _, c := range it.Checkers {
					if c.id == me {
						mine = append(mine, c)
					}
				}
				it.Checkers = mine
			}
			if it.Yes > best {
				best = it.Yes
			}
		}
		for i := range items {
			items[i].Best = !v.ResultsHidden && best > 0 && items[i].Yes == best
		}
		if !v.ResultsHidden {
			v.Voters = len(voters)
		}
		v.MayPropose = me != 0 && (l.CanManage || (othersPropose(l) && l.CanEnter))
		v.Items = items
		return v, nil
	}
	if dates {
		chosen := false
		best := 0
		score := func(it *Item) int {
			n := 0
			for _, a := range itemAnswers(l, it) {
				n += a.score() * it.Counts[a.ID]
			}
			return n
		}
		for i := range items {
			if sc := score(&items[i]); sc > best {
				best = sc
			}
			chosen = chosen || items[i].Chosen
		}
		for i := range items {
			it := &items[i]
			it.Full = it.Capacity > 0 && it.Marks >= it.Capacity
			it.Best = best > 0 && score(it) == best && !def.ItemAnswers // points with own answers are not compared
			if v.ResultsHidden {                                        // only the own answer until the end
				it.Yes, it.Maybe, it.No, it.Marks, it.Counts, it.Best = 0, 0, 0, 0, nil, false
				mine := []Person{}
				for _, c := range it.Checkers {
					if c.Me {
						mine = append(mine, c)
					}
				}
				it.Checkers = mine
			}
			it.ForMe = true
			it.MayCheck = l.CanEnter && !chosen && it.Kind != "section" && it.Kind != "page" // answers are closed once the date is fixed
			it.Done = it.Chosen
			it.Own = it.Own && !chosen && othersPropose(l) && l.CanEnter
		}
		v.MayPropose = me != 0 && !chosen && (l.CanManage || (othersPropose(l) && l.CanEnter))
		v.Items = items
		return v, nil
	}
	v.MayPropose = me != 0 && (l.CanManage || (othersPropose(l) && l.CanEnter))
	for i := range items {
		it := &items[i]
		it.Own = it.Own && othersPropose(l) && l.CanEnter
		assigned := false
		for _, a := range it.Assignees {
			if a.id == me {
				assigned = true
			}
		}
		it.ForMe = len(it.Assignees) == 0 || assigned
		it.MayCheck = l.CanEnter && (it.ForMe || l.CanManage)
		if v.Needed == 0 {
			it.Done = it.Mine
			if it.ForMe {
				v.Total++
				if it.Done {
					v.Done++
				}
			}
		} else {
			need := v.Needed
			if n := len(it.Assignees); n > 0 && n < need {
				need = n
			}
			it.Done = it.Marks >= need
			v.Total++
			if it.Done {
				v.Done++
			}
			// once done, only those who checked may take their check back
			if it.Done && !it.Mine {
				it.MayCheck = false
			}
		}
	}
	v.Items = items
	return v, nil
}

func (s *Service) manageItems(ctx context.Context, tx pgx.Tx, p *auth.Principal, pid string) (*List, error) {
	l, err := s.itemList(ctx, tx, p, pid, true)
	if err != nil {
		return nil, err
	}
	if !l.CanManage {
		return nil, apperr.Forbidden("err.forbidden")
	}
	return l, nil
}

func cleanItem(in *ItemInput, def plugin.ListTypeDef) error {
	if err := cleanQuestion(in, def); err != nil {
		return err
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	if (in.Title == "" && !def.Dates() && in.Kind != "page") || len([]rune(in.Title)) > 200 {
		return apperr.BadRequest("err.item_title")
	}
	if def.Dates() && in.AllDay { // the calendar day as sent, at 00:00 UTC; one day needs no end
		in.StartsAt, in.EndsAt = utcDay(in.StartsAt), utcDay(in.EndsAt)
		if in.StartsAt != nil && in.EndsAt != nil && in.EndsAt.Equal(*in.StartsAt) {
			in.EndsAt = nil
		}
	}
	if def.Dates() && (in.StartsAt == nil || (in.EndsAt != nil && !in.EndsAt.After(*in.StartsAt))) {
		return apperr.BadRequest("err.date_times")
	}
	if !def.Dates() {
		in.StartsAt, in.EndsAt, in.AllDay = nil, nil, false
	}
	if !def.ItemAnswers {
		in.Answers = nil
	}
	if def.Answers() {
		in.DueAt, in.Assignees = nil, nil
		if in.Capacity < 0 || in.Capacity > 10000 {
			return apperr.BadRequest("err.capacity")
		}
	} else {
		in.Capacity = 0
	}
	if len([]rune(in.Description)) > 2000 {
		return apperr.BadRequest("err.description")
	}
	if len(in.Assignees) > maxAssignees {
		return apperr.BadRequest("err.assignees")
	}
	return nil
}

// setAssignees replaces the people assigned to a point and returns the newly
// assigned ones (address and language, for the notification).
func (s *Service) setAssignees(ctx context.Context, tx pgx.Tx, item int64, emails []string) ([][3]string, error) {
	rows, err := tx.Query(ctx, `DELETE FROM item_assignees WHERE item_id=$1 RETURNING user_id`, item)
	if err != nil {
		return nil, err
	}
	before, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	var added [][3]string
	for _, e := range emails {
		email, err := auth.NormEmail(e)
		if err != nil {
			return nil, apperr.BadRequest("err.email")
		}
		var u int64
		var lang, tz string
		err = tx.QueryRow(ctx, `SELECT id, lang, time_zone FROM users WHERE email=$1 AND kind='user' AND disabled_at IS NULL`, email).Scan(&u, &lang, &tz)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.BadRequest("err.user_unknown")
		}
		if err != nil {
			return nil, err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO item_assignees (item_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, item, u)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() > 0 && !slices.Contains(before, u) {
			added = append(added, [3]string{email, lang, tz}) // address, language, time zone
		}
	}
	return added, nil
}

func assignMail(ctx context.Context, q db.Querier, to, lang, tz, by, list, item string, due *time.Time, link string) (string, string, error) {
	lang = langOf(lang)
	dueLine := ""
	if due != nil {
		dueLine = map[string]string{"de": "Fällig: ", "en": "Due: "}[lang] + fmtTime(*due, lang, tz)
	}
	return mailtpl.Render(ctx, q, "assigned", lang, to, map[string]string{"by": by, "list": list, "item": item, "due_line": dueLine, "link": link})
}

// SaveItem creates (id 0) or changes a point (managers).
// proposeItems loads a list where the caller may add (id 0) or change point id:
// managers always; in a date finding with "others propose" also people who may
// take part, for new and own proposals while no date is fixed.
func (s *Service) proposeItems(ctx context.Context, tx pgx.Tx, p *auth.Principal, pid string, id int64) (*List, error) {
	l, err := s.itemList(ctx, tx, p, pid, true)
	if err != nil {
		return nil, err
	}
	if l.CanManage {
		return l, nil
	}
	me := uid(p)
	if !othersPropose(l) || !l.CanEnter || me == 0 {
		return nil, apperr.Forbidden("err.forbidden")
	}
	var chosen, own bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM list_items WHERE list_id=$1 AND chosen),
		EXISTS (SELECT 1 FROM list_items WHERE list_id=$1 AND id=$2 AND created_by=$3)`, l.ID, id, me).Scan(&chosen, &own); err != nil {
		return nil, err
	}
	if chosen {
		return nil, apperr.Conflict("err.proposals_closed")
	}
	if id != 0 && !own {
		return nil, apperr.Forbidden("err.forbidden")
	}
	return l, nil
}

func (s *Service) SaveItem(ctx context.Context, p *auth.Principal, pid string, id int64, in ItemInput) (int64, error) {
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.proposeItems(ctx, tx, p, pid, id)
		if err != nil {
			return err
		}
		def, _ := itemDef(l)
		if err := cleanItem(&in, def); err != nil {
			return err
		}
		action := "item.update"
		if id == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM list_items WHERE list_id=$1`, l.ID).Scan(&n); err != nil {
				return err
			}
			if n >= maxItems {
				return apperr.Conflict("err.too_many_items")
			}
			action = "item.create"
			err = tx.QueryRow(ctx, `INSERT INTO list_items (list_id, pos, title, description, due_at, starts_at, ends_at, created_by, capacity, kind, required, config, all_day)
				VALUES ($1, coalesce((SELECT max(pos)+1 FROM list_items WHERE list_id=$1), 0), $2, $3, $4, $5, $6, nullif($7, 0), $8, $9, $10, $11, $12) RETURNING id`,
				l.ID, in.Title, in.Description, in.DueAt, in.StartsAt, in.EndsAt, uid(p), in.Capacity, in.Kind, in.Required, configJSON(in.Config), in.AllDay).Scan(&id)
		} else {
			var kind string
			err = tx.QueryRow(ctx, `SELECT kind FROM list_items WHERE id=$1 AND list_id=$2 FOR UPDATE`, id, l.ID).Scan(&kind)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("err.not_found")
			}
			if err != nil {
				return err
			}
			ok, err := kindChangeAllowed(ctx, tx, id, kind, in.Kind)
			if err != nil {
				return err
			}
			if !ok {
				return apperr.Conflict("err.question_kind_used")
			}
			_, err = tx.Exec(ctx, `UPDATE list_items SET title=$3, description=$4, due_at=$5, starts_at=$6, ends_at=$7, capacity=$8,
				kind=$9, required=$10, config=$11, all_day=$12, updated_at=now() WHERE id=$1 AND list_id=$2`,
				id, l.ID, in.Title, in.Description, in.DueAt, in.StartsAt, in.EndsAt, in.Capacity, in.Kind, in.Required, configJSON(in.Config), in.AllDay)
		}
		if err != nil {
			return err
		}
		if def.ItemAnswers && (!choiceKind(in.Kind) || in.Kind == "yesno") { // no own answer options
			if _, err := tx.Exec(ctx, `UPDATE list_items SET answers=NULL WHERE id=$1`, id); err != nil {
				return err
			}
		} else if def.ItemAnswers && in.Answers != nil { // complex survey: the point's own answer options
			var raw []byte
			if err := tx.QueryRow(ctx, `SELECT answers FROM list_items WHERE id=$1`, id).Scan(&raw); err != nil {
				return err
			}
			var old []DateAnswer
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &old); err != nil {
					return err
				}
			}
			used, err := usedItemAnswers(ctx, tx, id)
			if err != nil {
				return err
			}
			answers, err := cleanAnswers(in.Answers, old, used)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE list_items SET answers=$2 WHERE id=$1`, id, answersJSON(answers)); err != nil {
				return err
			}
		}
		var added [][3]string
		if l.CanManage { // only managers assign people
			if added, err = s.setAssignees(ctx, tx, id, in.Assignees); err != nil {
				return err
			}
		}
		by := p.Name
		if by == "" {
			by = p.Email
		}
		for _, a := range added {
			if a[0] == p.Email {
				continue // assigned oneself
			}
			subj, body, err := assignMail(ctx, tx, a[0], a[1], a[2], by, l.Title, in.Title, in.DueAt, s.BaseURL+"/#/l/"+l.PublicID)
			if err != nil {
				return err
			}
			if err := push.Notify(ctx, tx, a[0], subj, body, s.BaseURL+"/#/l/"+l.PublicID, ""); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, p.UserID, action, "item", id, nil, map[string]any{"list": l.ID, "title": in.Title, "starts_at": in.StartsAt})
	})
	return id, err
}

// DeleteItem removes a point with its checks and comments (managers; own
// proposed dates, see proposeItems).
func (s *Service) DeleteItem(ctx context.Context, p *auth.Principal, pid string, id int64) error {
	if id == 0 {
		return apperr.NotFound("err.not_found")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.proposeItems(ctx, tx, p, pid, id)
		if err != nil {
			return err
		}
		var title string
		err = tx.QueryRow(ctx, `DELETE FROM list_items WHERE id=$1 AND list_id=$2 RETURNING title`, id, l.ID).Scan(&title)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "item.delete", "item", id, map[string]any{"list": l.ID, "title": title}, nil)
	})
}

// MoveItem moves a point one place up (-1) or down (+1) (managers).
func (s *Service) MoveItem(ctx context.Context, p *auth.Principal, pid string, id int64, dir int) error {
	if dir != -1 && dir != 1 {
		return apperr.BadRequest("err.bad_request")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.manageItems(ctx, tx, p, pid)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM list_items WHERE list_id=$1 ORDER BY pos, id`, l.ID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		at := -1
		for i, x := range ids {
			if x == id {
				at = i
			}
		}
		if at < 0 {
			return apperr.NotFound("err.not_found")
		}
		to := at + dir
		if to < 0 || to >= len(ids) {
			return nil
		}
		ids[at], ids[to] = ids[to], ids[at]
		_, err = tx.Exec(ctx, `UPDATE list_items i SET pos=o.n FROM unnest($1::bigint[]) WITH ORDINALITY AS o(id, n) WHERE i.id=o.id`, ids)
		return err
	})
}

// OrderItems sets the order of the points of a list at once (form "Edit list"). ids holds
// the wanted order; points it leaves out (added meanwhile by others) keep their order after them.
func (s *Service) OrderItems(ctx context.Context, p *auth.Principal, pid string, ids []int64) error {
	if len(ids) > maxItems {
		return apperr.BadRequest("err.bad_request")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.manageItems(ctx, tx, p, pid)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM list_items WHERE list_id=$1 ORDER BY pos, id`, l.ID)
		if err != nil {
			return err
		}
		cur, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		known := make(map[int64]bool, len(cur))
		for _, x := range cur {
			known[x] = true
		}
		seen := make(map[int64]bool, len(ids))
		order := make([]int64, 0, len(cur))
		for _, x := range ids {
			if !known[x] || seen[x] {
				return apperr.BadRequest("err.bad_request")
			}
			seen[x] = true
			order = append(order, x)
		}
		for _, x := range cur {
			if !seen[x] {
				order = append(order, x)
			}
		}
		_, err = tx.Exec(ctx, `UPDATE list_items i SET pos=o.n FROM unnest($1::bigint[]) WITH ORDINALITY AS o(id, n) WHERE i.id=o.id`, order)
		return err
	})
}

// utcDay is the calendar day of t (as sent, in UTC) at 00:00 UTC.
func utcDay(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	d := time.Date(t.UTC().Year(), t.UTC().Month(), t.UTC().Day(), 0, 0, 0, 0, time.UTC)
	return &d
}

// itemFor loads a point of a list the caller may see.
func (s *Service) itemFor(ctx context.Context, tx pgx.Tx, p *auth.Principal, pid string, id int64) (*List, *Item, error) {
	l, err := s.itemList(ctx, tx, p, pid, true)
	if err != nil {
		return nil, nil, err
	}
	v, err := s.itemsView(ctx, tx, p, l)
	if err != nil {
		return nil, nil, err
	}
	for i := range v.Items {
		if v.Items[i].ID == id {
			return l, &v.Items[i], nil
		}
	}
	return nil, nil, apperr.NotFound("err.not_found")
}

// Check sets or removes the caller's check on a point (checklists) or
// vote for an answer (polls).
func (s *Service) Check(ctx context.Context, p *auth.Principal, pid string, id int64, on bool) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, it, err := s.itemFor(ctx, tx, p, pid, id)
		if err != nil {
			return err
		}
		if def, _ := itemDef(l); def.Answers() {
			return apperr.BadRequest("err.no_items")
		}
		if on == it.Mine {
			return nil
		}
		if !it.MayCheck {
			if it.Done {
				return apperr.Conflict("err.item_done")
			}
			return apperr.Forbidden("err.forbidden")
		}
		if def, _ := itemDef(l); def.Model == "poll" && pollMethod(l) != methodChoose {
			return apperr.BadRequest("err.vote_method") // rankings and points go through Ballot
		}
		if def, _ := itemDef(l); on && def.Model == "poll" {
			if multiple, _ := l.Settings["multiple"].(bool); !multiple { // one answer: the new one replaces the old
				if _, err := tx.Exec(ctx, `DELETE FROM item_marks m USING list_items i WHERE i.id=m.item_id AND i.list_id=$1 AND m.user_id=$2`, l.ID, p.UserID); err != nil {
					return err
				}
			}
		}
		if on {
			_, err = tx.Exec(ctx, `INSERT INTO item_marks (item_id, user_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, id, p.UserID)
		} else {
			_, err = tx.Exec(ctx, `DELETE FROM item_marks WHERE item_id=$1 AND user_id=$2`, id, p.UserID)
		}
		return err
	})
}

// AddComment adds a comment to a point (whoever may take part in the list).
func (s *Service) AddComment(ctx context.Context, p *auth.Principal, pid string, id int64, body string) (int64, error) {
	if p == nil {
		return 0, apperr.Unauthorized("err.login_needed")
	}
	body = strings.TrimSpace(body)
	if body == "" || len([]rune(body)) > 2000 {
		return 0, apperr.BadRequest("err.comment")
	}
	var cid int64
	err := db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, _, err := s.itemFor(ctx, tx, p, pid, id)
		if err != nil {
			return err
		}
		if !l.CanEnter && !l.CanManage {
			return apperr.Forbidden("err.forbidden")
		}
		if anon, _ := anonymity(l); anon { // comments would reveal who took part
			return apperr.BadRequest("err.no_comments")
		}
		if def, _ := itemDef(l); def.Model == "poll" { // polls have no comments
			return apperr.BadRequest("err.no_comments")
		}
		return tx.QueryRow(ctx, `INSERT INTO item_comments (item_id, user_id, body) VALUES ($1,$2,$3) RETURNING id`, id, p.UserID, body).Scan(&cid)
	})
	return cid, err
}

// DeleteComment removes a comment (author or managers).
func (s *Service) DeleteComment(ctx context.Context, p *auth.Principal, pid string, cid int64) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		l, err := s.itemList(ctx, tx, p, pid, true)
		if err != nil {
			return err
		}
		var author int64
		err = tx.QueryRow(ctx, `SELECT c.user_id FROM item_comments c JOIN list_items i ON i.id=c.item_id WHERE c.id=$1 AND i.list_id=$2`, cid, l.ID).Scan(&author)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("err.not_found")
		}
		if err != nil {
			return err
		}
		if author != p.UserID && !l.CanManage {
			return apperr.Forbidden("err.forbidden")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM item_comments WHERE id=$1`, cid); err != nil {
			return err
		}
		if author != p.UserID {
			return audit.Log(ctx, tx, p.UserID, "comment.delete", "comment", cid, nil, map[string]any{"list": l.ID})
		}
		return nil
	})
}
