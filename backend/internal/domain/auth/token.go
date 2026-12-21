// Package auth holds authentication-adjacent value objects that are not
// policy (policy lives in authz): refresh-token records.
package auth

import "time"

// RefreshToken is the persisted, hashed token record. The raw token exists
// only at issuance time and in the browser cookie — never in storage.
type RefreshToken struct {
	ID        string
	UserID    string
	TokenHash string
	FamilyID  string
	ExpiresAt time.Time
	RevokedAt *time.Time
	UserAgent string
	IP        string
}

// Valid reports whether the token can still be exchanged.
func (t RefreshToken) Valid(now time.Time) bool {
	return t.RevokedAt == nil && now.Before(t.ExpiresAt)
}
