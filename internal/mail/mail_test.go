package mail

import (
	"net/mail"
	"net/url"
	"strings"
	"testing"
)

func TestMessage(t *testing.T) {
	from, _ := mail.ParseAddress("Tickytally <noreply@example.com>")
	u, _ := url.Parse("file:///tmp/x")
	s := &Sender{url: u, from: from, host: "example.com"}
	msg, err := s.Message("anna@example.com", "Grüße", "Zeile 1\nZeile 2 – ok")
	if err != nil {
		t.Fatal(err)
	}
	m := string(msg)
	for _, want := range []string{"To: <anna@example.com>", "Subject: =?utf-8?q?Gr=C3=BC=C3=9Fe?=", "Content-Transfer-Encoding: quoted-printable", "Zeile 1\r\nZeile 2"} {
		if !strings.Contains(m, want) {
			t.Errorf("missing %q in\n%s", want, m)
		}
	}
	if _, err := s.Message("anna@example.com", "x\r\nBcc: evil@example.com", "b"); err == nil {
		t.Error("header injection in subject accepted")
	}
	if _, err := s.Message("anna@example.com\r\nBcc: evil@example.com", "x", "b"); err == nil {
		t.Error("header injection in recipient accepted")
	}
}
