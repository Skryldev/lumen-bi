package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"time"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/sharing"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// ShareService implements the public share-link boundary (spec §5.6):
// 256-bit random tokens stored hashed, optional expiry, revocable, and a
// read-only view that ONLY exposes the linked dashboard's own queries.
type ShareService struct {
	repo          ports.ShareLinkRepo
	dashRepo      ports.DashboardRepo
	generator     ports.TokenGenerator
	logger        *slog.Logger
	audit         *AuditService
	clock         ports.Clock
	publicLimiter ports.RateLimiter
}

// NewShareService wires the service.
func NewShareService(repo ports.ShareLinkRepo, dashRepo ports.DashboardRepo, generator ports.TokenGenerator, logger *slog.Logger, auditSvc *AuditService, clock ports.Clock, publicLimiter ports.RateLimiter) *ShareService {
	return &ShareService{repo: repo, dashRepo: dashRepo, generator: generator, logger: logger, audit: auditSvc, clock: clock, publicLimiter: publicLimiter}
}

// CreateInput is the create-share-link request.
type CreateInput struct {
	DashboardID string
	ExpiresIn   time.Duration // 0 = no expiry
}

// dashboardOwnership derives the ownership relation for a dashboard's share
// links. Visibility is irrelevant here: sharing is an owner (or admin) act.
func (s *ShareService) dashboardOwnership(ctx context.Context, actor user.SafeUser, dashboardID string) (authz.Ownership, error) {
	dash, _, _, _, err := s.dashRepo.GetByID(ctx, dashboardID)
	if err != nil {
		return authz.OtherPrivate, err
	}
	return authz.OwnershipOf(authz.ContentEntity{OwnerID: dash.OwnerID, Visibility: authz.VisibilityPrivate}, authActor(actor)), nil
}

// Create mints a share link and returns the RAW token (shown once).
func (s *ShareService) Create(ctx context.Context, actor user.SafeUser, in CreateInput, meta RequestMeta) (string, sharing.ShareLink, error) {
	// Only the dashboard owner (or an admin) may share it.
	ownership, err := s.dashboardOwnership(ctx, actor, in.DashboardID)
	if err != nil {
		return "", sharing.ShareLink{}, err
	}
	if err := requireDecide(authz.ResourceShareLink, authz.ActionCreate, actor, ownership, "only the dashboard owner can share it"); err != nil {
		return "", sharing.ShareLink{}, err
	}
	raw, rerr := s.generateToken()
	if rerr != nil {
		return "", sharing.ShareLink{}, rerr
	}
	sum := sha256.Sum256([]byte(raw))
	var expiresAt *time.Time
	if in.ExpiresIn > 0 {
		t := s.clock.Now().Add(in.ExpiresIn)
		expiresAt = &t
	}
	link, err := s.repo.Create(ctx, sharing.ShareLink{
		DashboardID: in.DashboardID, CreatedBy: actor.ID, ExpiresAt: expiresAt,
	}, hex.EncodeToString(sum[:]))
	if err != nil {
		return "", sharing.ShareLink{}, err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "share.create", Entity: "share_link", EntityID: link.ID,
		Metadata: map[string]any{"dashboard_id": in.DashboardID, "expires": expiresAt != nil, "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return raw, link, nil
}

// List returns the active links of a dashboard (owner or admin).
func (s *ShareService) List(ctx context.Context, actor user.SafeUser, dashboardID string) ([]sharing.ShareLink, error) {
	ownership, err := s.dashboardOwnership(ctx, actor, dashboardID)
	if err != nil {
		return nil, err
	}
	if err := requireDecide(authz.ResourceShareLink, authz.ActionView, actor, ownership, "only the dashboard owner can list its share links"); err != nil {
		return nil, err
	}
	return s.repo.ListByDashboard(ctx, dashboardID)
}

// Revoke revokes a link. The owner of the linked dashboard and admins may
// revoke; any other actor is refused, and a link that cannot be resolved is
// reported as not found before any policy is applied.
func (s *ShareService) Revoke(ctx context.Context, actor user.SafeUser, linkID string, meta RequestMeta) error {
	link, err := s.repo.GetByID(ctx, linkID)
	if err != nil {
		return err
	}
	ownership, err := s.dashboardOwnership(ctx, actor, link.DashboardID)
	if err != nil {
		return err
	}
	if err := requireDecide(authz.ResourceShareLink, authz.ActionDelete, actor, ownership, "only the dashboard owner or an admin can revoke its share links"); err != nil {
		return err
	}
	if err := s.repo.Revoke(ctx, linkID); err != nil {
		return err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "share.revoke", Entity: "share_link", EntityID: linkID,
		Metadata: map[string]any{"request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return nil
}

// Resolve validates a raw token and returns the IDs of the dashboard it
// exposes and of the link itself. Rate limited per token. Audit: share.access.
func (s *ShareService) Resolve(ctx context.Context, rawToken string, meta RequestMeta) (string, string, error) {
	if rawToken == "" {
		return "", "", fmt.Errorf("%w: share token required", ErrUnauthorized)
	}
	if s.publicLimiter != nil {
		if allowed, _, lerr := s.publicLimiter.Allow(ctx, "share:"+rawToken[:8], 120, time.Minute); lerr == nil && !allowed {
			return "", "", fmt.Errorf("%w: too many requests", ErrRateLimited)
		}
	}
	sum := sha256.Sum256([]byte(rawToken))
	link, err := s.repo.DashboardForToken(ctx, hex.EncodeToString(sum[:]))
	if err != nil {
		return "", "", ports.ErrNotFound
	}
	if !link.Valid(s.clock.Now()) {
		return "", "", ports.ErrNotFound
	}
	s.audit.Write(ctx, audit.Event{
		Action: "share.access",
		Entity: "share_link", EntityID: link.ID,
		Metadata: map[string]any{"dashboard_id": link.DashboardID, "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return link.DashboardID, link.ID, nil
}

// DashboardForToken returns the readable dashboard payload for a token.
func (s *ShareService) DashboardForToken(ctx context.Context, rawToken string, meta RequestMeta) (*DashboardWithCards, error) {
	dashID, linkID, err := s.Resolve(ctx, rawToken, meta)
	if err != nil {
		return nil, err
	}
	d, layout, filters, settings, err := s.dashRepo.GetByID(ctx, dashID)
	if err != nil {
		return nil, err
	}
	cards, err := s.dashRepo.ListCards(ctx, dashID)
	if err != nil {
		return nil, err
	}
	return &DashboardWithCards{
		Dashboard: d, ShareLinkID: linkID, Layout: layout, Filters: filters, Settings: settings, Cards: cards,
	}, nil
}

// generateToken produces a 256-bit random token.
func (s *ShareService) generateToken() (string, error) {
	return s.generator.NewOpaqueToken()
}
