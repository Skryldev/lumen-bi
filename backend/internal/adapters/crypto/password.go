package crypto

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"

	argon2id "github.com/alexedwards/argon2id"
)

// PasswordHasher implements ports.PasswordHasher with argon2id (PHC strings).
// Parameters follow OWASP's guidance for interactive logins (19 MiB memory).
type PasswordHasher struct{}

const (
	argonTime    = 2
	argonMemory  = 19456 // KiB
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16
)

// NewPasswordHasher returns the argon2id-backed hasher.
func NewPasswordHasher() *PasswordHasher { return &PasswordHasher{} }

// Hash derives an argon2id PHC string for the password.
func (p *PasswordHasher) Hash(password string) (string, error) {
	hash, err := argon2id.CreateHash(password, &argon2id.Params{
		Memory:      argonMemory,
		Iterations:  argonTime,
		Parallelism: argonThreads,
		KeyLength:   argonKeyLen,
		SaltLength:  argonSaltLen,
	})
	if err != nil {
		return "", fmt.Errorf("argon2id hash: %w", err)
	}
	return hash, nil
}

// Policy validates password strength rules.
// Policy validates password strength rules.
func (p *PasswordHasher) Policy(password string) error {
	return PasswordPolicy(password)
}

// NewOpaqueToken produces a random 256-bit base64url token (refresh tokens,
// share links).
// NewOpaqueToken produces a random 256-bit base64url token.
func (p *PasswordHasher) NewOpaqueToken() (string, error) {
	return NewOpaqueToken()
}

// Verify treats malformed encodings as a plain failed login (match=false,
// err=nil) so error paths cannot be used to distinguish corrupt records.
// Verify checks a password against an argon2id PHC string.
func (p *PasswordHasher) Verify(password, encodedHash string) (bool, error) {
	match, err := argon2id.ComparePasswordAndHash(password, encodedHash)
	if err != nil {
		if errors.Is(err, argon2id.ErrInvalidHash) {
			return false, nil
		}
		return false, fmt.Errorf("argon2id verify: %w", err)
	}
	return match, nil
}

// PasswordPolicy validates passwords at registration/change time. Rules:
// at least 10 chars, and 3 of 4 classes (lower, upper, digit, other).
func PasswordPolicy(password string) error {
	if len(password) < 10 {
		return errPassword("password: minimum 10 characters")
	}
	var classes int
	lower, upper, digit, other := false, false, false, false
	for _, r := range password {
		switch {
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= '0' && r <= '9':
			digit = true
		default:
			other = true
		}
	}
	for _, ok := range []bool{lower, upper, digit, other} {
		if ok {
			classes++
		}
	}
	if classes < 3 {
		return errPassword("password: must mix at least 3 of lower/upper/digit/other")
	}
	return nil
}

type policyError string

func (e policyError) Error() string { return string(e) }

func errPassword(msg string) error { return policyError(msg) }

// NewOpaqueToken returns a random 256-bit token, base64url-encoded.
func NewOpaqueToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("token entropy: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// ConstantTimeEquals compares derived values without leaking via timing.
func ConstantTimeEquals(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
