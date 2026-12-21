// Package auth holds the password hashing used by hosted accounts.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2id parameters: 19 MiB memory, two passes, one lane, 16-byte salt,
// 32-byte key (OWASP baseline).
const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	saltLen      = 16
	keyLen       = 32
)

// Bounds accepted when parsing a stored hash, so a corrupt row cannot ask for
// gigabytes of memory or hours of CPU.
const (
	maxMemory  = 1 << 20 // KiB (1 GiB)
	maxTime    = 10
	maxThreads = 16
)

// ErrInvalidHash is returned when an encoded hash is malformed.
var ErrInvalidHash = errors.New("invalid password hash")

type parsedHash struct {
	memory  uint32
	time    uint32
	threads uint8
	salt    []byte
	key     []byte
}

// Hash returns an encoded argon2id hash in PHC string format:
// $argon2id$v=19$m=...,t=...,p=...$salt$key
func Hash(password string) (string, error) {
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, keyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify reports, in constant time, whether password matches the encoded hash.
func Verify(encoded, password string) bool {
	p, err := parseHash(encoded)
	if err != nil {
		return false
	}
	key := argon2.IDKey([]byte(password), p.salt, p.time, p.memory, p.threads, uint32(len(p.key)))
	return subtle.ConstantTimeCompare(key, p.key) == 1
}

func parseHash(encoded string) (parsedHash, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return parsedHash{}, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return parsedHash{}, ErrInvalidHash
	}
	var memory, t uint32
	var threads uint8
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return parsedHash{}, ErrInvalidHash
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return parsedHash{}, ErrInvalidHash
		}
		switch k {
		case "m":
			if n == 0 || n > maxMemory {
				return parsedHash{}, ErrInvalidHash
			}
			memory = uint32(n)
		case "t":
			if n == 0 || n > maxTime {
				return parsedHash{}, ErrInvalidHash
			}
			t = uint32(n)
		case "p":
			if n == 0 || n > maxThreads {
				return parsedHash{}, ErrInvalidHash
			}
			threads = uint8(n)
		default:
			return parsedHash{}, ErrInvalidHash
		}
	}
	if memory == 0 || t == 0 || threads == 0 {
		return parsedHash{}, ErrInvalidHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) < 8 {
		return parsedHash{}, ErrInvalidHash
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return parsedHash{}, ErrInvalidHash
	}
	return parsedHash{memory: memory, time: t, threads: threads, salt: salt, key: key}, nil
}
