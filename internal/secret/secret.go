// Package secret encrypts the secrets the app has to keep readable for
// itself (client secret of OpenID Connect, password of the directory
// account, texts of waiting mails with login links, …) before they go into
// the database. A copy of the database alone is then not enough to use them.
//
// AES-256-GCM with a random nonce. The name of the column is authenticated
// too, so a value moved to another column does not decrypt. The key comes
// from the environment (TT_SECRET_KEY or TT_SECRET_KEY_FILE), never from
// the database.
package secret

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mtsonline/tickytally/internal/db"
)

// KeySize is the length of a key in bytes (AES-256).
const KeySize = 32

// Column is a database column that holds encrypted values.
type Column struct{ Table, Name string }

// Columns that hold encrypted values. Re-encryption with a new key goes
// through this list, and a value can only be sealed for a listed column.
var (
	OIDCClientSecret = Column{"login_settings", "oidc_client_secret"}
	OIDCVerifier     = Column{"oidc_states", "verifier"}
	OIDCIDToken      = Column{"sessions", "oidc_id_token"}
	LDAPBindPassword = Column{"directory_settings", "bind_password"}
	MailBody         = Column{"mail_outbox", "body"}
	PushMailBody     = Column{"push_outbox", "mail_body"}
	PushURL          = Column{"push_outbox", "url"} // may hold an access token
	PushPrivateKey   = Column{"push_keys", "private_key"}
)

// Columns lists all of them.
var Columns = []Column{OIDCClientSecret, OIDCVerifier, OIDCIDToken, LDAPBindPassword, MailBody, PushMailBody, PushURL, PushPrivateKey}

const version = "v1"

// legacy marks values from the time before encryption (migration 0030). Only
// Renew reads them; everywhere else they are refused.
const legacy = "plain:"

var (
	// ErrKey: the value was encrypted with a key that is not configured.
	ErrKey = errors.New("secret: encrypted with another key (check TT_SECRET_KEY)")
	// ErrValue: the value is damaged, or was not encrypted for this column.
	ErrValue  = errors.New("secret: value cannot be decrypted")
	errNoKeys = errors.New("secret: no key configured")
)

type key struct {
	id   string
	aead cipher.AEAD
}

// ring: the first key encrypts, all decrypt.
var ring atomic.Pointer[[]key]

// ParseKey reads a key as written in the environment (base64, 32 bytes).
func ParseKey(s string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != KeySize {
		return nil, fmt.Errorf("a key is %d random bytes in base64 (openssl rand -base64 %d)", KeySize, KeySize)
	}
	return b, nil
}

// Use sets the keys for the whole program: the current one and, while
// changing keys, the previous one.
func Use(current []byte, previous ...[]byte) error {
	ks := make([]key, 0, 1+len(previous))
	for _, raw := range append([][]byte{current}, previous...) {
		if len(raw) != KeySize {
			return errors.New("secret: wrong key length")
		}
		block, err := aes.NewCipher(raw)
		if err != nil {
			return err
		}
		aead, err := cipher.NewGCM(block)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(append([]byte("tickytally key id\x00"), raw...))
		ks = append(ks, key{id: hex.EncodeToString(sum[:4]), aead: aead})
	}
	ring.Store(&ks)
	return nil
}

func (c Column) aad() []byte { return []byte(version + "|" + c.Table + "." + c.Name) }

// Seal encrypts a value for its column. An empty value stays empty (it
// means "none" everywhere in the database).
func (c Column) Seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	ks := ring.Load()
	if ks == nil {
		return "", errNoKeys
	}
	k := (*ks)[0]
	nonce := make([]byte, k.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := k.aead.Seal(nonce, nonce, []byte(plain), c.aad())
	return version + ":" + k.id + ":" + base64.RawStdEncoding.EncodeToString(ct), nil
}

// Open decrypts a value of the column.
func (c Column) Open(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	ks := ring.Load()
	if ks == nil {
		return "", errNoKeys
	}
	parts := strings.SplitN(sealed, ":", 3)
	if len(parts) != 3 || parts[0] != version {
		return "", ErrValue
	}
	raw, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return "", ErrValue
	}
	for _, k := range *ks {
		if k.id != parts[1] {
			continue
		}
		n := k.aead.NonceSize()
		if len(raw) < n {
			return "", ErrValue
		}
		plain, err := k.aead.Open(nil, raw[:n], raw[n:], c.aad())
		if err != nil {
			return "", ErrValue
		}
		return string(plain), nil
	}
	return "", ErrKey
}

// Renew checks at the start that every stored value can be decrypted and
// encrypts those of a previous key, or from the time before encryption, with
// the current one. It returns how many it changed. With a wrong key it fails and changes nothing.
func Renew(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	ks := ring.Load()
	if ks == nil {
		return 0, errNoKeys
	}
	current := version + ":" + (*ks)[0].id + ":"
	n := 0
	err := db.Tx(ctx, pool, func(tx pgx.Tx) error {
		n = 0
		for _, c := range Columns {
			table, col := pgx.Identifier{c.Table}.Sanitize(), pgx.Identifier{c.Name}.Sanitize()
			rows, err := tx.Query(ctx, `SELECT ctid::text, `+col+` FROM `+table+` WHERE coalesce(`+col+`, '') <> '' AND NOT starts_with(`+col+`, $1) FOR UPDATE`, current)
			if err != nil {
				return err
			}
			type row struct{ ID, Value string }
			old, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
			if err != nil {
				return err
			}
			for _, r := range old {
				plain, old := strings.CutPrefix(r.Value, legacy)
				if !old {
					if plain, err = c.Open(r.Value); err != nil {
						return fmt.Errorf("%s.%s: %w", c.Table, c.Name, err)
					}
				}
				sealed, err := c.Seal(plain)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE `+table+` SET `+col+`=$2 WHERE ctid=$1::tid`, r.ID, sealed); err != nil {
					return err
				}
				n++
			}
		}
		return nil
	})
	return n, err
}
