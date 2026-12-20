package auth

import "testing"

// TestSafeNext: the page after login stays on this site.
func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                         "/",
		"/":                        "/",
		"/#/lists/ab12":            "/#/lists/ab12",
		"https://evil.example.com": "/",
		"//evil.example.com":       "/",
		"/\\evil.example.com":      "/",
		"evil":                     "/",
		"/a\r\nSet-Cookie: x=1":    "/",
	} {
		if got := SafeNext(in); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", in, got, want)
		}
	}
}
