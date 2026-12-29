// Package password hashes the admin password and checks it against its hash.
package password

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	scheme    = "pbkdf2-sha256"
	newRounds = 600_000
	saltLen   = 16
	keyLen    = 32
)

// Hash is a parsed pbkdf2-sha256:<rounds>:<salt>:<key>.
type Hash struct {
	rounds    int
	salt, key []byte
}

func New(password string) (string, error) {
	salt := make([]byte, saltLen)
	rand.Read(salt) // never fails
	key, err := pbkdf2.Key(sha256.New, password, salt, newRounds, keyLen)
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding
	return fmt.Sprintf("%s:%d:%s:%s", scheme, newRounds, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// Parse keeps the hash out of its errors: they end up in the log.
func Parse(s string) (Hash, error) {
	parts := strings.Split(s, ":")
	if len(parts) != 4 || parts[0] != scheme {
		return Hash{}, errors.New("not in the form " + scheme + ":<rounds>:<salt>:<key>")
	}
	rounds, err := strconv.Atoi(parts[1])
	if err != nil || rounds < 1 {
		return Hash{}, errors.New("rounds is not a whole number, 1 or more")
	}
	salt, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(salt) != saltLen {
		return Hash{}, fmt.Errorf("salt is not %d bytes in base64url", saltLen)
	}
	key, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil || len(key) != keyLen {
		return Hash{}, fmt.Errorf("key is not %d bytes in base64url", keyLen)
	}
	return Hash{rounds, salt, key}, nil
}

func (h Hash) Verify(password string) (bool, error) {
	key, err := pbkdf2.Key(sha256.New, password, h.salt, h.rounds, keyLen)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(key, h.key) == 1, nil
}
