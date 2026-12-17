package branding

import (
	"math"
	"strings"
	"testing"
)

func TestContrast(t *testing.T) {
	if c := Contrast("#000000", "#ffffff"); math.Abs(c-21) > 0.001 {
		t.Fatalf("black/white: %v", c)
	}
	if c := Contrast("#767676", "#ffffff"); c < 4.5 || c > 4.6 {
		t.Fatalf("#767676/white: %v", c)
	}
	for _, bg := range lightOn {
		if Contrast(defaultAccent, bg) < 4.5 {
			t.Errorf("default light accent on %s", bg)
		}
	}
	for _, bg := range darkOn {
		if Contrast(defaultAccentDark, bg) < 4.5 {
			t.Errorf("default dark accent on %s", bg)
		}
	}
}

func TestCSS(t *testing.T) {
	if css := (Branding{}).CSS(); strings.Contains(css, "--accent") {
		t.Fatalf("default css: %q", css)
	}
	css := Branding{Accent: "#005a32", AccentDark: "#9be7b4"}.CSS()
	if !strings.Contains(css, ":root { --accent: #005a32; --accent-soft: #") || !strings.Contains(css, "prefers-color-scheme: dark) { :root { --accent: #9be7b4;") {
		t.Fatalf("css: %q", css)
	}
	// the soft colour keeps 4.5:1 for text and accent
	s := soft("#005a32", "#ffffff", "#16151d")
	if Contrast(s, "#16151d") < 4.5 || Contrast(s, "#005a32") < 4.5 || s == "#ffffff" {
		t.Fatalf("soft: %s", s)
	}
}
