// Package config reads the start settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mtsonline/tickytally/internal/secret"
)

type Config struct {
	DatabaseURL  string // TT_DATABASE_URL
	Listen       string // TT_LISTEN, default :8080
	BaseURL      *url.URL
	SMTP         string // TT_SMTP_URL: smtp://user:pass@host:587, smtps://…:465 or file:///dir (development)
	MailFrom     string // TT_MAIL_FROM, with TT_MAIL_NAME as the shown name if set
	Registration bool   // TT_REGISTRATION=open lets anyone create an account by e-mail
	TrustProxy   bool   // TT_TRUST_PROXY=true: client address from X-Forwarded-For (only behind a proxy)
	AdminEmail   string // TT_ADMIN_EMAIL: becomes administrator at start, but only while there is no administrator yet
	OIDCSecret   string // TT_OIDC_CLIENT_SECRET: client secret for OpenID Connect (wins over the one in the settings)
	OIDCIssuer   string // TT_OIDC_ISSUER: the only provider OIDCSecret is sent to (required with it)
	LDAPPassword string // TT_LDAP_BIND_PASSWORD: password of the directory service account (wins over the one in the settings)
	LDAPURL      string // TT_LDAP_URL: the only directory LDAPPassword is sent to (required with it)
	SecretKey    []byte // TT_SECRET_KEY or TT_SECRET_KEY_FILE: encrypts the secrets in the database
	SecretKeyOld []byte // TT_SECRET_KEY_OLD or TT_SECRET_KEY_OLD_FILE: the previous key, while changing it
}

func Load() (*Config, error) {
	c := &Config{
		DatabaseURL:  os.Getenv("TT_DATABASE_URL"),
		Listen:       env("TT_LISTEN", ":8080"),
		SMTP:         os.Getenv("TT_SMTP_URL"),
		MailFrom:     os.Getenv("TT_MAIL_FROM"),
		Registration: os.Getenv("TT_REGISTRATION") == "open",
		TrustProxy:   os.Getenv("TT_TRUST_PROXY") == "true",
		AdminEmail:   strings.TrimSpace(os.Getenv("TT_ADMIN_EMAIL")),
		OIDCSecret:   os.Getenv("TT_OIDC_CLIENT_SECRET"),
		OIDCIssuer:   strings.TrimSpace(os.Getenv("TT_OIDC_ISSUER")),
		LDAPPassword: os.Getenv("TT_LDAP_BIND_PASSWORD"),
		LDAPURL:      strings.TrimSpace(os.Getenv("TT_LDAP_URL")),
	}
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("TT_DATABASE_URL is required"))
	}
	u, err := url.Parse(os.Getenv("TT_BASE_URL"))
	switch {
	case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http"):
		errs = append(errs, errors.New("TT_BASE_URL must be the public address, e.g. https://lists.example.com"))
	case u.Scheme == "http" && u.Hostname() != "localhost":
		errs = append(errs, errors.New("TT_BASE_URL must use https (http only for localhost); passkeys need a domain name, not an IP address"))
	default:
		u.Path = strings.TrimRight(u.Path, "/")
		c.BaseURL = u
	}
	if c.SMTP == "" || c.MailFrom == "" {
		errs = append(errs, errors.New("TT_SMTP_URL and TT_MAIL_FROM are required (login works by e-mail)"))
	} else if from, err := withMailName(c.MailFrom, os.Getenv("TT_MAIL_NAME")); err != nil {
		errs = append(errs, err)
	} else {
		c.MailFrom = from
	}
	if c.SecretKey, err = keyFrom("TT_SECRET_KEY"); err != nil {
		errs = append(errs, err)
	} else if c.SecretKey == nil {
		errs = append(errs, errors.New("TT_SECRET_KEY (or TT_SECRET_KEY_FILE) is required: 32 random bytes in base64, e.g. from openssl rand -base64 32; keep a copy apart from the database backup"))
	}
	if c.SecretKeyOld, err = keyFrom("TT_SECRET_KEY_OLD"); err != nil {
		errs = append(errs, err)
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("configuration: %w", errors.Join(errs...))
	}
	return c, nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// withMailName sets the shown sender name (TT_MAIL_NAME), so mail
// programs do not show the bare address. Without a name, from stays as is.
func withMailName(from, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return from, nil
	}
	if utf8.RuneCountInString(name) > 100 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", errors.New("TT_MAIL_NAME: at most 100 characters, no line breaks")
	}
	a, err := mail.ParseAddress(from)
	if err != nil {
		return "", fmt.Errorf("TT_MAIL_FROM: %w", err)
	}
	a.Name = name
	return a.String(), nil
}

// keyFrom reads a key from NAME or from the file named by NAME_FILE.
func keyFrom(name string) ([]byte, error) {
	v, file := os.Getenv(name), os.Getenv(name+"_FILE")
	if v != "" && file != "" {
		return nil, fmt.Errorf("set only one of %s and %s_FILE", name, name)
	}
	if file != "" {
		b, err := os.ReadFile(file) // #nosec G304 G703 -- path from the administrator's environment
		if err != nil {
			return nil, fmt.Errorf("%s_FILE: %w", name, err)
		}
		v = string(b)
	}
	if strings.TrimSpace(v) == "" {
		if file != "" {
			return nil, fmt.Errorf("%s_FILE is empty", name)
		}
		return nil, nil
	}
	k, err := secret.ParseKey(v)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return k, nil
}
