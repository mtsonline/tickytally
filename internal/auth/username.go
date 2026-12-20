package auth

import (
	"context"
	"log/slog"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// ValidUsername checks an optional user name (e.g. from REMOTE_USER, the
// OIDC claim preferred_username or the LDAP attribute uid): 1 to 100
// characters, letters, digits and . _ - @ \ only. It returns the name
// trimmed; an empty name is valid (no user name).
func ValidUsername(v string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", true
	}
	if utf8.RuneCountInString(v) > 100 {
		return "", false
	}
	for _, r := range v {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("._-@\\", r) {
			return "", false
		}
	}
	return v, true
}

// keepUsername gives the account the user name of a provider if it has none
// yet and no other account uses it (names are unique without regard to case).
// A name set earlier, e.g. by an admin, is never overwritten.
func keepUsername(ctx context.Context, tx pgx.Tx, uid int64, name string) error {
	tag, err := tx.Exec(ctx, `UPDATE users SET username=$2 WHERE id=$1 AND username IS NULL
		AND NOT EXISTS (SELECT 1 FROM users o WHERE lower(o.username)=lower($2))`, uid, name)
	if err == nil && tag.RowsAffected() == 0 {
		var cur *string
		if e := tx.QueryRow(ctx, `SELECT username FROM users WHERE id=$1`, uid).Scan(&cur); e == nil && cur == nil {
			slog.Info("user name not taken over: another account has it", "user", uid)
		}
	}
	return err
}
