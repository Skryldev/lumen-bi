// Package user holds the user entity and role vocabulary. Roles mirror the
// authz policy; parsing lives there to keep policy in one place.
package user

import (
	"time"

	"github.com/lumenbi/backend/internal/domain/authz"
)

// User is the metadata-DB user record. PasswordHash is handled exclusively
// by the auth service and never leaves the app layer.
type User struct {
	ID           string
	Email        string
	Name         string
	PasswordHash string
	Role         authz.Role
	IsActive     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// SafeUser is the API-facing projection: no password material.
type SafeUser struct {
	ID        string     `json:"id"`
	Email     string     `json:"email"`
	Name      string     `json:"name"`
	Role      authz.Role `json:"role"`
	IsActive  bool       `json:"is_active"`
	CreatedAt time.Time  `json:"created_at"`
}

// Safe strips credential material for transport.
func (u User) Safe() SafeUser {
	return SafeUser{
		ID:        u.ID,
		Email:     u.Email,
		Name:      u.Name,
		Role:      u.Role,
		IsActive:  u.IsActive,
		CreatedAt: u.CreatedAt,
	}
}
