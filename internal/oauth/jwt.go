package oauth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Claims are the access token claims (docs/protocol.md §5).
type Claims struct {
	Iss      string `json:"iss"`
	Sub      string `json:"sub"`
	Aud      string `json:"aud"`
	ClientID string `json:"client_id"`
	Scope    string `json:"scope"`
	GrantID  string `json:"grant_id"`
	JTI      string `json:"jti"`
	Iat      int64  `json:"iat"`
	Exp      int64  `json:"exp"`
}

// Signer signs and verifies access tokens with one Ed25519 key.
type Signer struct {
	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
}

// ErrInvalidToken is returned for malformed, tampered or expired tokens.
var ErrInvalidToken = errors.New("invalid token")

// IDTokenClaims are the OpenID Connect ID token claims.
type IDTokenClaims struct {
	Iss   string `json:"iss"`
	Sub   string `json:"sub"`
	Aud   string `json:"aud"`
	Iat   int64  `json:"iat"`
	Exp   int64  `json:"exp"`
	Nonce string `json:"nonce,omitempty"`
	Name  string `json:"name,omitempty"`
}

// LoadOrCreateSigner reads the hex-encoded 32-byte seed from path, creating it
// with mode 0600 when it does not exist.
func LoadOrCreateSigner(path string) (*Signer, error) {
	if b, err := os.ReadFile(path); err == nil {
		seed, derr := hex.DecodeString(strings.TrimSpace(string(b)))
		if derr != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("signing key %s: want %d hex-encoded bytes", path, ed25519.SeedSize)
		}
		return signerFromSeed(seed), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read signing key: %w", err)
	}
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, fmt.Errorf("generate signing key: %w", err)
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create key dir: %w", err)
		}
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(seed)), 0o600); err != nil {
		return nil, fmt.Errorf("write signing key: %w", err)
	}
	return signerFromSeed(seed), nil
}

// NewSigner returns a signer backed by a fresh random key (tests).
func NewSigner() (*Signer, error) {
	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, fmt.Errorf("generate signing key: %w", err)
	}
	return signerFromSeed(seed), nil
}

func signerFromSeed(seed []byte) *Signer {
	priv := ed25519.NewKeyFromSeed(seed)
	return &Signer{priv: priv, pub: priv.Public().(ed25519.PublicKey)}
}

// Kid returns the RFC 7638 JWK thumbprint of the public key: the key id that
// appears in every JWT header and in /jwks.json.
func (s *Signer) Kid() string {
	x := base64.RawURLEncoding.EncodeToString(s.pub)
	sum := sha256.Sum256([]byte(`{"crv":"Ed25519","kty":"OKP","x":"` + x + `"}`))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// PublicJWK returns the public key as a JSON Web Key for /jwks.json.
func (s *Signer) PublicJWK() map[string]any {
	return map[string]any{
		"kty": "OKP",
		"crv": "Ed25519",
		"x":   base64.RawURLEncoding.EncodeToString(s.pub),
		"use": "sig",
		"alg": "EdDSA",
		"kid": s.Kid(),
	}
}

func (s *Signer) header() ([]byte, error) {
	return json.Marshal(struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
		Kid string `json:"kid"`
	}{Alg: "EdDSA", Typ: "JWT", Kid: s.Kid()})
}

// signRaw signs an arbitrary claims object (an access token or an ID token).
func (s *Signer) signRaw(claims any) (string, error) {
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal claims: %w", err)
	}
	header, err := s.header()
	if err != nil {
		return "", fmt.Errorf("marshal header: %w", err)
	}
	input := base64.RawURLEncoding.EncodeToString(header) + "." +
		base64.RawURLEncoding.EncodeToString(payload)
	sig := ed25519.Sign(s.priv, []byte(input))
	return input + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// Sign returns the compact JWS for the access token claims c.
func (s *Signer) Sign(c Claims) (string, error) { return s.signRaw(c) }

// SignIDToken signs an OpenID Connect ID token.
func (s *Signer) SignIDToken(c IDTokenClaims) (string, error) { return s.signRaw(c) }

// parseRaw verifies the signature, decodes the header and returns the raw
// payload. It does not check expiry or any claim values.
func (s *Signer) parseRaw(token string) ([]byte, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrInvalidToken
	}
	header, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, ErrInvalidToken
	}
	var h struct {
		Alg string `json:"alg"`
	}
	if err := json.Unmarshal(header, &h); err != nil || h.Alg != "EdDSA" {
		return nil, ErrInvalidToken
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != ed25519.SignatureSize {
		return nil, ErrInvalidToken
	}
	if !ed25519.Verify(s.pub, []byte(parts[0]+"."+parts[1]), sig) {
		return nil, ErrInvalidToken
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrInvalidToken
	}
	return payload, nil
}

// parse verifies the signature and decodes access token claims. It does not
// check the expiry or any claim values; callers do that.
func (s *Signer) parse(token string) (Claims, error) {
	payload, err := s.parseRaw(token)
	if err != nil {
		return Claims{}, err
	}
	var c Claims
	if err := json.Unmarshal(payload, &c); err != nil {
		return Claims{}, ErrInvalidToken
	}
	return c, nil
}

// VerifyIDToken checks an ID token's signature and expiry.
func (s *Signer) VerifyIDToken(token string, now time.Time) (IDTokenClaims, error) {
	payload, err := s.parseRaw(token)
	if err != nil {
		return IDTokenClaims{}, err
	}
	var c IDTokenClaims
	if err := json.Unmarshal(payload, &c); err != nil {
		return IDTokenClaims{}, ErrInvalidToken
	}
	if c.Exp == 0 || !time.Unix(c.Exp, 0).After(now) {
		return IDTokenClaims{}, ErrInvalidToken
	}
	return c, nil
}

// Verify checks the signature and expiry and returns the claims.
func (s *Signer) Verify(token string, now time.Time) (Claims, error) {
	c, err := s.parse(token)
	if err != nil {
		return Claims{}, err
	}
	if c.Exp == 0 || !time.Unix(c.Exp, 0).After(now) {
		return Claims{}, ErrInvalidToken
	}
	if c.Iat > now.Add(5*time.Minute).Unix() {
		return Claims{}, ErrInvalidToken
	}
	return c, nil
}
