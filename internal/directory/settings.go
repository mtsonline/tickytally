// Package directory syncs people and groups from a directory (LDAP, Active
// Directory) on a schedule. It never logs anybody in: people log in as
// always (mail link, passkey, single sign-on); the directory decides who
// has an account, whether it is disabled, its name and its groups.
package directory

import (
	"context"
	"crypto/x509"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-ldap/ldap/v3"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/secret"
)

// Settings of the sync (admin). The bind password is never sent back:
// PasswordSet tells whether one is stored, an empty BindPassword on save
// keeps it, as long as the address of the directory stays the same.
type Settings struct {
	Enabled           bool       `json:"enabled"`
	URL               string     `json:"url"`
	StartTLS          bool       `json:"start_tls"`
	CACert            string     `json:"ca_cert"`
	BindDN            string     `json:"bind_dn"`
	BindPassword      string     `json:"bind_password,omitempty"`
	PasswordSet       bool       `json:"password_set"`
	PasswordEnv       bool       `json:"password_env"` // TT_LDAP_BIND_PASSWORD is set and wins
	URLEnv            bool       `json:"url_env"`      // TT_LDAP_URL is set too: the address is fixed
	URLMissing        bool       `json:"url_missing"`  // TT_LDAP_BIND_PASSWORD without TT_LDAP_URL: the sync does not run
	BaseDN            string     `json:"base_dn"`
	UserFilter        string     `json:"user_filter"`
	DisabledFilter    string     `json:"disabled_filter"`
	AttrSubject       string     `json:"attr_subject"`
	AttrEmail         string     `json:"attr_email"`
	AttrName          string     `json:"attr_name"`
	AttrUsername      string     `json:"attr_username"` // optional, e.g. uid or sAMAccountName
	GroupMode         string     `json:"group_mode"`
	AttrGroups        string     `json:"attr_groups"`
	GroupBaseDN       string     `json:"group_base_dn"`
	GroupFilter       string     `json:"group_filter"`
	GroupMemberAttr   string     `json:"group_member_attr"`
	GroupNameAttr     string     `json:"group_name_attr"`
	IntervalMinutes   int        `json:"interval_minutes"`
	CreateUsers       bool       `json:"create_users"`
	NewKind           string     `json:"new_kind"`
	DisableMissing    bool       `json:"disable_missing"`
	MaxDisablePercent int        `json:"max_disable_percent"`
	LastRunAt         *time.Time `json:"last_run_at"`
}

const cols = `enabled, url, start_tls, ca_cert, bind_dn, bind_password, base_dn, user_filter, disabled_filter, attr_subject,
	attr_email, attr_name, group_mode, attr_groups, group_base_dn, group_filter, group_member_attr, group_name_attr,
	interval_minutes, create_users, new_kind, disable_missing, max_disable_percent, last_run_at, attr_username`

func scan(row pgx.Row) (Settings, error) {
	var s Settings
	err := row.Scan(&s.Enabled, &s.URL, &s.StartTLS, &s.CACert, &s.BindDN, &s.BindPassword, &s.BaseDN, &s.UserFilter, &s.DisabledFilter,
		&s.AttrSubject, &s.AttrEmail, &s.AttrName, &s.GroupMode, &s.AttrGroups, &s.GroupBaseDN, &s.GroupFilter, &s.GroupMemberAttr,
		&s.GroupNameAttr, &s.IntervalMinutes, &s.CreateUsers, &s.NewKind, &s.DisableMissing, &s.MaxDisablePercent, &s.LastRunAt, &s.AttrUsername)
	if err == nil {
		s.BindPassword, err = secret.LDAPBindPassword.Open(s.BindPassword)
	}
	return s, err
}

// Service syncs the directory.
type Service struct {
	Pool *pgxpool.Pool
	// Password (TT_LDAP_BIND_PASSWORD) wins over the one in the settings. It
	// is only sent to URL (TT_LDAP_URL); without it the sync does not run.
	Password string
	URL      string
	// Reader reads the directory (nil: LDAP).
	Reader Reader
}

func (s *Service) reader() Reader {
	if s.Reader != nil {
		return s.Reader
	}
	return LDAP{}
}

// settings returns the settings as they apply. A password from the
// environment is only ever used with the address from the environment:
// whoever may change the settings cannot have it sent anywhere else.
func (s *Service) settings(ctx context.Context, q db.Querier) (Settings, error) {
	st, err := scan(q.QueryRow(ctx, `SELECT `+cols+` FROM directory_settings`))
	if err == nil && s.Password != "" {
		st.PasswordEnv, st.URLEnv, st.URLMissing = true, s.URL != "", s.URL == ""
		if st.BindPassword = ""; st.URLEnv {
			st.BindPassword, st.URL = s.Password, s.URL
		}
	}
	return st, err
}

// ValidURL checks an address from the environment (StartTLS is a setting).
func ValidURL(raw string) bool { return checkURL(raw, true) == nil }

func needAdmin(p *auth.Principal) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	if !p.Admin() {
		return apperr.Forbidden("err.forbidden")
	}
	return nil
}

// Get returns the settings (admin).
func (s *Service) Get(ctx context.Context, p *auth.Principal) (Settings, error) {
	if err := needAdmin(p); err != nil {
		return Settings{}, err
	}
	st, err := s.settings(ctx, s.Pool)
	st.PasswordSet, st.BindPassword = st.BindPassword != "" || st.PasswordEnv, ""
	return st, err
}

// Enabled reports whether the sync is on (synced groups are read-only then).
func (s *Service) Enabled(ctx context.Context, q db.Querier) (bool, error) {
	var on bool
	err := q.QueryRow(ctx, `SELECT enabled FROM directory_settings`).Scan(&on)
	return on, err
}

func oneLine(v string, max int) bool {
	return utf8.RuneCountInString(v) <= max && !strings.ContainsAny(v, "\r\n\t")
}

func validAttr(v string) bool {
	if v == "" || len(v) > 100 {
		return false
	}
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == ';' || r == '.') {
			return false
		}
	}
	return true
}

func validFilter(f string) bool {
	if f == "" {
		return true
	}
	_, err := ldap.CompileFilter(f)
	return err == nil && oneLine(f, 1000)
}

func validDN(d string) bool {
	if d == "" {
		return true
	}
	_, err := ldap.ParseDN(d)
	return err == nil && oneLine(d, 500)
}

// checkURL allows ldaps://, ldap:// with StartTLS, and plain ldap:// only
// to the own machine (tests): passwords and directory data never go over
// the network unencrypted.
func checkURL(raw string, startTLS bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" && u.Path != "/" || u.RawQuery != "" {
		return apperr.BadRequest("err.ldap_url")
	}
	switch u.Scheme {
	case "ldaps":
		return nil
	case "ldap":
		if startTLS {
			return nil
		}
		if ip := net.ParseIP(u.Hostname()); u.Hostname() == "localhost" || ip != nil && ip.IsLoopback() {
			return nil
		}
		return apperr.BadRequest("err.ldap_plain")
	}
	return apperr.BadRequest("err.ldap_url")
}

// Save changes the settings (admin).
func (s *Service) Save(ctx context.Context, p *auth.Principal, in Settings) error {
	if err := needAdmin(p); err != nil {
		return err
	}
	trim := func(v *string) { *v = strings.TrimSpace(*v) }
	for _, v := range []*string{&in.URL, &in.BindDN, &in.BaseDN, &in.UserFilter, &in.DisabledFilter, &in.AttrSubject, &in.AttrEmail,
		&in.AttrName, &in.AttrGroups, &in.GroupBaseDN, &in.GroupFilter, &in.GroupMemberAttr, &in.GroupNameAttr, &in.AttrUsername} {
		trim(v)
	}
	if s.Password != "" && s.URL != "" {
		in.URL = s.URL // fixed on the server
	}
	in.CACert = strings.TrimSpace(in.CACert)
	if in.UserFilter == "" {
		in.UserFilter = "(&(objectClass=person)(mail=*))"
	}
	if in.GroupFilter == "" {
		in.GroupFilter = "(objectClass=groupOfNames)"
	}
	def := func(v *string, d string) {
		if *v == "" {
			*v = d
		}
	}
	def(&in.AttrEmail, "mail")
	def(&in.AttrName, "displayName")
	def(&in.AttrGroups, "memberOf")
	def(&in.GroupMemberAttr, "member")
	def(&in.GroupNameAttr, "cn")
	switch {
	case in.URL != "" && checkURL(in.URL, in.StartTLS) != nil:
		return checkURL(in.URL, in.StartTLS)
	case in.Enabled && (in.URL == "" || in.BaseDN == ""):
		return apperr.BadRequest("err.ldap_incomplete")
	case !validDN(in.BindDN) || !validDN(in.BaseDN) || !validDN(in.GroupBaseDN):
		return apperr.BadRequest("err.ldap_dn")
	case !validFilter(in.UserFilter) || !validFilter(in.DisabledFilter) || !validFilter(in.GroupFilter):
		return apperr.BadRequest("err.ldap_filter")
	case in.AttrSubject != "" && !validAttr(in.AttrSubject), in.AttrUsername != "" && !validAttr(in.AttrUsername), !validAttr(in.AttrEmail), !validAttr(in.AttrName), !validAttr(in.AttrGroups),
		!validAttr(in.GroupMemberAttr), !validAttr(in.GroupNameAttr):
		return apperr.BadRequest("err.ldap_attr")
	case in.GroupMode != "none" && in.GroupMode != "memberof" && in.GroupMode != "search",
		in.NewKind != "user" && in.NewKind != "guest", len(in.BindPassword) > 1000:
		return apperr.BadRequest("err.bad_request")
	case in.IntervalMinutes < 5 || in.IntervalMinutes > 10080:
		return apperr.BadRequest("err.ldap_interval")
	case in.MaxDisablePercent < 0 || in.MaxDisablePercent > 100:
		return apperr.BadRequest("err.ldap_percent")
	}
	if in.CACert != "" {
		if len(in.CACert) > 20000 || !x509.NewCertPool().AppendCertsFromPEM([]byte(in.CACert)) {
			return apperr.BadRequest("err.ldap_ca")
		}
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		before, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM directory_settings FOR UPDATE`))
		if err != nil {
			return err
		}
		pw := before.BindPassword
		if in.BindPassword != "" {
			pw = in.BindPassword
		} else if pw != "" && in.URL != "" && (in.URL != before.URL || in.StartTLS != before.StartTLS) {
			// the stored password must not be sent to another server
			if s.Password == "" {
				return apperr.BadRequest("err.ldap_password_again")
			}
			pw = "" // unused while TT_LDAP_BIND_PASSWORD is set; must not go to the new server later
		}
		sealed, err := secret.LDAPBindPassword.Seal(pw)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE directory_settings SET enabled=$1, url=$2, start_tls=$3, ca_cert=$4, bind_dn=$5, bind_password=$6,
			base_dn=$7, user_filter=$8, disabled_filter=$9, attr_subject=$10, attr_email=$11, attr_name=$12, group_mode=$13, attr_groups=$14,
			group_base_dn=$15, group_filter=$16, group_member_attr=$17, group_name_attr=$18, interval_minutes=$19, create_users=$20,
			new_kind=$21, disable_missing=$22, max_disable_percent=$23, attr_username=$24`,
			in.Enabled, in.URL, in.StartTLS, in.CACert, in.BindDN, sealed, in.BaseDN, in.UserFilter, in.DisabledFilter, in.AttrSubject,
			in.AttrEmail, in.AttrName, in.GroupMode, in.AttrGroups, in.GroupBaseDN, in.GroupFilter, in.GroupMemberAttr, in.GroupNameAttr,
			in.IntervalMinutes, in.CreateUsers, in.NewKind, in.DisableMissing, in.MaxDisablePercent, in.AttrUsername); err != nil {
			return err
		}
		// the password never goes into the audit log, only whether there is one
		before.PasswordSet, in.PasswordSet = before.BindPassword != "", pw != ""
		before.BindPassword, in.BindPassword = "", ""
		in.PasswordEnv, in.URLEnv, in.URLMissing = false, false, false // read only, not settings
		in.LastRunAt = before.LastRunAt
		return audit.Log(ctx, tx, p.UserID, "directory.settings", "directory_settings", 0, before, in)
	})
}
