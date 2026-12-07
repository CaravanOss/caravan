// Package store keeps the configuration edited from the web interface.
//
// The configuration is a JSON file in the data directory. Secrets (tokens,
// passwords, SSH keys, webhook URLs) are encrypted with AES-256-GCM. The key
// comes from CARAVAN_SECRET_KEY, or is generated once and kept next to the
// configuration with owner-only permissions.
package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/CaravanOss/caravan/internal/config"
)

const (
	configFile = "config.json"
	keyFile    = "secret.key"
	tokenFile  = "api-token.sha256"
	encPrefix  = "enc:v1:"
)

// Store reads and writes the configuration document.
type Store struct {
	dir  string
	aead cipher.AEAD

	mu  sync.Mutex
	doc config.Document
}

// Open loads the store in dir, creating it on first use. secretKey, when set,
// is used instead of the generated key file.
func Open(dir, secretKey string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating data directory: %w", err)
	}
	key, err := loadKey(dir, secretKey)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	s := &Store{dir: dir, aead: aead}
	raw, err := os.ReadFile(filepath.Join(dir, configFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.doc = config.Document{}
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(raw, &s.doc); err != nil {
			return nil, fmt.Errorf("reading %s: %w", configFile, err)
		}
		for _, p := range s.doc.Secrets() {
			if *p, err = s.decrypt(*p); err != nil {
				return nil, fmt.Errorf("%s: %w (was CARAVAN_SECRET_KEY changed?)", configFile, err)
			}
		}
	}
	return s, nil
}

// Dir returns the data directory.
func (s *Store) Dir() string { return s.dir }

// Exists reports whether a configuration was ever saved.
func (s *Store) Exists() bool {
	_, err := os.Stat(filepath.Join(s.dir, configFile))
	return err == nil
}

// Document returns a copy of the current document, secrets included.
func (s *Store) Document() config.Document {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clone(s.doc)
}

// Update changes the document. fn receives a copy; check validates the
// result (and may reject it) before it is written. Nothing is saved when fn
// or check fails.
func (s *Store) Update(fn func(doc *config.Document) error, check func(doc *config.Document) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := clone(s.doc)
	if err := fn(&doc); err != nil {
		return err
	}
	if err := check(&doc); err != nil {
		return err
	}
	if err := s.write(doc); err != nil {
		return err
	}
	s.doc = doc
	return nil
}

func (s *Store) write(doc config.Document) error {
	enc := clone(doc)
	for _, p := range enc.Secrets() {
		v, err := s.encrypt(*p)
		if err != nil {
			return err
		}
		*p = v
	}
	raw, err := json.MarshalIndent(enc, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(s.dir, configFile), raw)
}

func (s *Store) encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := s.aead.Seal(nonce, nonce, []byte(plain), nil)
	return encPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (s *Store) decrypt(v string) (string, error) {
	if !strings.HasPrefix(v, encPrefix) {
		return v, nil // Written by hand: kept as is.
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(v, encPrefix))
	if err != nil || len(raw) < s.aead.NonceSize() {
		return "", errors.New("a secret is corrupted")
	}
	plain, err := s.aead.Open(nil, raw[:s.aead.NonceSize()], raw[s.aead.NonceSize():], nil)
	if err != nil {
		return "", errors.New("a secret cannot be decrypted with the current key")
	}
	return string(plain), nil
}

func loadKey(dir, secretKey string) ([]byte, error) {
	if secretKey != "" {
		sum := sha256.Sum256([]byte(secretKey))
		return sum[:], nil
	}
	path := filepath.Join(dir, keyFile)
	raw, err := os.ReadFile(path)
	if err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("%s is invalid", path)
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	if err := writeFile(path, []byte(hex.EncodeToString(key)+"\n")); err != nil {
		return nil, err
	}
	return key, nil
}

// Tokens manages the API token of an agent configured from the web
// interface. Only a hash of the token is stored.
type Tokens struct {
	dir string

	mu   sync.RWMutex
	hash []byte
	// fixed is set when the token comes from CARAVAN_API_TOKEN: it cannot be
	// changed from the interface.
	fixed bool
}

// OpenTokens loads the token hash from dir. When fixed is set, it is the only
// accepted token.
func OpenTokens(dir, fixed string) (*Tokens, error) {
	t := &Tokens{dir: dir}
	if fixed != "" {
		sum := sha256.Sum256([]byte(fixed))
		t.hash, t.fixed = sum[:], true
		return t, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, tokenFile))
	if errors.Is(err, os.ErrNotExist) {
		return t, nil
	}
	if err != nil {
		return nil, err
	}
	if t.hash, err = hex.DecodeString(strings.TrimSpace(string(raw))); err != nil || len(t.hash) != sha256.Size {
		return nil, fmt.Errorf("%s is invalid", filepath.Join(dir, tokenFile))
	}
	return t, nil
}

// Empty reports whether no token was created yet.
func (t *Tokens) Empty() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.hash == nil
}

// Fixed reports whether the token is set by the environment.
func (t *Tokens) Fixed() bool { return t.fixed }

// Check reports whether token is the API token.
func (t *Tokens) Check(token string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.hash == nil || token == "" {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(sum[:], t.hash) == 1
}

// Rotate creates a new token, replacing the previous one, and returns it.
// It is the only time the token is visible.
func (t *Tokens) Rotate() (string, error) {
	if t.fixed {
		return "", errors.New("the API token is set by CARAVAN_API_TOKEN and cannot be changed here")
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := "caravan_" + base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(token))
	if err := writeFile(filepath.Join(t.dir, tokenFile), []byte(hex.EncodeToString(sum[:])+"\n")); err != nil {
		return "", err
	}
	t.mu.Lock()
	t.hash = sum[:]
	t.mu.Unlock()
	return token, nil
}

func clone(d config.Document) config.Document {
	raw, _ := json.Marshal(d)
	var out config.Document
	_ = json.Unmarshal(raw, &out)
	return out
}

func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
