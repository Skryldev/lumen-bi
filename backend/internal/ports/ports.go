// Package ports declares the interfaces the app layer depends on. Adapters
// implement them; the dependency direction is adapters → ports → app/domain.
package ports

import (
	"context"
	"time"
)

// Clock makes time injectable for tests and deterministic cache keys.
type Clock interface {
	Now() time.Time
}

// Secrets encrypts/decrypts small byte payloads (data-source credentials)
// with AES-256-GCM under the application master key. Implementations must be
// safe for concurrent use.
type Secrets interface {
	Seal(ctx context.Context, plaintext []byte, aad string) ([]byte, error)
	Open(ctx context.Context, ciphertext []byte, aad string) ([]byte, error)
}

// PasswordHasher implements the password KDF (argon2id) and constant-time
// verification. Hash includes random salt and parameters. Policy enforces the
// password strength rules at registration/change time.
type PasswordHasher interface {
	Hash(password string) (string, error)
	Verify(password, encodedHash string) (match bool, err error)
	Policy(password string) error
}

// TokenGenerator produces cryptographically random opaque tokens (refresh
// tokens, share links).
type TokenGenerator interface {
	NewOpaqueToken() (string, error)
}

// TokenIssuer mints and verifies short-lived JWT access tokens.
type TokenIssuer interface {
	Issue(userID string, role string, ttl time.Duration) (token string, expiresAt time.Time, err error)
	Verify(token string) (userID string, role string, err error)
}

// RateLimiter is a fixed-window or token-bucket limiter backed by shared
// state (Redis) so horizontally scaled API replicas enforce one budget.
type RateLimiter interface {
	// Allow reports whether one hit is permitted for the key and, if not,
	// after how long a retry may succeed.
	Allow(ctx context.Context, key string, limit int, window time.Duration) (allowed bool, retryAfter time.Duration, err error)
}
