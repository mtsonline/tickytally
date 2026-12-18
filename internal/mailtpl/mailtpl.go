// Package mailtpl holds the texts of all mails the app sends. Admins can
// replace each text per language; without a replacement the built-in text
// is used. Texts are plain text with placeholders like {{title}}.
package mailtpl

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // zone names also where the system has none
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/db"
)

// Text is the subject and body of one mail in one language.
type Text struct {
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// Kind describes one mail: its placeholders and built-in texts.
type Kind struct {
	Key     string          `json:"key"`
	Vars    []string        `json:"vars"`
	Default map[string]Text `json:"-"`
}

// Langs are the languages of the mails.
var Langs = []string{"de", "en"}

// Limits for edited texts.
const (
	MaxSubject = 200
	MaxBody    = 5000
)

// Kinds lists every mail in a fixed order. Every mail contains {{link}}.
var Kinds = []Kind{
	{Key: "login", Vars: []string{"expires", "link"}, Default: map[string]Text{
		"de": {"Dein Anmelde-Link für Tickytally", "Hallo,\n\nmit diesem Link meldest du dich bei Tickytally an:\n\n{{link}}\n\nDer Link gilt einmal und 15 Minuten lang. Bestätige auf der Seite mit „Anmelden“.\nWenn du ihn nicht angefordert hast, kannst du diese Mail ignorieren.\n"},
		"en": {"Your login link for Tickytally", "Hello,\n\nopen this link to log in to Tickytally:\n\n{{link}}\n\nThe link works once and for 15 minutes. On the page, confirm with the button \"Log in\".\nIf you did not ask for it, you can ignore this mail.\n"},
	}},
	{Key: "welcome", Vars: []string{"expires", "link"}, Default: map[string]Text{
		"de": {"Willkommen bei {{site}}", "Hallo {{name}},\n\nfür dich wurde ein Konto bei {{site}} angelegt, mit der Adresse {{email}}. Mit diesem Link meldest du dich zum ersten Mal an:\n\n{{link}}\n\nDer Link gilt einmal und bis {{expires}}. Danach kannst du dich jederzeit auf der Anmeldeseite einen neuen Link schicken lassen oder einen Passkey einrichten.\nWenn du kein Konto willst, kannst du diese Mail ignorieren.\n"},
		"en": {"Welcome to {{site}}", "Hello {{name}},\n\nan account at {{site}} was created for you, with the address {{email}}. Open this link to log in for the first time:\n\n{{link}}\n\nThe link works once and until {{expires}}. After that you can always ask for a new link on the login page or set up a passkey.\nIf you do not want an account, you can ignore this mail.\n"},
	}},
	{Key: "review", Vars: []string{"title", "expires", "link"}, Default: map[string]Text{
		"de": {"Bitte prüfen: {{title}}", "Hallo,\n\nbitte prüfe deine Einträge in der Liste „{{title}}“ und bestätige sie mit „Alles korrekt“. Bei Bedarf kannst du sie vorher noch ändern:\n\n{{link}}\n\nDer Link gilt 30 Tage.\n"},
		"en": {"Please check: {{title}}", "Hello,\n\nplease check your entries in the list \"{{title}}\" and confirm them with \"All correct\". You can still change them before:\n\n{{link}}\n\nThe link works for 30 days.\n"},
	}},
	{Key: "reminder", Vars: []string{"title", "closes", "status", "link"}, Default: map[string]Text{
		"de": {"Erinnerung: {{title}}", "Hallo,\n\ndie Liste „{{title}}“ schließt am {{closes}}.\n{{status}}\n\n{{link}}\n"},
		"en": {"Reminder: {{title}}", "Hello,\n\nthe list \"{{title}}\" closes on {{closes}}.\n{{status}}\n\n{{link}}\n"},
	}},
	{Key: "remind_now", Vars: []string{"owner", "title", "status", "closes_line", "link"}, Default: map[string]Text{
		"de": {"Erinnerung: {{title}}", "Hallo,\n\n{{owner}} erinnert dich an die Liste „{{title}}“: {{status}}\n{{closes_line}}\n\n{{link}}\n"},
		"en": {"Reminder: {{title}}", "Hello,\n\n{{owner}} reminds you of the list \"{{title}}\": {{status}}\n{{closes_line}}\n\n{{link}}\n"},
	}},
	{Key: "assigned", Vars: []string{"by", "list", "item", "due_line", "link"}, Default: map[string]Text{
		"de": {"Dir zugewiesen: {{item}}", "Hallo,\n\n{{by}} hat dir in der Liste „{{list}}“ einen Punkt zugewiesen:\n\n{{item}}\n{{due_line}}\n\n{{link}}\n"},
		"en": {"Assigned to you: {{item}}", "Hello,\n\n{{by}} assigned you a point in the list \"{{list}}\":\n\n{{item}}\n{{due_line}}\n\n{{link}}\n"},
	}},
	{Key: "closes_changed", Vars: []string{"title", "closes", "link"}, Default: map[string]Text{
		"de": {"Neue Schlusszeit: {{title}}", "Hallo,\n\ndie Liste „{{title}}“ schließt jetzt am {{closes}}.\nDie Kalenderdatei ist angehängt; ein früherer Eintrag wird damit verschoben.\n\n{{link}}\n"},
		"en": {"New closing time: {{title}}", "Hello,\n\nthe list \"{{title}}\" now closes on {{closes}}.\nThe calendar file is attached; it moves an earlier entry.\n\n{{link}}\n"},
	}},
	{Key: "date_fixed", Vars: []string{"title", "when", "link"}, Default: map[string]Text{
		"de": {"Termin festgelegt: {{title}}", "Hallo,\n\nder Termin für „{{title}}“ steht fest: {{when}}.\nDie Kalenderdatei ist angehängt.\n\n{{link}}\n"},
		"en": {"Date fixed: {{title}}", "Hello,\n\nthe date for \"{{title}}\" has been fixed: {{when}}.\nThe calendar file is attached.\n\n{{link}}\n"},
	}},
	{Key: "group_added", Vars: []string{"owner", "group", "email", "link"}, Default: map[string]Text{
		"de": {"Du bist in der Gruppe „{{group}}“", "Hallo,\n\n{{owner}} hat dich in die Gruppe „{{group}}“ aufgenommen. Listen, die mit dieser Gruppe geteilt werden, siehst du nach der Anmeldung mit deiner Adresse {{email}}:\n\n{{link}}\n\nWenn du nicht in der Gruppe sein willst, kannst du in deinem Profil austreten.\n"},
		"en": {"You are in the group \"{{group}}\"", "Hello,\n\n{{owner}} added you to the group \"{{group}}\". You see lists shared with this group after logging in with your address {{email}}:\n\n{{link}}\n\nIf you do not want to be in the group, you can leave it in your profile.\n"},
	}},
	{Key: "list_added", Vars: []string{"by", "list", "opens_line", "closes_line", "link"}, Default: map[string]Text{
		"de": {"Neue Liste für dich: {{list}}", "Hallo,\n\n{{by}} hat dich zur Liste „{{list}}“ hinzugefügt.\n{{opens_line}}\n{{closes_line}}\n\n{{link}}\n"},
		"en": {"New list for you: {{list}}", "Hello,\n\n{{by}} added you to the list \"{{list}}\".\n{{opens_line}}\n{{closes_line}}\n\n{{link}}\n"},
	}},
	{Key: "poll_ended", Vars: []string{"title", "link"}, Default: map[string]Text{
		"de": {"Abstimmung beendet: {{title}}", "Hallo,\n\ndie Abstimmung „{{title}}“ ist beendet. Das Ergebnis siehst du hier:\n\n{{link}}\n"},
		"en": {"Poll ended: {{title}}", "Hello,\n\nthe poll \"{{title}}\" has ended. See the result here:\n\n{{link}}\n"},
	}},
	{Key: "waitlist_up", Vars: []string{"title", "link"}, Default: map[string]Text{
		"de": {"Du hast einen Platz: {{title}}", "Hallo,\n\nin der Liste „{{title}}“ ist ein Platz frei geworden. Dein Eintrag von der Warteliste hat ihn bekommen.\n\n{{link}}\n"},
		"en": {"You have a place: {{title}}", "Hello,\n\na place became free in the list \"{{title}}\". Your entry from the waiting list got it.\n\n{{link}}\n"},
	}},
}

// Get returns the kind with the key.
// Common are the placeholders every mail has: the recipient's name and
// address and the name of the app (Admin, Aussehen).
var Common = []string{"name", "email", "site"}

func init() {
	for i := range Kinds {
		for _, v := range Common {
			if !slices.Contains(Kinds[i].Vars, v) {
				Kinds[i].Vars = append(Kinds[i].Vars, v)
			}
		}
	}
}

// DefaultZone is the time zone of mails for people who chose none.
const DefaultZone = "Europe/Vienna"

// ValidZone reports whether tz may be stored as a person's time zone:
// ” (automatic) or an IANA name such as "Europe/Vienna" or "UTC".
func ValidZone(tz string) bool {
	if tz == "" {
		return true
	}
	if len(tz) > 64 || tz == "Local" {
		return false
	}
	_, err := time.LoadLocation(tz) // refuses paths and ".."
	return err == nil
}

// Location gives the zone of a person; ” or an unknown name means the default zone.
func Location(tz string) *time.Location {
	if tz != "" && tz != "Local" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	if loc, err := time.LoadLocation(DefaultZone); err == nil {
		return loc
	}
	return time.UTC
}

// FmtTime writes a time for mails, in the person's time zone (tz, ” = default zone).
func FmtTime(t time.Time, lang, tz string) string {
	t = t.In(Location(tz))
	if lang == "en" {
		return t.Format("2 January 2006, 15:04 MST")
	}
	return t.Format("02.01.2006, 15:04 Uhr (MST)")
}

// FmtDay formats a whole day (date finding without time): the calendar day
// as stored in UTC, the same everywhere, so no time zone is converted.
func FmtDay(t time.Time, lang string) string {
	t = t.UTC()
	if lang == "en" {
		return t.Format("Monday, 2 January 2006")
	}
	return weekdayDE[t.Weekday()] + ", " + t.Format("02.01.2006")
}

var weekdayDE = [...]string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}

// FmtWhen formats the time of a date: a whole day (or several, end = last day) or a moment.
func FmtWhen(start time.Time, end *time.Time, allDay bool, lang, tz string) string {
	if !allDay {
		return FmtTime(start, lang, tz)
	}
	if end == nil {
		return FmtDay(start, lang)
	}
	return FmtDay(start, lang) + " – " + FmtDay(*end, lang)
}

func Get(key string) (Kind, bool) {
	i := slices.IndexFunc(Kinds, func(k Kind) bool { return k.Key == key })
	if i < 0 {
		return Kind{}, false
	}
	return Kinds[i], true
}

var placeholder = regexp.MustCompile(`\{\{\s*([a-z_]+)\s*\}\}`)

// Fill replaces the placeholders in one pass, so values that look like
// placeholders stay as they are.
func Fill(s string, vars map[string]string) string {
	return placeholder.ReplaceAllStringFunc(s, func(m string) string {
		return vars[placeholder.FindStringSubmatch(m)[1]]
	})
}

var blankLines = regexp.MustCompile(`\n[ \t]*\n([ \t]*\n)+`)

func lang(l string) string {
	if l == "en" {
		return "en"
	}
	return "de"
}

// Render builds the mail of the kind in the language for the address to,
// with the admin's text if there is one. The common placeholders are
// filled here. Lines left empty by empty values are dropped, and the
// subject never contains line breaks.
func Render(ctx context.Context, q db.Querier, key, l, to string, vars map[string]string) (subject, body string, err error) {
	k, ok := Get(key)
	if !ok {
		return "", "", errors.New("mailtpl: unknown mail " + key)
	}
	l = lang(l)
	t := k.Default[l]
	err = q.QueryRow(ctx, `SELECT subject, body FROM mail_templates WHERE key=$1 AND lang=$2`, key, l).Scan(&t.Subject, &t.Body)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", "", err
	}
	var name, site string
	if err := q.QueryRow(ctx, `SELECT coalesce((SELECT name FROM users WHERE email=lower($1)), ''),
		coalesce((SELECT nullif(name, '') FROM branding LIMIT 1), 'Tickytally')`, to).Scan(&name, &site); err != nil {
		return "", "", err
	}
	all := map[string]string{"name": name, "email": to, "site": site}
	for k, v := range vars {
		all[k] = v
	}
	vars = all
	subject = strings.Join(strings.Fields(Fill(t.Subject, vars)), " ")
	body = blankLines.ReplaceAllString(Fill(t.Body, vars), "\n\n")
	return subject, body, nil
}

// Check validates an edited text: limits, only known placeholders, and
// {{link}} in the body (a mail without its link is useless).
func Check(k Kind, t Text) error {
	if strings.TrimSpace(t.Subject) == "" || strings.TrimSpace(t.Body) == "" {
		return apperr.BadRequest("err.mailtpl_empty")
	}
	if utf8.RuneCountInString(t.Subject) > MaxSubject || utf8.RuneCountInString(t.Body) > MaxBody || strings.ContainsAny(t.Subject, "\r\n") {
		return apperr.BadRequest("err.mailtpl_size")
	}
	if !utf8.ValidString(t.Subject) || !utf8.ValidString(t.Body) {
		return apperr.BadRequest("err.mailtpl_size")
	}
	for _, s := range []string{t.Subject, t.Body} {
		if strings.Contains(placeholder.ReplaceAllString(s, ""), "{{") {
			return apperr.BadRequest("err.mailtpl_unknown_var")
		}
		for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
			if !slices.Contains(k.Vars, m[1]) {
				return apperr.BadRequest("err.mailtpl_unknown_var")
			}
		}
	}
	hasLink := false
	for _, m := range placeholder.FindAllStringSubmatch(t.Body, -1) {
		hasLink = hasLink || m[1] == "link"
	}
	if !hasLink {
		return apperr.BadRequest("err.mailtpl_link")
	}
	return nil
}
