package main

import (
	"testing"

	"github.com/mtsonline/tickytally/internal/config"
)

func TestCheckEnvServers(t *testing.T) {
	for _, c := range []struct {
		issuer, ldap string
		ok           bool
	}{
		{"", "", true},
		{"https://login.example.com/realms/firma", "ldaps://ldap.example.com", true},
		{"", "ldap://ldap.example.com:389", true}, // StartTLS is checked with the settings
		{"http://login.example.com", "", false},
		{"login.example.com", "", false},
		{"", "https://ldap.example.com", false},
		{"", "ldaps://user:pass@ldap.example.com", false},
	} {
		if err := checkEnvServers(&config.Config{OIDCIssuer: c.issuer, LDAPURL: c.ldap}); (err == nil) != c.ok {
			t.Errorf("%q %q: %v", c.issuer, c.ldap, err)
		}
	}
}
