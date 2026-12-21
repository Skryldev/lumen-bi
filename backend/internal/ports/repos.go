package ports

import (
	"context"
	"errors"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/auth"
	"github.com/lumenbi/backend/internal/domain/user"
)

// ErrNotFound is returned by repositories when the row does not exist.
var ErrNotFound = errors.New("not found")

// ErrConflict is returned on optimistic-locking mismatches (stale ETag) and
// other conflicting states.
var ErrConflict = errors.New("conflict")

// UserRepo persists user accounts in the metadata DB.
type UserRepo interface {
	CountAll(ctx context.Context) (int64, error)
	GetByEmail(ctx context.Context, email string) (user.User, error)
	GetByID(ctx context.Context, id string) (user.User, error)
	Create(ctx context.Context, u user.User) (user.User, error)
	List(ctx context.Context, q string, limit, offset int) ([]user.User, error)
	CountFiltered(ctx context.Context, q string) (int64, error)
	UpdateName(ctx context.Context, id, name string) (user.User, error)
	UpdateRole(ctx context.Context, id string, role string) (user.User, error)
	UpdateActive(ctx context.Context, id string, active bool) (user.User, error)
	UpdatePassword(ctx context.Context, id, passwordHash string) (user.User, error)
	CountActiveAdmins(ctx context.Context) (int64, error)
}

// TokenRepo persists hashed refresh tokens.
type TokenRepo interface {
	Create(ctx context.Context, t auth.RefreshToken) error
	GetByHash(ctx context.Context, tokenHash string) (auth.RefreshToken, error)
	Revoke(ctx context.Context, id string) error
	RevokeFamily(ctx context.Context, familyID string) error
	RevokeAllForUser(ctx context.Context, userID string) error
	DeleteExpired(ctx context.Context) error
}

// AuditRepo appends and queries audit events. Create must never fail silently
// in practice; writers log failures but do not block user operations.
type AuditRepo interface {
	Create(ctx context.Context, e audit.Event) error
	List(ctx context.Context, f audit.Filter, limit, offset int) ([]audit.Event, error)
	Count(ctx context.Context, f audit.Filter) (int64, error)
	ListExport(ctx context.Context, f audit.Filter, limit int) ([]audit.Event, error)
}
