// Package sharing models public share links: random 256-bit tokens, stored
// hashed, optional expiry, revocable, read-only boundary to one dashboard.
package sharing

import "time"

// ShareLink is the stored record (token never stored raw).
type ShareLink struct {
	ID          string
	DashboardID string
	CreatedBy   string
	ExpiresAt   *time.Time
	RevokedAt   *time.Time
	CreatedAt   time.Time
}

// Valid reports whether the link may currently resolve a dashboard.
func (l ShareLink) Valid(now time.Time) bool {
	if l.RevokedAt != nil {
		return false
	}
	if l.ExpiresAt != nil && now.After(*l.ExpiresAt) {
		return false
	}
	return true
}
