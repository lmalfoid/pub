// Package webpush sends Web Push messages with the standard library only:
// payload encryption per RFC 8291 (aes128gcm, RFC 8188) and VAPID
// authorisation per RFC 8292.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var b64 = base64.RawURLEncoding

// decode accepts base64url with or without padding, as browsers vary.
func decode(s string) ([]byte, error) { return b64.DecodeString(strings.TrimRight(s, "=")) }

// VAPID is the application server's signing key. Public (base64url, 65-byte
// uncompressed point) is the applicationServerKey browsers subscribe with.
type VAPID struct {
	key    *ecdsa.PrivateKey
	Public string
}

// NewKey returns a fresh VAPID private key as base64url (the 32-byte scalar).
func NewKey() (string, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	b, err := k.Bytes()
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(b), nil
}

// ParseKey reads a key made by NewKey.
func ParseKey(s string) (*VAPID, error) {
	b, err := decode(s)
	if err != nil {
		return nil, err
	}
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), b)
	if err != nil {
		return nil, err
	}
	pub, err := k.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	return &VAPID{key: k, Public: b64.EncodeToString(pub)}, nil
}

// Encrypt seals payload for one browser (RFC 8291 §3.4): a single aes128gcm
// record with no padding. asPriv and salt are fresh per message; tests fix them.
func Encrypt(payload []byte, p256dh, auth string, asPriv *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	uaPubBytes, err := decode(p256dh)
	if err != nil {
		return nil, fmt.Errorf("p256dh: %w", err)
	}
	secret, err := decode(auth)
	if err != nil || len(secret) != 16 {
		return nil, errors.New("auth: want 16 bytes")
	}
	uaPub, err := ecdh.P256().NewPublicKey(uaPubBytes)
	if err != nil {
		return nil, fmt.Errorf("p256dh: %w", err)
	}
	shared, err := asPriv.ECDH(uaPub)
	if err != nil {
		return nil, err
	}
	asPub := asPriv.PublicKey().Bytes()
	prkKey, err := hkdf.Extract(sha256.New, shared, secret)
	if err != nil {
		return nil, err
	}
	ikm, err := hkdf.Expand(sha256.New, prkKey, "WebPush: info\x00"+string(uaPubBytes)+string(asPub), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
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
	const rs = 4096
	if len(payload)+1+16 > rs {
		return nil, errors.New("payload too large for one record")
	}
	var out bytes.Buffer
	out.Write(salt)
	binary.Write(&out, binary.BigEndian, uint32(rs))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	return gcm.Seal(out.Bytes(), nonce, append(payload, 2), nil), nil // 2: last record, no padding
}

// jwt signs the VAPID claims for the push service at aud.
func (v *VAPID) jwt(aud, sub string, exp time.Time) (string, error) {
	claims, err := json.Marshal(map[string]any{"aud": aud, "exp": exp.Unix(), "sub": sub})
	if err != nil {
		return "", err
	}
	in := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	h := sha256.Sum256([]byte(in))
	r, s, err := ecdsa.Sign(rand.Reader, v.key, h[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return in + "." + b64.EncodeToString(sig), nil
}

// pushHosts are the browsers' push services. Only these get requests, so a
// forged subscription can't point the server at another host.
var pushHosts = []string{"fcm.googleapis.com", "updates.push.services.mozilla.com", "push.apple.com", "notify.windows.com"}

// Allowed reports whether endpoint is an https URL on a known push service.
func Allowed(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(endpoint) > 1024 {
		return false
	}
	h := u.Hostname()
	for _, p := range pushHosts {
		if h == p || strings.HasSuffix(h, "."+p) {
			return true
		}
	}
	return false
}

// ErrGone means the subscription is dead (404/410): drop it.
var ErrGone = errors.New("webpush: subscription gone")

// Send encrypts payload for one subscription and posts it. sub is the VAPID
// contact (an https URL or mailto:); ttl is how long the service may hold it.
func (v *VAPID) Send(ctx context.Context, c *http.Client, endpoint, p256dh, auth string, payload []byte, sub string, ttl time.Duration) error {
	if !Allowed(endpoint) {
		return fmt.Errorf("webpush: endpoint host not allowed")
	}
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	body, err := Encrypt(payload, p256dh, auth, as, salt)
	if err != nil {
		return err
	}
	u, _ := url.Parse(endpoint)
	tok, err := v.jwt(u.Scheme+"://"+u.Host, sub, time.Now().Add(12*time.Hour))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(int(ttl.Seconds())))
	req.Header.Set("Urgency", "normal")
	req.Header.Set("Authorization", "vapid t="+tok+", k="+v.Public)
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrGone
	case resp.StatusCode >= 300:
		return fmt.Errorf("webpush: %s", resp.Status)
	}
	return nil
}
