package config

import "testing"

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
