// Package config reads the start settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	DatabaseURL  string // TT_DATABASE_URL
	Listen       string // TT_LISTEN, default :8080
	BaseURL      *url.URL
	SMTP         string // TT_SMTP_URL: smtp://user:pass@host:587, smtps://…:465 or file:///dir (development)
	MailFrom     string // TT_MAIL_FROM
	Registration bool   // TT_REGISTRATION=open lets anyone create an account by e-mail
	TrustProxy   bool   // TT_TRUST_PROXY=true: client address from X-Forwarded-For (only behind a proxy)
	AdminEmail   string // TT_ADMIN_EMAIL: becomes administrator at start, but only while there is no administrator yet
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
