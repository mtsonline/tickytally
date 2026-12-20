package main

// trap is a deliberate bug in a security-critical place. With it built in,
// the tests named must fail; if they stay green, they do not check what
// they claim (a finding). Old must occur exactly once in File; otherwise
// the trap is outdated and must be adjusted to the code (also a finding:
// the place it guarded has moved).
type trap struct {
	ID    string
	About string // what goes wrong (English, for the report)
	File  string
	Old   string
	New   string
	Pkg   string // Go package with the tests
	Tests string // -run pattern
}

const srv = "./internal/server/"

// traps is the fixed list. It grows with every fixed security bug and every
// new security-critical place.
var traps = []trap{
	{
		ID: "csrf.header", About: "a write with the session cookie is accepted without the CSRF header",
		File: "internal/server/server.go",
		Old:  "if r.Header.Get(csrfHeader) != csrfValue || !s.sameOrigin(r) {",
		New:  "if !s.sameOrigin(r) {",
		Pkg:  srv, Tests: "^TestCSRF$",
	},
	{
		ID: "csrf.origin", About: "a write from a foreign Origin is accepted",
		File: "internal/server/server.go",
		Old:  "return err == nil && u.Scheme == s.Auth.BaseURL.Scheme && u.Host == s.Auth.BaseURL.Host",
		New:  "return err == nil && u != nil",
		Pkg:  srv, Tests: "^TestCSRF$",
	},
	{
		ID: "headers.csp", About: "pages are sent without a Content-Security-Policy",
		File: "internal/server/server.go",
		Old:  "\t\thd.Set(\"Content-Security-Policy\", ",
		New:  "\t\thd.Set(\"X-Trap-Unused\", ",
		Pkg:  srv, Tests: "^TestSecurityHeadersAndStatic$",
	},
	{
		ID: "apikey.unknown", About: "an unknown API key counts as no login instead of being refused",
		File: "internal/server/server.go",
		Old:  "\t\t\tif p, err = s.Auth.FromAPIKey(r.Context(), bearer); err != nil {\n\t\t\t\twriteErr(w, r, apperr.Unauthorized(\"err.api_key\"))\n\t\t\t\treturn\n\t\t\t}",
		New:  "\t\t\tif p, err = s.Auth.FromAPIKey(r.Context(), bearer); err != nil {\n\t\t\t\tp = nil\n\t\t\t}",
		Pkg:  srv, Tests: "^TestAPIKey$",
	},
	{
		ID: "login.reuse", About: "a login link works more than once",
		File: "internal/auth/auth.go",
		Old:  "WHERE token_hash=$1 AND used_at IS NULL AND expires_at > now()",
		New:  "WHERE token_hash=$1 AND expires_at > now()",
		Pkg:  srv, Tests: "^TestLoginLink$",
	},
	{
		ID: "login.rate", About: "more than 5 login links an hour are sent to one address",
		File: "internal/auth/auth.go",
		Old:  "\t\tif n >= linksPerHour {\n\t\t\treturn nil // silently: same answer as always\n\t\t}",
		New:  "\t\t_ = n",
		Pkg:  srv, Tests: "^TestLoginLink$",
	},
	{
		ID: "login.disabled", About: "a disabled account can still log in with a mail link",
		File: "internal/auth/auth.go",
		Old:  "\t\tcase disabled != nil:\n\t\t\treturn apperr.Forbidden(\"err.disabled\")",
		New:  "\t\tcase disabled != nil && false:\n\t\t\treturn apperr.Forbidden(\"err.disabled\")",
		Pkg:  srv, Tests: "^TestVisibilityAndGroups$",
	},
	{
		ID: "login.next-open-redirect", About: "the page after login may be on another site",
		File: "internal/auth/auth.go",
		Old:  "if n == \"\" || !strings.HasPrefix(n, \"/\") || strings.HasPrefix(n, \"//\") || strings.ContainsAny(n, \"\\\\\\r\\n\") {",
		New:  "if n == \"\" {",
		Pkg:  "./internal/auth/", Tests: "^TestSafeNext$",
	},
	{
		ID: "session.expired", About: "an expired session still logs in",
		File: "internal/auth/auth.go",
		Old:  "`SELECT user_id FROM sessions WHERE token_hash=$1 AND expires_at > now()`",
		New:  "`SELECT user_id FROM sessions WHERE token_hash=$1`",
		Pkg:  srv, Tests: "^TestSessionDays$",
	},
	{
		ID: "admin.needed", About: "administration is open to everybody",
		File: "internal/auth/admin.go",
		Old:  "func needAdmin(p *Principal) error {\n\tif !p.Admin() {",
		New:  "func needAdmin(p *Principal) error {\n\tif p == nil {",
		Pkg:  srv, Tests: "^(TestBootstrapFirst|TestListRoles|TestRetentionAndTrash)$",
	},
	{
		ID: "retention.admin", About: "retention periods can be changed by everybody",
		File: "internal/lists/retention.go",
		Old:  "\tif !p.Admin() {\n\t\treturn apperr.Forbidden(\"err.forbidden\")\n\t}",
		New:  "\tif false {\n\t\treturn apperr.Forbidden(\"err.forbidden\")\n\t}",
		Pkg:  srv, Tests: "^TestRetentionAndTrash$",
	},
	{
		ID: "group.private-owner", About: "a private group can be changed by people other than its owner",
		File: "internal/auth/mygroups.go",
		Old:  "return owner == nil || p.Admin() || (p != nil && *owner == p.UserID), nil",
		New:  "return true, nil",
		Pkg:  srv, Tests: "^TestPrivateGroups$",
	},
	{
		ID: "list.visibility", About: "every list can be seen by everybody",
		File: "internal/lists/lists.go",
		Old:  "if errors.Is(err, pgx.ErrNoRows) || (err == nil && !l.canView(p)) {",
		New:  "if errors.Is(err, pgx.ErrNoRows) {",
		Pkg:  srv, Tests: "^TestVisibilityAndGroups$",
	},
	{
		ID: "list.guests", About: "guests can see lists for logged-in people",
		File: "internal/lists/lists.go",
		Old:  "\tif p == nil || p.Guest() {\n\t\treturn false\n\t}\n\tif l.Visibility == \"authenticated\" {",
		New:  "\tif p == nil {\n\t\treturn false\n\t}\n\tif l.Visibility == \"authenticated\" {",
		Pkg:  srv, Tests: "^(TestVisibilityAndGroups|TestGuestSignup|TestInvite)$",
	},
	{
		ID: "list.redact", About: "people who may not change a list see its groups and invitation link",
		File: "internal/lists/lists.go",
		Old:  "\tif l.CanManage {\n\t\tl.Invite = l.inviteTok\n\t} else {\n\t\tl.redact()\n\t}",
		New:  "\tl.Invite = l.inviteTok",
		Pkg:  srv, Tests: "^(TestVisibilityAndGroups|TestInvite)$",
	},
	{
		ID: "list.update-manage", About: "a list can be changed without the right to edit it",
		File: "internal/lists/lists.go",
		Old:  "\t\tif !l.CanManage {\n\t\t\treturn apperr.Forbidden(\"err.forbidden\")\n\t\t}\n\t\tdef, _, ok := plugin.Type(l.Type)",
		New:  "\t\tdef, _, ok := plugin.Type(l.Type)",
		Pkg:  srv, Tests: "^(TestVisibilityAndGroups|TestListRoles)$",
	},
	{
		ID: "entry.move-manage", About: "participants can change the order of the managers",
		File: "internal/lists/lists.go",
		Old:  "\t\tif !l.CanManage {\n\t\t\treturn apperr.Forbidden(\"err.forbidden\")\n\t\t}\n\t\tvar key int64",
		New:  "\t\tvar key int64",
		Pkg:  srv, Tests: "^TestEntryOrder$",
	},
	{
		ID: "entry.foreign-change", About: "someone else's entry can be changed or deleted",
		File: "internal/lists/lists.go",
		Old:  "\tif !l.CanEditAll && (owner != p.UserID || !l.CanEnter) {",
		New:  "\tif !l.CanEditAll && !l.CanEnter {",
		Pkg:  srv, Tests: "^TestSignupFlow$",
	},
	{
		ID: "entry.others-visible", About: "participants see the entries of others on a list that does not show them",
		File: "internal/lists/lists.go",
		Old:  "\tall := l.CanRead || (l.EntriesPublic && p != nil)",
		New:  "\tall := true",
		Pkg:  srv, Tests: "^(TestSignupFlow|TestVisibilityAndGroups)$",
	},
	{
		ID: "entry.email-visible", About: "participants see the mail addresses of others",
		File: "internal/lists/lists.go",
		Old:  "\t\t\te.Email = \"\" // participants never see addresses, not even parts of them",
		New:  "",
		Pkg:  srv, Tests: "^(TestGuestSignup|TestAnonymity)$",
	},
	{
		ID: "entry.anonymous-names", About: "participants see names on an anonymous list",
		File: "internal/lists/lists.go",
		Old:  "if anon, _ := anonymity(l); anon && !l.CanRead && !l.CanManage && !e.Mine {",
		New:  "if anon, _ := anonymity(l); anon && false {",
		Pkg:  srv, Tests: "^TestAnonymity$",
	},
	{
		ID: "csv.formula", About: "a value starting with = is exported as a spreadsheet formula",
		File: "internal/lists/export.go",
		Old:  "if s != \"\" && strings.ContainsRune(\"=+-@\\t\\r\", rune(s[0])) {",
		New:  "if false {",
		Pkg:  srv, Tests: "^(TestSignupFlow|TestChecklist)$",
	},
	{
		ID: "push.endpoint-host", About: "push messages are sent to any host",
		File: "internal/push/push.go",
		Old:  "\t\tif host == h || (strings.HasPrefix(h, \".\") && strings.HasSuffix(host, h)) {",
		New:  "\t\tif host != \"\" || h == \"\" {",
		Pkg:  "./internal/push/", Tests: "^TestAllowedEndpoint$",
	},
	{
		ID: "push.endpoint-scheme", About: "push messages are sent over plain http",
		File: "internal/push/push.go",
		Old:  "if err != nil || u.Scheme != \"https\" || u.User != nil || u.Port() != \"\" || u.Host == \"\" {",
		New:  "if err != nil || u.User != nil || u.Port() != \"\" || u.Host == \"\" {",
		Pkg:  "./internal/push/", Tests: "^TestAllowedEndpoint$",
	},
	{
		ID: "oidc.state-browser", About: "an OIDC login started in another browser can be finished in this one (login CSRF)",
		File: "internal/auth/external.go",
		Old:  "return fmt.Sprintf(\"%x\", Hash(state+\"|\"+browser))",
		New:  "return fmt.Sprintf(\"%x\", Hash(state))",
		Pkg:  srv, Tests: "^TestOIDCLogin$",
	},
	{
		ID: "oidc.nonce", About: "an ID token with a wrong nonce is accepted (replay)",
		File: "internal/auth/external.go",
		Old:  "if err != nil || idt.Nonce != nonce || idt.Subject == \"\" {",
		New:  "if err != nil || idt.Subject == \"\" {",
		Pkg:  srv, Tests: "^TestOIDCLogin$",
	},
	{
		ID: "external.unverified-email", About: "an unconfirmed address from the provider takes over an existing account",
		File: "internal/auth/external.go",
		Old:  "if err != nil || !x.verified {",
		New:  "if err != nil {",
		Pkg:  srv, Tests: "^TestOIDCLogin$",
	},
	{
		ID: "external.domains", About: "addresses outside the allowed domains can log in",
		File: "internal/auth/external.go",
		Old:  "\t\t\tok = ok || dom == d",
		New:  "\t\t\tok = ok || len(dom+d) > 0",
		Pkg:  srv, Tests: "^TestOIDCLogin$",
	},
	{
		ID: "external.new-accounts", About: "unknown people get an account although the setting forbids it",
		File: "internal/auth/external.go",
		Old:  "if x.newAccounts != \"user\" && x.newAccounts != \"guest\" {",
		New:  "if x.newAccounts == \"never\" {",
		Pkg:  srv, Tests: "^(TestOIDCLogin|TestProxyLogin)$",
	},
	{
		ID: "external.disabled", About: "a disabled account logs in again through its linked provider",
		File: "internal/auth/external.go",
		Old:  "\tif err == nil {\n\t\tif disabled {\n\t\t\treturn 0, apperr.Forbidden(\"err.disabled\")\n\t\t}",
		New:  "\tif err == nil {\n\t\tif disabled && false {\n\t\t\treturn 0, apperr.Forbidden(\"err.disabled\")\n\t\t}",
		Pkg:  srv, Tests: "^TestOIDCLogin$",
	},
	{
		ID: "oidc.secret-in-audit", About: "the client secret is written to the audit log",
		File: "internal/auth/external.go",
		Old:  "\t\tbefore.OIDCClientSecret, in.OIDCClientSecret = \"\", \"\"\n",
		New:  "",
		Pkg:  srv, Tests: "^TestOIDCLogin$",
	},
	{
		ID: "identities.kept-on-delete", About: "the links to external logins stay after the account is deleted",
		File: "internal/auth/delete.go",
		Old:  "\t\t\t`DELETE FROM user_identities WHERE user_id=$1`, // links to OIDC / proxy logins\n",
		New:  "",
		Pkg:  srv, Tests: "^TestOIDCLogin$",
	},
	{
		ID: "proxy.untrusted", About: "anybody can log in by sending the proxy header",
		File: "internal/auth/external.go",
		Old:  "if err != nil || perr != nil || !trusted(addr.Unmap(), nets) {",
		New:  "if err != nil || perr != nil || (!trusted(addr.Unmap(), nets) && false) {",
		Pkg:  srv, Tests: "^TestProxyLogin$",
	},
	{
		ID: "ldap.percent", About: "a sync disables more accounts than the set limit",
		File: "internal/directory/sync.go",
		Old:  "if active > 0 && len(toDisable)*100 > active*st.MaxDisablePercent && !force {",
		New:  "if active > 0 && len(toDisable)*100 > active*st.MaxDisablePercent && force {",
		Pkg:  srv, Tests: "^TestDirectorySync$",
	},
	{
		ID: "ldap.reenable", About: "an account the admin disabled is enabled again by the sync",
		File: "internal/directory/sync.go",
		Old:  "if l.disabled && l.syncDisabled && !off {",
		New:  "if l.disabled && !off {",
		Pkg:  srv, Tests: "^TestDirectorySync$",
	},
	{
		ID: "ldap.group-rename", About: "a group from the directory can be renamed by hand",
		File: "internal/auth/admin.go",
		Old:  "if e := tx.QueryRow(ctx, `SELECT `+syncedGroup+` FROM groups g WHERE g.id=$1 AND g.name <> $2`, id, name).Scan(&synced); e == nil && synced {",
		New:  "if e := tx.QueryRow(ctx, `SELECT `+syncedGroup+` FROM groups g WHERE g.id=$1 AND g.name <> $2`, id, name).Scan(&synced); e == nil && synced && false {",
		Pkg:  srv, Tests: "^TestDirectorySync$",
	},
	{
		ID: "ldap.group-members", About: "saving a person removes their memberships in directory groups",
		File: "internal/auth/admin.go",
		Old:  "AND NOT (`+syncedGroup+`)`, id); err != nil {",
		New:  "`, id); err != nil {",
		Pkg:  srv, Tests: "^TestDirectorySync$",
	},
	{
		ID: "ldap.plain", About: "an unencrypted LDAP connection to another host is accepted",
		File: "internal/directory/settings.go",
		Old:  "\t\treturn apperr.BadRequest(\"err.ldap_plain\")",
		New:  "\t\treturn nil",
		Pkg:  "./internal/directory/", Tests: "^TestLDAPRead$",
	},
	{
		ID: "ldap.empty-password", About: "a bind DN with an empty password binds unauthenticated",
		File: "internal/directory/ldap.go",
		Old:  "if s.BindPassword == \"\" {",
		New:  "if s.BindPassword == \"\" && false {",
		Pkg:  "./internal/directory/", Tests: "^TestLDAPRead$",
	},
}
