// Package branding keeps the look of the site that admins can change: the
// name, the accent colours for light and dark mode and a logo. Colours are
// only accepted with enough contrast (WCAG 2.2 AA, 4.5:1), and logos are
// decoded and stored again as PNG, so no metadata or foreign content stays.
package branding

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	_ "image/jpeg" // logos may be uploaded as JPEG

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/apperr"
	"github.com/mtsonline/tickytally/internal/audit"
	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/db"
)

// Default look (must match web/public/app.css).
const (
	DefaultName       = "Tickytally"
	defaultAccent     = "#2f2a8f"
	defaultAccentDark = "#a9a3ff"
	MaxLogoBytes      = 512 << 10
	MaxLogoSide       = 1024
	MaxName           = 60
)

// Background colours the accent is used on (from app.css).
var (
	lightOn = []string{"#ffffff", "#f4f3f8", "#ebe9f3"} // accent text, page, surface-2
	darkOn  = []string{"#14131a", "#1f1e27", "#2a2934"}
)

// Branding is the look as admins set it; empty values mean the default.
type Branding struct {
	Name       string `json:"name"`
	Accent     string `json:"accent"`
	AccentDark string `json:"accent_dark"`
	Logo       int    `json:"logo"` // version of the logo, 0 = none
}

// Service reads and changes the look.
type Service struct{ Pool *pgxpool.Pool }

// Get returns the current look.
func (s *Service) Get(ctx context.Context) (Branding, error) {
	var b Branding
	err := s.Pool.QueryRow(ctx, `SELECT name, accent, accent_dark, CASE WHEN logo IS NULL THEN 0 ELSE logo_version END FROM branding`).
		Scan(&b.Name, &b.Accent, &b.AccentDark, &b.Logo)
	return b, err
}

// DisplayName is the name to show.
func (b Branding) DisplayName() string {
	if b.Name == "" {
		return DefaultName
	}
	return b.Name
}

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func admin(p *auth.Principal) error {
	if p == nil {
		return apperr.Unauthorized("err.login_needed")
	}
	if !p.Admin() {
		return apperr.Forbidden("err.forbidden")
	}
	return nil
}

// Save changes name and colours (admin). Colours need 4.5:1 contrast.
func (s *Service) Save(ctx context.Context, p *auth.Principal, in Branding) error {
	if err := admin(p); err != nil {
		return err
	}
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if !utf8.ValidString(in.Name) || utf8.RuneCountInString(in.Name) > MaxName {
		return apperr.BadRequest("err.brand_name")
	}
	in.Accent, in.AccentDark = strings.ToLower(strings.TrimSpace(in.Accent)), strings.ToLower(strings.TrimSpace(in.AccentDark))
	for _, c := range []struct {
		v  string
		on []string
	}{{in.Accent, lightOn}, {in.AccentDark, darkOn}} {
		if c.v == "" {
			continue
		}
		if !hexColor.MatchString(c.v) {
			return apperr.BadRequest("err.brand_color")
		}
		for _, bg := range c.on {
			if Contrast(c.v, bg) < 4.5 {
				return apperr.BadRequest("err.brand_contrast")
			}
		}
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		var before Branding
		if err := tx.QueryRow(ctx, `SELECT name, accent, accent_dark FROM branding FOR UPDATE`).Scan(&before.Name, &before.Accent, &before.AccentDark); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE branding SET name=$1, accent=$2, accent_dark=$3, updated_at=now()`, in.Name, in.Accent, in.AccentDark); err != nil {
			return err
		}
		after := Branding{Name: in.Name, Accent: in.Accent, AccentDark: in.AccentDark}
		return audit.Log(ctx, tx, p.UserID, "branding.save", "branding", 0, before, after)
	})
}

// SetLogo stores a PNG or JPEG logo given as base64 (admin).
func (s *Service) SetLogo(ctx context.Context, p *auth.Principal, b64 string) error {
	if err := admin(p); err != nil {
		return err
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(raw) == 0 {
		return apperr.BadRequest("err.logo_format")
	}
	if len(raw) > MaxLogoBytes {
		return apperr.BadRequest("err.logo_size")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "png" && format != "jpeg") {
		return apperr.BadRequest("err.logo_format")
	}
	if cfg.Width < 16 || cfg.Height < 16 || cfg.Width > MaxLogoSide || cfg.Height > MaxLogoSide {
		return apperr.BadRequest("err.logo_size")
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return apperr.BadRequest("err.logo_format")
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, img); err != nil {
		return err
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE branding SET logo=$1, logo_version=logo_version+1, updated_at=now()`, out.Bytes()); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "branding.logo", "branding", 0, nil, map[string]any{"width": cfg.Width, "height": cfg.Height, "bytes": out.Len()})
	})
}

// DeleteLogo removes the logo (admin); the default icon is shown again.
func (s *Service) DeleteLogo(ctx context.Context, p *auth.Principal) error {
	if err := admin(p); err != nil {
		return err
	}
	return db.Tx(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE branding SET logo=NULL, logo_version=logo_version+1, updated_at=now()`); err != nil {
			return err
		}
		return audit.Log(ctx, tx, p.UserID, "branding.logo_delete", "branding", 0, nil, nil)
	})
}

// Logo returns the stored PNG, or nil.
func (s *Service) Logo(ctx context.Context) ([]byte, error) {
	var b []byte
	err := s.Pool.QueryRow(ctx, `SELECT logo FROM branding`).Scan(&b)
	return b, err
}

// CSS returns the style sheet with the accent colours (empty for the default).
func (b Branding) CSS() string {
	var sb strings.Builder
	sb.WriteString("/* Aussehen aus der Verwaltung */\n")
	if b.Accent != "" {
		fmt.Fprintf(&sb, ":root { --accent: %s; --accent-soft: %s; }\n", b.Accent, soft(b.Accent, "#ffffff", "#16151d"))
	}
	if b.AccentDark != "" {
		fmt.Fprintf(&sb, "@media (prefers-color-scheme: dark) { :root { --accent: %s; --accent-soft: %s; } }\n", b.AccentDark, soft(b.AccentDark, "#1f1e27", "#f2f1f7"))
	}
	return sb.String()
}

// ThemeColor is the colour for the browser bar.
func (b Branding) ThemeColor() string {
	if b.Accent == "" {
		return defaultAccent
	}
	return b.Accent
}

// soft mixes a little accent into the surface, as much as keeps 4.5:1 for
// the text and for the accent itself on it.
func soft(accent, surface, text string) string {
	for share := 0.2; share > 0; share -= 0.01 {
		c := mix(accent, surface, share)
		if Contrast(c, text) >= 4.5 && Contrast(c, accent) >= 4.5 {
			return c
		}
	}
	return surface
}

func rgb(c string) [3]float64 {
	var out [3]float64
	for i := range 3 {
		v, _ := strconv.ParseUint(c[1+2*i:3+2*i], 16, 8)
		out[i] = float64(v)
	}
	return out
}

func mix(a, b string, share float64) string {
	x, y := rgb(a), rgb(b)
	s := "#"
	for i := range 3 {
		s += fmt.Sprintf("%02x", int(math.Round(x[i]*share+y[i]*(1-share))))
	}
	return s
}

func luminance(c string) float64 {
	v := rgb(c)
	var l [3]float64
	for i := range 3 {
		x := v[i] / 255
		if x <= 0.04045 {
			l[i] = x / 12.92
		} else {
			l[i] = math.Pow((x+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*l[0] + 0.7152*l[1] + 0.0722*l[2]
}

// Contrast is the WCAG contrast ratio of two #rrggbb colours.
func Contrast(a, b string) float64 {
	x, y := luminance(a), luminance(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}
