package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithMailName(t *testing.T) {
	cases := []struct{ from, name, want string }{
		{"listen@example.com", "", "listen@example.com"},
		{"listen@example.com", "Tickytally", `"Tickytally" <listen@example.com>`},
		{"Alt <listen@example.com>", " Musikverein ", `"Musikverein" <listen@example.com>`},
		{"listen@example.com", "Anmeldelisten Öst", "=?utf-8?q?Anmeldelisten_=C3=96st?= <listen@example.com>"},
	}
	for _, c := range cases {
		got, err := withMailName(c.from, c.name)
		if err != nil || got != c.want {
			t.Errorf("withMailName(%q, %q) = %q, %v; want %q", c.from, c.name, got, err, c.want)
		}
	}
	for _, bad := range []string{"a\r\nBcc: x@example.com", "a\nb"} {
		if _, err := withMailName("listen@example.com", bad); err == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
	if _, err := withMailName("kaputt", "Name"); err == nil {
		t.Error("bad address accepted")
	}
}

func TestSecretKey(t *testing.T) {
	for k, v := range map[string]string{"TT_DATABASE_URL": "postgres://x", "TT_BASE_URL": "https://lists.example.com", "TT_SMTP_URL": "file:///x", "TT_MAIL_FROM": "a@example.com"} {
		t.Setenv(k, v)
	}
	key := strings.Repeat("A", 43) + "="
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte(key+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		key, file, old string
		ok             bool
	}{
		{"", "", "", false}, // never without encryption
		{"kurz", "", "", false},
		{key, file, "", false}, // which one?
		{"", file + "x", "", false},
		{key, "", "kurz", false},
		{key, "", key, true},
		{"", file, "", true},
	} {
		t.Setenv("TT_SECRET_KEY", c.key)
		t.Setenv("TT_SECRET_KEY_FILE", c.file)
		t.Setenv("TT_SECRET_KEY_OLD", c.old)
		cfg, err := Load()
		if (err == nil) != c.ok || err == nil && (len(cfg.SecretKey) != 32 || (c.old != "") != (cfg.SecretKeyOld != nil)) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}
