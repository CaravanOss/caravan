// Package controlplane is "caravan server": it keeps the configuration of
// Caravan in PostgreSQL and talks to the agents of every Nomad cluster.
package controlplane

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// EnrollmentToken is what "caravan agent join --token" receives: everything
// an agent needs for its first, trusted, connection to the agent gateway.
type EnrollmentToken struct {
	// Gateway is the agent gateway's URL.
	Gateway string `json:"g"`
	// CA is the SHA-256 fingerprint of Caravan's certificate authority. The
	// agent checks it before sending anything, so a token cannot be stolen
	// by a server impersonating the gateway.
	CA string `json:"c"`
	// Secret is the single-use secret. The server keeps only its hash.
	Secret string `json:"s"`
}

const tokenPrefix = "cvnj_"

// Encode returns the token as one opaque string.
func (t EnrollmentToken) Encode() string {
	raw, _ := json.Marshal(t)
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
}

// ParseEnrollmentToken reads a token made by Encode.
func ParseEnrollmentToken(s string) (EnrollmentToken, error) {
	var t EnrollmentToken
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(strings.TrimSpace(s), tokenPrefix))
	if err != nil || !strings.HasPrefix(strings.TrimSpace(s), tokenPrefix) || json.Unmarshal(raw, &t) != nil ||
		t.Gateway == "" || t.CA == "" || t.Secret == "" {
		return t, errors.New("this is not an enrollment token: create one with \"caravan cluster token <cluster>\"")
	}
	return t, nil
}

// newSecret returns a random 256-bit secret, base64url-encoded.
func newSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// hashSecret hashes a high-entropy secret for storage. A plain SHA-256 is
// enough for 256 random bits: there is nothing to brute-force.
func hashSecret(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

// newUUID returns a random (version 4) UUID.
func newUUID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
