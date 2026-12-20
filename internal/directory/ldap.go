package directory

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-ldap/ldap/v3"
	"github.com/mtsonline/tickytally/internal/apperr"
)

// Entry is one person of the directory.
type Entry struct {
	Subject  string // stable id (entryUUID, objectGUID) or the DN
	Email    string
	Name     string
	Username string // optional (attribute attr_username)
	Groups   []Group
}

// Group of the directory: DN (normalized) and shown name.
type Group struct {
	DN   string
	Name string
}

// Reader reads all people of the directory and the subjects of those the
// directory has disabled.
type Reader interface {
	Read(ctx context.Context, s Settings) (entries []Entry, disabled []string, err error)
}

// MaxEntries: a directory with more matching people stops the run instead
// of syncing a part of it.
const MaxEntries = 50000

const pageSize = 500

// LDAP reads the directory over LDAP.
type LDAP struct{}

func tlsConfig(s Settings) (*tls.Config, error) {
	u, err := url.Parse(s.URL)
	if err != nil {
		return nil, apperr.BadRequest("err.ldap_url")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname()}
	if s.CACert != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(s.CACert)) {
			return nil, apperr.BadRequest("err.ldap_ca")
		}
		cfg.RootCAs = pool
	}
	return cfg, nil
}

// connect opens a connection with TLS (ldaps or StartTLS, see checkURL)
// and binds with the service account.
func connect(s Settings) (*ldap.Conn, error) {
	if err := checkURL(s.URL, s.StartTLS); err != nil {
		return nil, err
	}
	cfg, err := tlsConfig(s)
	if err != nil {
		return nil, err
	}
	d := &net.Dialer{Timeout: 15 * time.Second}
	conn, err := ldap.DialURL(s.URL, ldap.DialWithTLSConfig(cfg), ldap.DialWithDialer(d))
	if err != nil {
		return nil, fmt.Errorf("ldap connect: %w", err)
	}
	conn.SetTimeout(60 * time.Second)
	if s.StartTLS && strings.HasPrefix(s.URL, "ldap://") {
		if err := conn.StartTLS(cfg); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("ldap starttls: %w", err)
		}
	}
	if s.BindDN != "" {
		if s.BindPassword == "" {
			// an empty password would be an unauthenticated bind that "succeeds"
			_ = conn.Close()
			return nil, apperr.BadRequest("err.ldap_password")
		}
		if err := conn.Bind(s.BindDN, s.BindPassword); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("ldap bind: %w", err)
		}
	}
	return conn, nil
}

// NormDN writes a DN in one form (types and values lower case, no spaces
// between the parts), so DNs from different attributes compare equal.
func NormDN(dn string) string {
	p, err := ldap.ParseDN(dn)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(dn))
	}
	parts := make([]string, 0, len(p.RDNs))
	for _, r := range p.RDNs {
		as := make([]string, 0, len(r.Attributes))
		for _, a := range r.Attributes {
			as = append(as, strings.ToLower(a.Type)+"="+ldap.EscapeDN(strings.ToLower(a.Value)))
		}
		parts = append(parts, strings.Join(as, "+"))
	}
	return strings.Join(parts, ",")
}

// under reports whether dn is base or below it (both normalized).
func under(dn, base string) bool {
	return base == "" || dn == base || strings.HasSuffix(dn, ","+base)
}

// firstValue returns the value of the first RDN (cn=Chor,ou=… -> Chor).
func firstValue(dn string) string {
	p, err := ldap.ParseDN(dn)
	if err != nil || len(p.RDNs) == 0 || len(p.RDNs[0].Attributes) == 0 {
		return ""
	}
	return p.RDNs[0].Attributes[0].Value
}

// subjectOf reads the stable id: text as it is, binary values (objectGUID)
// as hex.
func subjectOf(e *ldap.Entry, attr string) string {
	if attr == "" {
		return NormDN(e.DN)
	}
	raw := e.GetRawAttributeValue(attr)
	if len(raw) == 0 {
		return ""
	}
	if utf8.Valid(raw) && strings.IndexFunc(string(raw), func(r rune) bool { return !unicode.IsPrint(r) }) < 0 {
		return string(raw)
	}
	return hex.EncodeToString(raw)
}

// cleanName keeps a shown name in one line of at most 200 characters.
func cleanName(n string) string {
	n = strings.Join(strings.FieldsFunc(n, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " ")
	if utf8.RuneCountInString(n) > 200 {
		n = string([]rune(n)[:200])
	}
	return n
}

// Read implements Reader.
func (LDAP) Read(ctx context.Context, s Settings) ([]Entry, []string, error) {
	conn, err := connect(s)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = conn.Close() }()
	stop := make(chan struct{})
	defer close(stop)
	go func() { // a cancelled run closes the connection
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stop:
		}
	}()
	search := func(base, filter string, attrs []string) ([]*ldap.Entry, error) {
		res, err := conn.SearchWithPaging(ldap.NewSearchRequest(base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases,
			MaxEntries+1, 0, false, filter, attrs, nil), pageSize)
		if err != nil {
			if ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
				return nil, apperr.Conflict("err.ldap_too_many")
			}
			if ldap.IsErrorWithCode(err, ldap.LDAPResultNoSuchObject) {
				return nil, apperr.BadRequest("err.ldap_base")
			}
			return nil, fmt.Errorf("ldap search: %w", err)
		}
		if len(res.Entries) > MaxEntries {
			return nil, apperr.Conflict("err.ldap_too_many")
		}
		return res.Entries, nil
	}
	attrs := []string{s.AttrEmail, s.AttrName}
	if s.AttrUsername != "" {
		attrs = append(attrs, s.AttrUsername)
	}
	if s.AttrSubject != "" {
		attrs = append(attrs, s.AttrSubject)
	}
	if s.GroupMode == "memberof" {
		attrs = append(attrs, s.AttrGroups)
	}
	people, err := search(s.BaseDN, s.UserFilter, attrs)
	if err != nil {
		return nil, nil, err
	}
	// groups by member DN (search mode)
	byMember := map[string][]Group{}
	groupBase := NormDN(s.GroupBaseDN)
	if s.GroupMode == "search" {
		base := s.GroupBaseDN
		if base == "" {
			base = s.BaseDN
		}
		gs, err := search(base, s.GroupFilter, []string{s.GroupMemberAttr, s.GroupNameAttr})
		if err != nil {
			return nil, nil, err
		}
		for _, g := range gs {
			grp := Group{DN: NormDN(g.DN), Name: cleanName(g.GetAttributeValue(s.GroupNameAttr))}
			if grp.Name == "" {
				grp.Name = cleanName(firstValue(g.DN))
			}
			for _, m := range g.GetAttributeValues(s.GroupMemberAttr) {
				byMember[NormDN(m)] = append(byMember[NormDN(m)], grp)
			}
		}
	}
	out := make([]Entry, 0, len(people))
	for _, e := range people {
		en := Entry{Subject: subjectOf(e, s.AttrSubject), Email: strings.TrimSpace(e.GetAttributeValue(s.AttrEmail)),
			Name: cleanName(e.GetAttributeValue(s.AttrName))}
		if s.AttrUsername != "" {
			en.Username = strings.TrimSpace(e.GetAttributeValue(s.AttrUsername))
		}
		if en.Subject == "" {
			continue // without a stable id the person could not be found again
		}
		switch s.GroupMode {
		case "memberof":
			for _, dn := range e.GetAttributeValues(s.AttrGroups) {
				n := NormDN(dn)
				if under(n, groupBase) {
					en.Groups = append(en.Groups, Group{DN: n, Name: cleanName(firstValue(dn))})
				}
			}
		case "search":
			en.Groups = byMember[NormDN(e.DN)]
		}
		out = append(out, en)
	}
	var disabled []string
	if s.DisabledFilter != "" {
		attrs := []string{"1.1"} // no attributes, only the DN
		if s.AttrSubject != "" {
			attrs = []string{s.AttrSubject}
		}
		ds, err := search(s.BaseDN, "(&"+s.UserFilter+s.DisabledFilter+")", attrs)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range ds {
			if sub := subjectOf(e, s.AttrSubject); sub != "" {
				disabled = append(disabled, sub)
			}
		}
	}
	return out, disabled, nil
}

// errDryRun ends the transaction of a preview without changes.
var errDryRun = errors.New("preview")
