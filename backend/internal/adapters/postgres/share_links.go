package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lumenbi/backend/internal/domain/sharing"
	"github.com/lumenbi/backend/internal/ports"
)

// ShareLinkRepo implements ports.ShareLinkRepo.
type ShareLinkRepo struct {
	q *Queries
}

var _ ports.ShareLinkRepo = (*ShareLinkRepo)(nil)

// NewShareLinkRepo exposes the share-link repository.
func NewShareLinkRepo(db DBTX) *ShareLinkRepo {
	return &ShareLinkRepo{q: New(db)}
}

func linkToDomain(r ShareLink) sharing.ShareLink {
	out := sharing.ShareLink{
		ID:          r.ID.String(),
		DashboardID: r.DashboardID.String(),
		CreatedBy:   r.CreatedBy.String(),
		CreatedAt:   r.CreatedAt,
	}
	if r.ExpiresAt.Valid {
		t := r.ExpiresAt.Time
		out.ExpiresAt = &t
	}
	if r.RevokedAt.Valid {
		t := r.RevokedAt.Time
		out.RevokedAt = &t
	}
	return out
}

func shareUUID(id string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.UUID{}, ports.ErrNotFound
	}
	return parsed, nil
}

// Create stores a share link.
func (r *ShareLinkRepo) Create(ctx context.Context, link sharing.ShareLink, tokenHash string) (sharing.ShareLink, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return sharing.ShareLink{}, err
	}
	dashID, err := shareUUID(link.DashboardID)
	if err != nil {
		return sharing.ShareLink{}, err
	}
	createdBy, err := shareUUID(link.CreatedBy)
	if err != nil {
		return sharing.ShareLink{}, err
	}
	var expiresAt pgtype.Timestamptz
	if link.ExpiresAt != nil {
		expiresAt = pgtype.Timestamptz{Time: *link.ExpiresAt, Valid: true}
	}
	row, err := r.q.CreateShareLink(ctx, CreateShareLinkParams{
		ID: id, DashboardID: dashID, CreatedBy: createdBy,
		TokenHash: tokenHash, ExpiresAt: expiresAt,
	})
	if err != nil {
		return sharing.ShareLink{}, err
	}
	return linkToDomain(row), nil
}

// GetByHash resolves a token hash.
func (r *ShareLinkRepo) GetByHash(ctx context.Context, tokenHash string) (sharing.ShareLink, error) {
	row, err := r.q.GetShareLinkByHash(ctx, tokenHash)
	if err != nil {
		return sharing.ShareLink{}, mapNotFound(err)
	}
	return linkToDomain(row), nil
}

// GetByID resolves a link by id (used to authorize revocation).
func (r *ShareLinkRepo) GetByID(ctx context.Context, id string) (sharing.ShareLink, error) {
	parsed, err := shareUUID(id)
	if err != nil {
		return sharing.ShareLink{}, ports.ErrNotFound
	}
	row, err := r.q.GetShareLinkByID(ctx, parsed)
	if err != nil {
		return sharing.ShareLink{}, mapNotFound(err)
	}
	return linkToDomain(row), nil
}

// DashboardForToken resolves a token to its link.
func (r *ShareLinkRepo) DashboardForToken(ctx context.Context, tokenHash string) (sharing.ShareLink, error) {
	return r.GetByHash(ctx, tokenHash)
}

// ListByDashboard returns links for the management UI.
func (r *ShareLinkRepo) ListByDashboard(ctx context.Context, dashboardID string) ([]sharing.ShareLink, error) {
	parsed, err := shareUUID(dashboardID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	rows, err := r.q.ListShareLinksByDashboard(ctx, parsed)
	if err != nil {
		return nil, err
	}
	out := make([]sharing.ShareLink, 0, len(rows))
	for _, row := range rows {
		out = append(out, linkToDomain(row))
	}
	return out, nil
}

// Revoke marks a link revoked (idempotent).
func (r *ShareLinkRepo) Revoke(ctx context.Context, id string) error {
	parsed, err := shareUUID(id)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.RevokeShareLink(ctx, parsed)
}
