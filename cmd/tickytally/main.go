// Command tickytally runs the server and a few administration commands.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/config"
	"github.com/mtsonline/tickytally/internal/db"
	"github.com/mtsonline/tickytally/internal/directory"
	"github.com/mtsonline/tickytally/internal/lists"
	"github.com/mtsonline/tickytally/internal/mail"
	"github.com/mtsonline/tickytally/internal/plugin"
	"github.com/mtsonline/tickytally/internal/push"
	"github.com/mtsonline/tickytally/internal/secret"
	"github.com/mtsonline/tickytally/internal/server"
	_ "github.com/mtsonline/tickytally/plugins/all"
	"github.com/mtsonline/tickytally/web"
)

// version is set when building (-ldflags "-X main.version=…").
var version = "dev"

const usage = `tickytally serve              start the server (runs pending migrations first)
tickytally admin EMAIL [NAME] create or promote an administrator
tickytally version            print the version
Settings come from environment variables, see README.`

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if len(os.Args) < 2 {
		fmt.Println(usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(ctx)
	case "admin":
		err = admin(ctx, os.Args[2:])
	case "version":
		fmt.Println(version)
	default:
		fmt.Println(usage)
		os.Exit(2)
	}
	if err != nil {
		slog.Error("failed", "err", err)
		os.Exit(1)
	}
}

type app struct {
	auth   *auth.Service
	lists  *lists.Service
	sender *mail.Sender
	push   *push.Service
	dir    *directory.Service
}

// checkEnvServers checks the addresses that go with the secrets from the
// environment. A secret without its address is not used at all.
func checkEnvServers(cfg *config.Config) error {
	switch {
	case cfg.OIDCIssuer != "" && !auth.ValidIssuer(cfg.OIDCIssuer):
		return errors.New("TT_OIDC_ISSUER must be the https address of the provider")
	case cfg.LDAPURL != "" && !directory.ValidURL(cfg.LDAPURL):
		return errors.New("TT_LDAP_URL must look like ldaps://ldap.example.com, or ldap://… for StartTLS")
	}
	for _, v := range []struct{ secret, address, secretName, addressName string }{
		{cfg.OIDCSecret, cfg.OIDCIssuer, "TT_OIDC_CLIENT_SECRET", "TT_OIDC_ISSUER"},
		{cfg.LDAPPassword, cfg.LDAPURL, "TT_LDAP_BIND_PASSWORD", "TT_LDAP_URL"},
	} {
		if v.secret != "" && v.address == "" {
			slog.Error(v.secretName + " is not used: " + v.addressName + " is missing (the server it may be sent to)")
		} else if v.secret == "" && v.address != "" {
			slog.Warn(v.addressName + " has no effect without " + v.secretName)
		}
	}
	return nil
}

func setup(ctx context.Context) (*config.Config, *app, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, err
	}
	if err := checkEnvServers(cfg); err != nil {
		return nil, nil, err
	}
	var old [][]byte
	if cfg.SecretKeyOld != nil {
		old = append(old, cfg.SecretKeyOld)
	}
	if err := secret.Use(cfg.SecretKey, old...); err != nil {
		return nil, nil, err
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, nil, err
	}
	sources := []db.Source{db.CoreSource()}
	for _, p := range plugin.All() {
		if p.Migrations != nil {
			sources = append(sources, db.Source{Name: "plugin:" + p.Manifest.ID, Files: p.Migrations})
		}
	}
	if err := db.Migrate(ctx, pool, sources); err != nil {
		return nil, nil, err
	}
	// a wrong key must stop the start, not show up later as lost settings
	if n, err := secret.Renew(ctx, pool); err != nil {
		return nil, nil, err
	} else if n > 0 {
		slog.Info("secrets in the database encrypted with TT_SECRET_KEY; TT_SECRET_KEY_OLD is not needed any more", "count", n)
	}
	sender, err := mail.NewSender(pool, cfg.SMTP, cfg.MailFrom, cfg.BaseURL.Hostname())
	if err != nil {
		return nil, nil, err
	}
	as, err := auth.New(pool, sender, cfg.BaseURL, cfg.Registration)
	if err != nil {
		return nil, nil, err
	}
	as.OIDCSecret, as.OIDCIssuer = cfg.OIDCSecret, cfg.OIDCIssuer
	if err := as.EnsureRoles(ctx); err != nil {
		return nil, nil, err
	}
	ps := push.New(pool, cfg.BaseURL.Scheme+"://"+cfg.BaseURL.Host)
	return cfg, &app{auth: as, lists: &lists.Service{Pool: pool, BaseURL: cfg.BaseURL.String()}, sender: sender, push: ps,
		dir: &directory.Service{Pool: pool, Password: cfg.LDAPPassword, URL: cfg.LDAPURL}}, nil
}

func serve(ctx context.Context) error {
	cfg, a, err := setup(ctx)
	if err != nil {
		return err
	}
	if cfg.AdminEmail != "" {
		if made, err := a.auth.BootstrapFirst(ctx, cfg.AdminEmail); err != nil {
			return fmt.Errorf("TT_ADMIN_EMAIL: %w", err)
		} else if made {
			slog.Info("administrator created from TT_ADMIN_EMAIL; log in with the e-mail link")
		}
	}
	go a.sender.Run(ctx)
	go a.push.Run(ctx)
	wake := func() { a.sender.Wake(); a.push.Wake() }
	go func() { // directory sync on its schedule (off until an admin switches it on)
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			if err := a.dir.RunDue(ctx); err != nil && ctx.Err() == nil {
				slog.Error("directory sync", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	go func() { // reminders before lists close
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			if n, err := a.lists.SendReminders(ctx); err != nil && ctx.Err() == nil {
				slog.Error("reminders", "err", err)
			} else if n > 0 {
				wake()
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			if err := a.auth.Cleanup(ctx); err != nil && ctx.Err() == nil {
				slog.Error("cleanup", "err", err)
			}
			if err := a.lists.Purge(ctx); err != nil && ctx.Err() == nil {
				slog.Error("purge", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
	s := &server.Server{Auth: a.auth, Lists: a.lists, Web: web.Public(), OpenAPI: web.OpenAPI, Version: version,
		TrustProxy: cfg.TrustProxy, Wake: wake, Push: a.push, Directory: a.dir}
	srv := &http.Server{Addr: cfg.Listen, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second}
	go func() { // #nosec G118 -- shutdown after the signal: the request contexts are already gone
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	slog.Info("listening", "addr", cfg.Listen, "url", cfg.BaseURL.String(), "version", version)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func admin(ctx context.Context, args []string) error {
	if len(args) < 1 {
		return errors.New("usage: tickytally admin EMAIL [NAME]")
	}
	name := ""
	if len(args) > 1 {
		name = args[1]
	}
	_, a, err := setup(ctx)
	if err != nil {
		return err
	}
	if _, err := a.auth.Bootstrap(ctx, args[0], name); err != nil {
		return err
	}
	fmt.Println("Administrator ready. Log in with the e-mail link on the start page.")
	return nil
}
