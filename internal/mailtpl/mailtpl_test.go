package mailtpl

import (
	"strings"
	"testing"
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
