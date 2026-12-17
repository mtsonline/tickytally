package auth

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
)

// Person is a suggestion while typing an e-mail address.
type Person struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// MaxSuggestions is the most people one search returns.
const MaxSuggestions = 10

// CanSuggest reports whether p gets suggestions: only people who manage
// lists or groups (admins, those who may create lists or own groups, and
// managers of a list), never guests.
func (s *Service) CanSuggest(ctx context.Context, p *Principal) (bool, error) {
	if p == nil || p.Guest() {
		return false, nil
	}
	if p.Admin() || p.perms["core.groups.own"] {
		return true, nil
	}
	for k := range p.perms {
		if strings.HasSuffix(k, ".create") {
			return true, nil
		}
	}
	var ok bool
	err := s.Pool.QueryRow(ctx, `SELECT EXISTS (`+managedLists+`)`, p.UserID).Scan(&ok)
	return ok, err
}

// managedLists selects the lists $1 manages: own lists and lists where a
// role of $1 (or of one of their groups) may edit the list or read all entries.
const managedLists = `SELECT l.id FROM lists l WHERE l.deleted_at IS NULL AND (l.owner_id=$1 OR EXISTS (
	SELECT 1 FROM role_members rm JOIN roles r ON r.id=rm.role_id
	WHERE rm.list_id=l.id AND r.perms && ARRAY['core.list.edit','core.entries.read']
	  AND (rm.user_id=$1 OR rm.group_id IN (SELECT group_id FROM user_groups WHERE user_id=$1))))`

// sharedPeople selects the people $1 already shares something with: people in
// lists $1 manages (entries, invitations, roles, groups of the list), members of
// shared groups $1 belongs to and members of $1's own private groups. Members
// of someone else's private group are not included (they must not see each other).
const sharedPeople = `WITH mine AS (` + managedLists + `)
	SELECT user_id FROM entries WHERE list_id IN (SELECT id FROM mine)
	UNION SELECT user_id FROM list_invitees WHERE list_id IN (SELECT id FROM mine)
	UNION SELECT user_id FROM role_members WHERE list_id IN (SELECT id FROM mine) AND user_id IS NOT NULL
	UNION SELECT ug.user_id FROM role_members rm JOIN user_groups ug ON ug.group_id=rm.group_id WHERE rm.list_id IN (SELECT id FROM mine)
	UNION SELECT ug.user_id FROM list_groups lg JOIN user_groups ug ON ug.group_id=lg.group_id WHERE lg.list_id IN (SELECT id FROM mine)
	UNION SELECT o.user_id FROM user_groups me JOIN groups g ON g.id=me.group_id AND g.owner_id IS NULL
		JOIN user_groups o ON o.group_id=g.id WHERE me.user_id=$1
	UNION SELECT ug.user_id FROM groups g JOIN user_groups ug ON ug.group_id=g.id WHERE g.owner_id=$1`

// Suggest finds up to MaxSuggestions people whose name or address contains q
// (at least 3 characters). Admins search everyone; others only people they
// already share a list or group with. People who switched it off, disabled
// and deleted accounts are never suggested.
func (s *Service) Suggest(ctx context.Context, p *Principal, q string) ([]Person, error) {
	if p == nil {
		return nil, apperr.Unauthorized("err.login_needed")
	}
	ok, err := s.CanSuggest(ctx, p)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.Forbidden("err.forbidden")
	}
	q = strings.ToLower(strings.TrimSpace(q))
	if n := utf8.RuneCountInString(q); n > 254 {
		return nil, apperr.BadRequest("err.bad_request")
	} else if n < 3 {
		return []Person{}, nil
	}
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	scope := `$1 > 0` // admins: everyone
	if !p.Admin() {
		scope = `u.id IN (` + sharedPeople + `)`
	}
	rows, err := s.Pool.Query(ctx, `SELECT u.name, u.email FROM users u
		WHERE u.kind IN ('user','guest') AND u.disabled_at IS NULL AND u.suggest
		  AND (u.email LIKE $2 OR lower(u.name) LIKE $2) AND `+scope+`
		ORDER BY (u.email LIKE $3 OR lower(u.name) LIKE $3) DESC, lower(u.name), u.email
		LIMIT `+strconv.Itoa(MaxSuggestions), p.UserID, "%"+esc+"%", esc+"%")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Person])
}
