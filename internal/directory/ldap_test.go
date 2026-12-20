package directory

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
)

// slapd starts a real OpenLDAP server (package slapd) with TLS on two free
// ports and returns its ldaps and ldap URL and the PEM of its CA. Without
// slapd the test is skipped, in the CI it fails.
func slapd(t *testing.T) (ldaps, plain, caPEM string) {
	t.Helper()
	bin, err := exec.LookPath("slapd")
	if err != nil {
		bin = "/usr/sbin/slapd"
		if _, err := os.Stat(bin); err != nil {
			if os.Getenv("GITHUB_ACTIONS") != "" {
				t.Fatal("slapd is missing in the CI (apt-get install slapd)")
			}
			t.Skip("slapd not installed")
		}
	}
	dir := t.TempDir()
	// CA and server certificate for 127.0.0.1
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)
	srvKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	srvDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "127.0.0.1"},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}, ca, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(srvKey)
	write := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	caPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}))
	caFile := write("ca.pem", []byte(caPEM))
	certFile := write("cert.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER}))
	keyFile := write("key.pem", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	if err := os.Mkdir(filepath.Join(dir, "db"), 0o700); err != nil {
		t.Fatal(err)
	}
	free := func() int {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		return l.Addr().(*net.TCPAddr).Port
	}
	p1, p2 := free(), free()
	conf := write("slapd.conf", fmt.Appendf(nil, `include /etc/ldap/schema/core.schema
include /etc/ldap/schema/cosine.schema
include /etc/ldap/schema/inetorgperson.schema
modulepath /usr/lib/ldap
moduleload back_mdb
moduleload memberof
pidfile %[1]s/slapd.pid
TLSCACertificateFile %[2]s
TLSCertificateFile %[3]s
TLSCertificateKeyFile %[4]s
database mdb
maxsize 10485760
suffix "dc=example,dc=com"
rootdn "cn=admin,dc=example,dc=com"
rootpw geheim
directory %[1]s/db
overlay memberof
`, dir, caFile, certFile, keyFile))
	ldaps, plain = fmt.Sprintf("ldaps://127.0.0.1:%d", p1), fmt.Sprintf("ldap://127.0.0.1:%d", p2)
	cmd := exec.Command(bin, "-f", conf, "-h", ldaps+"/ "+plain+"/", "-d", "0") // #nosec G204 -- test binary and own config
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	for i := 0; ; i++ {
		c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", p2))
		if err == nil {
			_ = c.Close()
			break
		}
		if i > 100 {
			t.Fatalf("slapd did not start: %s", out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	// content: people, a disabled person, groups
	conn, err := ldap.DialURL(plain)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.Bind("cn=admin,dc=example,dc=com", "geheim"); err != nil {
		t.Fatal(err)
	}
	add := func(dn string, attrs map[string][]string) {
		r := ldap.NewAddRequest(dn, nil)
		for k, v := range attrs {
			r.Attribute(k, v)
		}
		if err := conn.Add(r); err != nil {
			t.Fatalf("add %s: %v", dn, err)
		}
	}
	add("dc=example,dc=com", map[string][]string{"objectClass": {"dcObject", "organization"}, "dc": {"example"}, "o": {"Example"}})
	add("ou=people,dc=example,dc=com", map[string][]string{"objectClass": {"organizationalUnit"}, "ou": {"people"}})
	add("ou=groups,dc=example,dc=com", map[string][]string{"objectClass": {"organizationalUnit"}, "ou": {"groups"}})
	person := func(uid, name, mail, desc string) {
		a := map[string][]string{"objectClass": {"inetOrgPerson"}, "uid": {uid}, "cn": {name}, "sn": {name}, "displayName": {name}, "mail": {mail},
			"userPassword": {"nie-benutzt"}}
		if desc != "" {
			a["description"] = []string{desc}
		}
		add("uid="+uid+",ou=people,dc=example,dc=com", a)
	}
	person("anna", "Anna Aigner", "anna@example.com", "")
	person("bert", "Bert Berger", "bert@example.com", "")
	person("carla", "Carla Cermak", "carla@example.com", "disabled")
	add("cn=Chor,ou=groups,dc=example,dc=com", map[string][]string{"objectClass": {"groupOfNames"}, "cn": {"Chor"},
		"member": {"uid=anna,ou=people,dc=example,dc=com", "uid=bert,ou=people,dc=example,dc=com"}})
	add("cn=Vorstand,ou=groups,dc=example,dc=com", map[string][]string{"objectClass": {"groupOfNames"}, "cn": {"Vorstand"},
		"member": {"uid=anna,ou=people,dc=example,dc=com"}})
	return ldaps, plain, caPEM
}

func base(url, ca string) Settings {
	return Settings{URL: url, CACert: ca, BindDN: "cn=admin,dc=example,dc=com", BindPassword: "geheim", BaseDN: "dc=example,dc=com",
		UserFilter: "(&(objectClass=inetOrgPerson)(mail=*))", AttrSubject: "entryUUID", AttrEmail: "mail", AttrName: "displayName",
		GroupMode: "memberof", AttrGroups: "memberOf", GroupFilter: "(objectClass=groupOfNames)", GroupMemberAttr: "member", GroupNameAttr: "cn"}
}

func summary(t *testing.T, es []Entry) string {
	t.Helper()
	var out []string
	for _, e := range es {
		if len(e.Subject) != 36 { // entryUUID
			t.Fatalf("subject %q", e.Subject)
		}
		var gs []string
		for _, g := range e.Groups {
			gs = append(gs, g.Name+"="+g.DN)
		}
		slices.Sort(gs)
		out = append(out, e.Email+"|"+e.Name+"|"+strings.Join(gs, ","))
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func TestLDAPRead(t *testing.T) {
	ldaps, plain, ca := slapd(t)
	ctx := context.Background()
	want := "anna@example.com|Anna Aigner|Chor=cn=chor,ou=groups,dc=example,dc=com,Vorstand=cn=vorstand,ou=groups,dc=example,dc=com\n" +
		"bert@example.com|Bert Berger|Chor=cn=chor,ou=groups,dc=example,dc=com\ncarla@example.com|Carla Cermak|"
	// ldaps with the CA of the directory, groups from memberOf
	s := base(ldaps, ca)
	s.DisabledFilter = "(description=disabled)"
	es, off, err := LDAP{}.Read(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary(t, es); got != want {
		t.Fatalf("memberOf:\n%s\nwant\n%s", got, want)
	}
	if len(off) != 1 || len(off[0]) != 36 {
		t.Fatalf("disabled: %v", off)
	}
	// only groups below a DN
	s.GroupBaseDN = "cn=Chor,ou=groups,dc=example,dc=com"
	es, _, err = LDAP{}.Read(ctx, s)
	if err != nil || strings.Contains(summary(t, es), "Vorstand") {
		t.Fatalf("group base: %v %s", err, summary(t, es))
	}
	// StartTLS, groups found by search
	s = base(plain, ca)
	s.StartTLS, s.GroupMode = true, "search"
	es, _, err = LDAP{}.Read(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if got := summary(t, es); got != want {
		t.Fatalf("search:\n%s\nwant\n%s", got, want)
	}
	// a certificate of another CA is refused
	other, _, _ := slapdCA(t)
	if _, _, err := (LDAP{}).Read(ctx, base(ldaps, other)); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("foreign CA accepted: %v", err)
	}
	// wrong password, no password
	s = base(ldaps, ca)
	s.BindPassword = "falsch"
	if _, _, err := (LDAP{}).Read(ctx, s); err == nil {
		t.Fatal("wrong password accepted")
	}
	s.BindPassword = ""
	if _, _, err := (LDAP{}).Read(ctx, s); err == nil || !strings.Contains(err.Error(), "err.ldap_password") {
		t.Fatalf("empty password: %v", err)
	}
	// plain ldap:// only to the own machine
	if err := checkURL("ldap://ldap.example.com", false); err == nil {
		t.Fatal("plain ldap over the network accepted")
	}
	if err := checkURL(plain, false); err != nil {
		t.Fatal(err)
	}
}

// slapdCA returns the PEM of a CA that signed nothing.
func slapdCA(t *testing.T) (string, string, string) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: "Other CA"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), "", ""
}

func TestNormDN(t *testing.T) {
	for in, want := range map[string]string{
		"CN=Chor, OU=Groups,DC=Example,DC=com": "cn=chor,ou=groups,dc=example,dc=com",
		"cn=Müller\\, Anna,dc=example,dc=com":  "cn=müller\\, anna,dc=example,dc=com",
	} {
		if got := NormDN(in); got != want {
			t.Errorf("NormDN(%q) = %q, want %q", in, got, want)
		}
	}
	if !under("cn=a,ou=g,dc=x", "ou=g,dc=x") || under("cn=a,ou=gg,dc=x", "ou=g,dc=x") || !under("x", "") {
		t.Fatal("under")
	}
}
