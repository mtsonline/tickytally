package mail

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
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

func TestMessageICS(t *testing.T) {
	from, _ := mail.ParseAddress("Tickytally <noreply@example.com>")
	u, _ := url.Parse("file:///tmp/x")
	s := &Sender{url: u, from: from, host: "example.com"}
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n"
	msg, err := s.message("anna@example.com", "Termin", "Text", ics)
	if err != nil {
		t.Fatal(err)
	}
	m, err := mail.ReadMessage(bytes.NewReader(msg))
	if err != nil {
		t.Fatal(err)
	}
	mt, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/mixed" {
		t.Fatalf("type %q %v", mt, err)
	}
	r := multipart.NewReader(m.Body, params["boundary"])
	text, err := r.NextPart()
	if err != nil || !strings.HasPrefix(text.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("text part: %v", err)
	}
	cal, err := r.NextPart()
	if err != nil || !strings.HasPrefix(cal.Header.Get("Content-Type"), "text/calendar") || cal.FileName() != "termin.ics" {
		t.Fatalf("calendar part: %v %v", err, cal.Header)
	}
	raw, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, cal))
	if string(raw) != ics {
		t.Fatalf("ics %q", raw)
	}
}
