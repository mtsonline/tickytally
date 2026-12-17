package push

import "testing"

func TestAllowedEndpoint(t *testing.T) {
	for _, ok := range []string{
		"https://fcm.googleapis.com/fcm/send/abc",
		"https://updates.push.services.mozilla.com/wpush/v2/abc",
		"https://web.push.apple.com/QGx",
		"https://wns2-par02p.notify.windows.com/w/?token=abc",
	} {
		if !allowedEndpoint(ok) {
			t.Errorf("refused %s", ok)
		}
	}
	for _, bad := range []string{
		"http://fcm.googleapis.com/fcm/send/abc",       // no TLS
		"https://fcm.googleapis.com:8443/x",            // other port
		"https://user@fcm.googleapis.com/x",            // user info
		"https://evilfcm.googleapis.com.example.com/x", // look-alike
		"https://push.apple.com.example.com/x",
		"https://notify.windows.com/x", // only sub-domains
		"https://127.0.0.1/x",
		"https://localhost/x",
		"javascript:alert(1)",
		"",
	} {
		if allowedEndpoint(bad) {
			t.Errorf("accepted %s", bad)
		}
	}
}
