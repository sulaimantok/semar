package auth

import (
	"context"
	"crypto"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"
)

const (
	maxJWKSBytes      = 1 << 20 // 1 MiB
	defaultJWKSTTL    = time.Hour
	defaultMinRefresh = 30 * time.Second
	minRSAKeyBits     = 2048
)

// ErrUnknownKeyID indicates the requested JWT kid was not present in the JWKS.
var ErrUnknownKeyID = errors.New("oidc: signing key not found in JWKS")

// JWK holds a parsed signing public key from a JWKS document.
type JWK struct {
	Kid string
	Alg string
	Key crypto.PublicKey
}

// JWKSCache fetches and caches JWKS signing keys with rate-limited unknown-kid
// refreshes to prevent outbound DoS.
type JWKSCache struct {
	client     *http.Client
	ttl        time.Duration
	minRefresh time.Duration
	now        func() time.Time

	fetchMu sync.Mutex

	mu          sync.Mutex
	uri         string
	keys        map[string]JWK
	keyless     *JWK
	fetchedAt   time.Time
	lastRefresh time.Time
}

// NewJWKSCache builds a cache using client (which must enforce redirect and
// TLS policies) and the given TTL and minimum forced-refresh interval.
func NewJWKSCache(client *http.Client, ttl, minRefresh time.Duration, now func() time.Time) *JWKSCache {
	if ttl <= 0 {
		ttl = defaultJWKSTTL
	}
	if minRefresh <= 0 {
		minRefresh = defaultMinRefresh
	}
	if now == nil {
		now = time.Now
	}
	return &JWKSCache{
		client:     client,
		ttl:        ttl,
		minRefresh: minRefresh,
		now:        now,
		keys:       make(map[string]JWK),
	}
}

// Key resolves the signing key for kid from jwksURI, refreshing the cache when
// expired or when an unknown kid is seen outside the rate-limit window.
func (c *JWKSCache) Key(ctx context.Context, jwksURI, kid string) (JWK, error) {
	if jwksURI == "" {
		return JWK{}, errors.New("oidc: empty jwks_uri")
	}

	c.mu.Lock()
	if k, ok := c.lookupLocked(jwksURI, kid); ok {
		c.mu.Unlock()
		return k, nil
	}
	fresh := c.isFreshLocked(jwksURI)
	rateLimited := fresh && !c.lastRefresh.IsZero() && c.now().Sub(c.lastRefresh) < c.minRefresh
	c.mu.Unlock()

	if rateLimited {
		return JWK{}, fmt.Errorf("%w: refresh rate limited", ErrUnknownKeyID)
	}

	c.fetchMu.Lock()
	defer c.fetchMu.Unlock()

	c.mu.Lock()
	if k, ok := c.lookupLocked(jwksURI, kid); ok {
		c.mu.Unlock()
		return k, nil
	}
	fresh = c.isFreshLocked(jwksURI)
	if fresh && !c.lastRefresh.IsZero() && c.now().Sub(c.lastRefresh) < c.minRefresh {
		c.mu.Unlock()
		return JWK{}, fmt.Errorf("%w: refresh rate limited", ErrUnknownKeyID)
	}
	hadCache := !c.fetchedAt.IsZero() && c.uri == jwksURI
	c.mu.Unlock()

	keys, keyless, err := c.fetch(ctx, jwksURI)
	if err != nil {
		if hadCache {
			c.mu.Lock()
			c.lastRefresh = c.now()
			c.mu.Unlock()
		}
		return JWK{}, err
	}

	now := c.now()
	c.mu.Lock()
	c.uri = jwksURI
	c.keys = keys
	c.keyless = keyless
	c.fetchedAt = now
	c.lastRefresh = now
	k, ok := c.lookupLocked(jwksURI, kid)
	c.mu.Unlock()
	if !ok {
		return JWK{}, ErrUnknownKeyID
	}
	return k, nil
}

func (c *JWKSCache) isFreshLocked(jwksURI string) bool {
	return c.uri == jwksURI && !c.fetchedAt.IsZero() && c.now().Sub(c.fetchedAt) < c.ttl
}

func (c *JWKSCache) lookupLocked(jwksURI, kid string) (JWK, bool) {
	if !c.isFreshLocked(jwksURI) {
		return JWK{}, false
	}
	if kid == "" {
		// Only allow a keyless JWT when the JWKS contains exactly one signing
		// key and that key also omits kid.
		if len(c.keys) == 0 && c.keyless != nil {
			return *c.keyless, true
		}
		return JWK{}, false
	}
	k, ok := c.keys[kid]
	return k, ok
}

type jwksDocument struct {
	Keys []rawJWK `json:"keys"`
}

type rawJWK struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	// RSA parameters
	N string `json:"n"`
	E string `json:"e"`
	// EC parameters
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (c *JWKSCache) fetch(ctx context.Context, jwksURI string) (map[string]JWK, *JWK, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("oidc: build jwks request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("oidc: fetch jwks: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("oidc: jwks endpoint returned HTTP %d", resp.StatusCode)
	}
	body, err := readBoundedBody(resp.Body, maxJWKSBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("oidc: read jwks: %w", err)
	}

	var doc jwksDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, nil, fmt.Errorf("oidc: decode jwks: %w", err)
	}

	keys := make(map[string]JWK)
	var keyless []JWK
	for _, entry := range doc.Keys {
		if entry.Use != "" && entry.Use != "sig" {
			continue
		}
		parsed, ok, err := parseRawJWK(entry)
		if err != nil || !ok {
			// Skip weak/malformed or unsupported entries so valid keys in a
			// mixed or rotating JWKS remain usable; lookups for skipped kids
			// fail closed with ErrUnknownKeyID.
			continue
		}
		if parsed.Kid == "" {
			keyless = append(keyless, parsed)
			continue
		}
		if _, dup := keys[parsed.Kid]; !dup {
			keys[parsed.Kid] = parsed
		}
	}

	var singleKeyless *JWK
	if len(keys) == 0 && len(keyless) == 1 {
		singleKeyless = &keyless[0]
	}
	return keys, singleKeyless, nil
}

func parseRawJWK(entry rawJWK) (JWK, bool, error) {
	switch entry.Kty {
	case "RSA":
		pub, err := parseRSAPublicKey(entry.N, entry.E)
		if err != nil {
			return JWK{}, false, fmt.Errorf("oidc: invalid RSA JWK %q: %w", entry.Kid, err)
		}
		return JWK{Kid: entry.Kid, Alg: entry.Alg, Key: pub}, true, nil
	case "EC":
		if entry.Crv != "P-256" {
			return JWK{}, false, nil
		}
		pub, err := parseP256PublicKey(entry.X, entry.Y)
		if err != nil {
			return JWK{}, false, fmt.Errorf("oidc: invalid EC JWK %q: %w", entry.Kid, err)
		}
		return JWK{Kid: entry.Kid, Alg: entry.Alg, Key: pub}, true, nil
	default:
		return JWK{}, false, nil
	}
}

func parseRSAPublicKey(nB64, eB64 string) (*rsa.PublicKey, error) {
	if nB64 == "" || eB64 == "" {
		return nil, errors.New("missing modulus or exponent")
	}
	nBytes, err := base64.RawURLEncoding.DecodeString(nB64)
	if err != nil {
		return nil, fmt.Errorf("decode n: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eB64)
	if err != nil {
		return nil, fmt.Errorf("decode e: %w", err)
	}
	n := new(big.Int).SetBytes(nBytes)
	if n.BitLen() < minRSAKeyBits {
		return nil, fmt.Errorf("RSA key size %d bits below minimum %d", n.BitLen(), minRSAKeyBits)
	}
	eBig := new(big.Int).SetBytes(eBytes)
	if !eBig.IsInt64() {
		return nil, errors.New("exponent out of range")
	}
	e := int(eBig.Int64())
	if e < 3 || e%2 == 0 {
		return nil, errors.New("invalid RSA exponent")
	}
	return &rsa.PublicKey{N: n, E: e}, nil
}

func parseP256PublicKey(xB64, yB64 string) (*ecdsa.PublicKey, error) {
	if xB64 == "" || yB64 == "" {
		return nil, errors.New("missing EC coordinates")
	}
	xBytes, err := base64.RawURLEncoding.DecodeString(xB64)
	if err != nil {
		return nil, fmt.Errorf("decode x: %w", err)
	}
	yBytes, err := base64.RawURLEncoding.DecodeString(yB64)
	if err != nil {
		return nil, fmt.Errorf("decode y: %w", err)
	}
	if len(xBytes) > 32 || len(yBytes) > 32 {
		return nil, errors.New("P-256 coordinate exceeds 32 bytes")
	}
	var uncompressed [65]byte
	uncompressed[0] = 0x04
	copy(uncompressed[1+32-len(xBytes):33], xBytes)
	copy(uncompressed[33+32-len(yBytes):65], yBytes)
	// ecdh.P256().NewPublicKey validates that the point is on the curve and
	// not the point at infinity.
	if _, err := ecdh.P256().NewPublicKey(uncompressed[:]); err != nil {
		return nil, fmt.Errorf("point not on P-256 curve: %w", err)
	}
	return &ecdsa.PublicKey{
		Curve: elliptic.P256(),
		X:     new(big.Int).SetBytes(xBytes),
		Y:     new(big.Int).SetBytes(yBytes),
	}, nil
}

func readBoundedBody(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return b, nil
}
