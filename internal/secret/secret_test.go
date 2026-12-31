package secret

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func use(t *testing.T, cur byte, prev ...byte) {
	t.Helper()
	old := make([][]byte, 0, len(prev))
	for _, p := range prev {
		old = append(old, bytes.Repeat([]byte{p}, KeySize))
	}
	if err := Use(bytes.Repeat([]byte{cur}, KeySize), old...); err != nil {
		t.Fatal(err)
	}
}

func TestSealOpen(t *testing.T) {
	use(t, 1)
	a, err := MailBody.Seal("geheim")
	if err != nil || strings.Contains(a, "geheim") {
		t.Fatalf("%q %v", a, err)
	}
	if b, _ := MailBody.Seal("geheim"); a == b {
		t.Fatal("same text gives the same value")
	}
	if p, err := MailBody.Open(a); err != nil || p != "geheim" {
		t.Fatalf("%q %v", p, err)
	}
	if _, err := OIDCClientSecret.Open(a); !errors.Is(err, ErrValue) {
		t.Fatalf("value accepted in another column: %v", err)
	}
	// flip one character of the ciphertext
	i := len(a) - 5
	c := byte('A')
	if a[i] == c {
		c = 'B'
	}
	if _, err := MailBody.Open(a[:i] + string(c) + a[i+1:]); !errors.Is(err, ErrValue) {
		t.Fatalf("changed value accepted: %v", err)
	}
	for _, bad := range []string{"geheim", "v1:x", "v2:" + a[3:], a[:12] + "AAAA", a[:12] + "%"} {
		if _, err := MailBody.Open(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if s, err := MailBody.Seal(""); err != nil || s != "" {
		t.Fatal("empty must stay empty")
	}
}

func TestKeyChange(t *testing.T) {
	use(t, 1)
	a, _ := MailBody.Seal("x")
	use(t, 2)
	if _, err := MailBody.Open(a); !errors.Is(err, ErrKey) {
		t.Fatalf("wrong key: %v", err)
	}
	use(t, 2, 1)
	if p, err := MailBody.Open(a); err != nil || p != "x" {
		t.Fatalf("previous key: %q %v", p, err)
	}
}

func TestParseKey(t *testing.T) {
	if _, err := ParseKey(strings.Repeat("A", 43) + "=\n"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "abc", strings.Repeat("A", 44), "AAAA"} {
		if _, err := ParseKey(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
