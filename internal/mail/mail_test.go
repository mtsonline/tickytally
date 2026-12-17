package mail

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/url"
	"strings"
	"testing"
	"time"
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

func TestImplicitTLS(t *testing.T) {
	for _, c := range []struct {
		scheme, port string
		want         bool
	}{{"smtps", "465", true}, {"smtp", "465", true}, {"smtps", "2465", true}, {"smtp", "587", false}} {
		if got := implicitTLS(c.scheme, c.port); got != c.want {
			t.Errorf("implicitTLS(%s, %s) = %v", c.scheme, c.port, got)
		}
	}
}

// A server that accepts but never answers must not block the sender.
func TestSilentServerTimesOut(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	old := sessionTimeout
	sessionTimeout = 300 * time.Millisecond
	defer func() { sessionTimeout = old }()
	from, _ := mail.ParseAddress("Tickytally <noreply@example.com>")
	u, _ := url.Parse("smtp://" + ln.Addr().String())
	s := &Sender{url: u, from: from, host: "example.com"}
	start := time.Now()
	if err := s.send("anna@example.com", "x", "y", ""); err == nil {
		t.Fatal("no error from a silent server")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %v", d)
	}
}
