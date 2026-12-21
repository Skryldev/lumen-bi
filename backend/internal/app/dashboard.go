package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/dashboard"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// DashboardService implements dashboard access rules through the resource
// policy (authz.Decide): create needs the editor role; read = owner or
// workspace-shared; write/delete = owner or admin. Layout updates use ETag
// optimistic locking.
type DashboardService struct {
	repo   ports.DashboardRepo
	logger *slog.Logger
	audit  *AuditService
	clock  ports.Clock
	// lineage is called after a layout save or delete; nil = not wired.
	lineage func(ctx context.Context, d dashboard.Dashboard, cards []dashboard.Card)
	remove  func(ctx context.Context, id string)
}

// WithLineageSync installs the hooks that maintain the dashboard's graph.
func (s *DashboardService) WithLineageSync(sync func(ctx context.Context, d dashboard.Dashboard, cards []dashboard.Card), remove func(ctx context.Context, id string)) {
	s.lineage, s.remove = sync, remove
}

// NewDashboardService wires the service.
func NewDashboardService(repo ports.DashboardRepo, logger *slog.Logger, auditSvc *AuditService, clock ports.Clock) *DashboardService {
	return &DashboardService{repo: repo, logger: logger, audit: auditSvc, clock: clock}
}

// computeETag derives an ETag from the serialized state.
func computeETag(parts ...any) string {
	raw, _ := json.Marshal(parts)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}

// DashboardWithCards is the API-facing dashboard with its cards.
type DashboardWithCards struct {
	Dashboard dashboard.Dashboard
	// ShareLinkID is set when the dashboard was reached through a share
	// link; queries it triggers are audited against it.
	ShareLinkID string          `json:"-"`
	Layout      json.RawMessage `json:"layout"`
	Filters     json.RawMessage `json:"filters"`
	Settings    json.RawMessage `json:"settings"`
	Cards       []dashboard.Card
}

// SpecForCard returns the stored query_spec of the chart referenced by a
// card (empty when the card is a text card or the chart is missing).
func (d *DashboardWithCards) SpecForCard(ctx context.Context, chartssvc *ChartService, chartID string) json.RawMessage {
	if chartssvc == nil {
		return nil
	}
	c, err := chartssvc.GetByIDForShare(ctx, chartID)
	if err != nil {
		return nil
	}
	return c.QuerySpec
}

// canReadDash enforces the resource policy: owner, or workspace-shared.
func canReadDash(d dashboard.Dashboard, actor user.SafeUser) bool {
	return authz.Decide(authz.ResourceDashboard, authz.ActionView, authActor(actor), contentOwnership(d.OwnerID, string(d.Visibility), actor))
}

// canWriteDash enforces the resource policy: owner or admin for edits.
func canWriteDash(d dashboard.Dashboard, actor user.SafeUser) bool {
	return authz.Decide(authz.ResourceDashboard, authz.ActionEdit, authActor(actor), contentOwnership(d.OwnerID, string(d.Visibility), actor))
}

// canRemoveDash enforces the resource policy: owner or admin for deletes.
func canRemoveDash(d dashboard.Dashboard, actor user.SafeUser) bool {
	return authz.Decide(authz.ResourceDashboard, authz.ActionDelete, authActor(actor), contentOwnership(d.OwnerID, string(d.Visibility), actor))
}

// Create saves a new dashboard. Editors+ only.
func (s *DashboardService) Create(ctx context.Context, actor user.SafeUser, name string, visibility dashboard.Visibility, layout, filters, settings []byte, meta RequestMeta) (dashboard.Dashboard, error) {
	if err := requireDecide(authz.ResourceDashboard, authz.ActionCreate, actor, authz.NotApplicable, "dashboard creation requires editor role"); err != nil {
		return dashboard.Dashboard{}, err
	}
	if name == "" {
		return dashboard.Dashboard{}, fmt.Errorf("%w: name is required", ErrValidation)
	}
	if layout == nil {
		layout = []byte("[]")
	}
	if filters == nil {
		filters = []byte("[]")
	}
	if settings == nil {
		settings = []byte("{}")
	}
	created, err := s.repo.Create(ctx, dashboard.Dashboard{
		OwnerID: actor.ID, Name: name, Visibility: visibility,
	}, layout, filters, settings)
	if err != nil {
		return dashboard.Dashboard{}, err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "dashboard.create", Entity: "dashboard", EntityID: created.ID, At: s.clock.Now(),
	})
	return created, nil
}

// Get returns one dashboard with cards if readable.
func (s *DashboardService) Get(ctx context.Context, actor user.SafeUser, id string) (*DashboardWithCards, error) {
	d, layout, filters, settings, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !canReadDash(d, actor) {
		return nil, fmt.Errorf("%w: dashboard is private", ErrForbidden)
	}
	cards, err := s.repo.ListCards(ctx, id)
	if err != nil {
		return nil, err
	}
	return &DashboardWithCards{
		Dashboard: d, Layout: layout, Filters: filters, Settings: settings, Cards: cards,
	}, nil
}

// DashboardListPage is one page of visible dashboards.
type DashboardListPage struct {
	Items []dashboard.Dashboard
	Total int64
}

// List returns visible dashboards.
func (s *DashboardService) List(ctx context.Context, actor user.SafeUser, page, pageSize int) (DashboardListPage, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	rows, total, err := s.repo.ListVisible(ctx, actor.ID, pageSize, (page-1)*pageSize)
	if err != nil {
		return DashboardListPage{}, err
	}
	return DashboardListPage{Items: rows, Total: total}, nil
}

// UpdateMeta renames / changes visibility (owner or admin).
func (s *DashboardService) UpdateMeta(ctx context.Context, actor user.SafeUser, id string, name string, visibility dashboard.Visibility) (dashboard.Dashboard, error) {
	existing, _, _, _, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return dashboard.Dashboard{}, err
	}
	if !canWriteDash(existing, actor) {
		return dashboard.Dashboard{}, fmt.Errorf("%w: only the owner or an admin can edit this dashboard", ErrForbidden)
	}
	updated, err := s.repo.UpdateMeta(ctx, id, dashboard.Dashboard{Name: name, Visibility: visibility})
	if err != nil {
		return dashboard.Dashboard{}, err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "dashboard.update", Entity: "dashboard", EntityID: id, At: s.clock.Now(),
	})
	return updated, nil
}

// UpdateLayoutInput carries the layout payload + expected ETag.
type UpdateLayoutInput struct {
	Layout       json.RawMessage
	Filters      json.RawMessage
	Settings     json.RawMessage
	ExpectedETag string
	Cards        []dashboard.Card
}

// UpdateLayout applies the layout with optimistic locking and swaps cards.
func (s *DashboardService) UpdateLayout(ctx context.Context, actor user.SafeUser, id string, in UpdateLayoutInput, meta RequestMeta) (dashboard.Dashboard, string, error) {
	existing, _, _, _, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return dashboard.Dashboard{}, "", err
	}
	if !canWriteDash(existing, actor) {
		return dashboard.Dashboard{}, "", fmt.Errorf("%w: only the owner or an admin can edit this dashboard", ErrForbidden)
	}
	if in.Layout == nil {
		in.Layout = []byte("[]")
	}
	if in.Filters == nil {
		in.Filters = []byte("[]")
	}
	if in.Settings == nil {
		in.Settings = []byte("{}")
	}
	newETag := computeETag(in.Layout, in.Filters, in.Settings, in.Cards)
	updated, err := s.repo.UpdateLayout(ctx, id, in.Layout, in.Filters, in.Settings, newETag, in.ExpectedETag)
	if err != nil {
		if errors.Is(err, ports.ErrConflict) {
			return dashboard.Dashboard{}, "", fmt.Errorf("%w: layout was modified by someone else — reload and retry", ErrConflict)
		}
		return dashboard.Dashboard{}, "", err
	}
	if err := s.repo.ReplaceCards(ctx, id, in.Cards); err != nil {
		return dashboard.Dashboard{}, "", err
	}
	if s.lineage != nil {
		s.lineage(ctx, updated, in.Cards)
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "dashboard.layout_update", Entity: "dashboard", EntityID: id,
		Metadata: map[string]any{"cards": len(in.Cards), "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return updated, newETag, nil
}

// Duplicate clones a dashboard (owner+admin): cards reference the same charts.
func (s *DashboardService) Duplicate(ctx context.Context, actor user.SafeUser, id string, meta RequestMeta) (dashboard.Dashboard, error) {
	source, layout, filters, settings, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return dashboard.Dashboard{}, err
	}
	if !canReadDash(source, actor) {
		return dashboard.Dashboard{}, fmt.Errorf("%w: dashboard is private", ErrForbidden)
	}
	if !authz.Decide(authz.ResourceDashboard, authz.ActionCreate, authActor(actor), authz.NotApplicable) {
		return dashboard.Dashboard{}, fmt.Errorf("%w: dashboard creation requires editor role", ErrForbidden)
	}
	cards, err := s.repo.ListCards(ctx, id)
	if err != nil {
		return dashboard.Dashboard{}, err
	}
	created, err := s.repo.Create(ctx, dashboard.Dashboard{
		OwnerID: actor.ID, Name: source.Name + " (copy)", Visibility: dashboard.VisibilityPrivate,
	}, layout, filters, settings)
	if err != nil {
		return dashboard.Dashboard{}, err
	}
	if err := s.repo.ReplaceCards(ctx, created.ID, cards); err != nil {
		return dashboard.Dashboard{}, err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "dashboard.duplicate", Entity: "dashboard", EntityID: created.ID,
		Metadata: map[string]any{"source": id, "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return created, nil
}

// Delete removes a dashboard (owner or admin).
func (s *DashboardService) Delete(ctx context.Context, actor user.SafeUser, id string) error {
	existing, _, _, _, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if !canRemoveDash(existing, actor) {
		return fmt.Errorf("%w: only the owner or an admin can delete this dashboard", ErrForbidden)
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "dashboard.delete", Entity: "dashboard", EntityID: id, At: s.clock.Now(),
	})
	if s.remove != nil {
		s.remove(ctx, id)
	}
	return nil
}
