package mailtpl

import (
	"strings"
	"testing"
	"time"
)

func TestFillDoesNotExpandValues(t *testing.T) {
	got := Fill("A {{title}} {{ link }} {{nope}}", map[string]string{"title": "{{link}}", "link": "L"})
	if got != "A {{link}} L " {
		t.Fatalf("fill: %q", got)
	}
}

func TestDefaultsAreValid(t *testing.T) {
	for _, k := range Kinds {
		for _, l := range Langs {
			if err := Check(k, k.Default[l]); err != nil {
				t.Errorf("%s/%s: %v", k.Key, l, err)
			}
		}
	}
}

func TestCheck(t *testing.T) {
	k, _ := Get("review")
	ok := Text{"Bitte: {{title}}", "Hallo {{title}}\n{{link}}"}
	for name, c := range map[string]struct {
		t    Text
		code string
	}{
		"ok":                   {ok, ""},
		"no link":              {Text{"S", "Hallo {{title}}"}, "err.mailtpl_link"},
		"link only in subject": {Text{"{{link}}", "Hallo"}, "err.mailtpl_link"},
		"unknown":              {Text{"S", "{{owner}} {{link}}"}, "err.mailtpl_unknown_var"},
		"malformed":            {Text{"S", "{{Title}} {{link}}"}, "err.mailtpl_unknown_var"},
		"empty":                {Text{" ", "{{link}}"}, "err.mailtpl_empty"},
		"newline":              {Text{"a\nb", "{{link}}"}, "err.mailtpl_size"},
		"long":                 {Text{"S", strings.Repeat("x", MaxBody) + "{{link}}"}, "err.mailtpl_size"},
		"bad utf8":             {Text{"S\xff", "{{link}}"}, "err.mailtpl_size"},
	} {
		err := Check(k, c.t)
		if (err == nil) != (c.code == "") || (err != nil && !strings.Contains(err.Error(), c.code)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestZones(t *testing.T) {
	for tz, ok := range map[string]bool{"": true, "UTC": true, "Europe/Vienna": true, "Asia/Kolkata": true,
		"Local": false, "../etc/passwd": false, "Nowhere/City": false} {
		if ValidZone(tz) != ok {
			t.Errorf("ValidZone(%q) = %v", tz, !ok)
		}
	}
	at := time.Date(2099, 7, 1, 10, 30, 0, 0, time.UTC)
	if got := FmtTime(at, "de", ""); got != "01.07.2099, 12:30 Uhr (CEST)" {
		t.Errorf("default zone: %s", got)
	}
	if got := FmtTime(at, "en", "Asia/Kolkata"); got != "1 July 2099, 16:00 IST" {
		t.Errorf("chosen zone: %s", got)
	}
}
