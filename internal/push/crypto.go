package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/asn1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"time"
)

var b64 = base64.RawURLEncoding

// recordSize is the record size of the encrypted body; one record is enough
// for the small messages (RFC 8188, at most 4096 bytes for push services).
const recordSize = 4096

// encrypt encrypts a message for one device (RFC 8291, aes128gcm).
// uaPublic is the device key (p256dh), authSecret its 16-byte secret.
// random supplies the salt and the one-time server key (crypto/rand normally).
func encrypt(uaPublic, authSecret, plaintext []byte, random io.Reader) ([]byte, error) {
	if len(authSecret) != 16 {
		return nil, errors.New("push: auth secret must be 16 bytes")
	}
	ua, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, fmt.Errorf("push: device key: %w", err)
	}
	salt := make([]byte, 16)
	if _, err := io.ReadFull(random, salt); err != nil {
		return nil, err
	}
	seed := make([]byte, 32)
	if _, err := io.ReadFull(random, seed); err != nil {
		return nil, err
	}
	as, err := ecdh.P256().NewPrivateKey(seed)
	if err != nil {
		return nil, err
	}
	return encryptWith(ua, authSecret, plaintext, salt, as)
}

func encryptWith(ua *ecdh.PublicKey, authSecret, plaintext, salt []byte, as *ecdh.PrivateKey) ([]byte, error) {
	if len(plaintext)+1+16+86 > recordSize {
		return nil, errors.New("push: message too long")
	}
	secret, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPublic := as.PublicKey().Bytes()
	// IKM = HKDF(auth secret, ECDH secret, "WebPush: info" || 0x00 || ua_public || as_public, 32)
	info := append([]byte("WebPush: info\x00"), ua.Bytes()...)
	info = append(info, asPublic...)
	ikm, err := hkdf.Key(sha256.New, secret, authSecret, string(info), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// header: salt (16) || record size (4) || key id length (1) || key id (server public key)
	out := make([]byte, 0, 16+4+1+len(asPublic)+len(plaintext)+1+gcm.Overhead())
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	if len(asPublic) > 255 { // the key id length is one byte (RFC 8188); P-256 keys have 65
		return nil, errors.New("push: server key too long")
	}
	out = append(out, byte(len(asPublic))) // #nosec G115 -- checked above
	out = append(out, asPublic...)
	padded := append(append([]byte{}, plaintext...), 0x02) // 0x02: last record, no padding
	return gcm.Seal(out, nonce, padded, nil), nil
}

// vapid builds the Authorization header (RFC 8292): a JWT signed with the
// server key for the origin of the endpoint, valid for 12 hours.
func vapid(endpoint, subject string, key *ecdsa.PrivateKey, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	head := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, err := json.Marshal(map[string]any{"aud": u.Scheme + "://" + u.Host, "exp": now.Add(12 * time.Hour).Unix(), "sub": subject})
	if err != nil {
		return "", err
	}
	unsigned := head + "." + b64.EncodeToString(claims)
	sum := sha256.Sum256([]byte(unsigned))
	der, err := ecdsa.SignASN1(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig, err := rawSignature(der) // JWS wants r || s, 32 bytes each
	if err != nil {
		return "", err
	}
	pub, err := key.PublicKey.Bytes()
	if err != nil {
		return "", err
	}
	return "vapid t=" + unsigned + "." + b64.EncodeToString(sig) + ", k=" + b64.EncodeToString(pub), nil
}

// rawSignature turns an ASN.1 ECDSA signature into r || s (64 bytes).
func rawSignature(der []byte) ([]byte, error) {
	var sig struct{ R, S *big.Int }
	rest, err := asn1.Unmarshal(der, &sig)
	if err != nil || len(rest) > 0 || sig.R.Sign() <= 0 || sig.S.Sign() <= 0 || sig.R.BitLen() > 256 || sig.S.BitLen() > 256 {
		return nil, errors.New("push: bad signature")
	}
	out := make([]byte, 64)
	sig.R.FillBytes(out[:32])
	sig.S.FillBytes(out[32:])
	return out, nil
}

// newKey creates the server's VAPID key.
func newKey() (*ecdsa.PrivateKey, error) { return ecdsa.GenerateKey(elliptic.P256(), rand.Reader) }

// parseKey reads the stored private key (32 bytes).
func parseKey(d []byte) (*ecdsa.PrivateKey, error) {
	if len(d) != 32 {
		return nil, errors.New("push: bad stored key")
	}
	return ecdsa.ParseRawPrivateKey(elliptic.P256(), d)
}
