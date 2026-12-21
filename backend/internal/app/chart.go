package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/charts"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// ChartService implements saved-chart access rules through the resource
// policy (authz.Decide): create needs the editor role; read = owner or
// workspace-shared; edit/delete = owner or admin.
type ChartService struct {
	repo    ports.ChartRepo
	logger  *slog.Logger
	audit   *AuditService
	clock   ports.Clock
	planner SpecPlanner
	// lineage is called after a save or delete; nil = lineage not wired.
	lineage func(ctx context.Context, chart charts.Chart, specJSON []byte)
	remove  func(ctx context.Context, id string)
}

// WithLineageSync installs the hooks that maintain the chart's graph.
func (s *ChartService) WithLineageSync(sync func(ctx context.Context, chart charts.Chart, specJSON []byte), remove func(ctx context.Context, id string)) {
	s.lineage, s.remove = sync, remove
}

// SpecPlanner validates a spec the way it would run: against the published
// layer, under the actor's policies and the workspace budget (provided by
// QueryService.Plan).
type SpecPlanner func(ctx context.Context, actor user.SafeUser, dataSourceID string, spec querying.Spec) (*querying.LogicalQueryPlan, error)

// NewChartService wires the service.
func NewChartService(repo ports.ChartRepo, planner SpecPlanner, logger *slog.Logger, auditSvc *AuditService, clock ports.Clock) *ChartService {
	return &ChartService{repo: repo, planner: planner, logger: logger, audit: auditSvc, clock: clock}
}

// validSpec parses a stored or submitted spec strictly (no unknown fields)
// and plans it, so a chart can only be saved when it would run.
func (s *ChartService) validSpec(ctx context.Context, actor user.SafeUser, dataSourceID string, raw json.RawMessage) error {
	spec, err := querying.ParseQuerySpec(raw)
	if err != nil {
		return err // typed: INVALID_SPEC names the unknown field
	}
	if s.planner == nil {
		return fmt.Errorf("%w: semantic layer not ready", ErrValidation)
	}
	if _, err := s.planner(ctx, actor, dataSourceID, spec); err != nil {
		return err
	}
	return nil
}

// auditWrite records a chart audit event (best-effort).
func (s *ChartService) auditWrite(ctx context.Context, actor user.SafeUser, action, chartID string) {
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: action, Entity: "chart", EntityID: chartID, At: s.clock.Now(),
	})
}

// ChartWithSpec is the API-facing chart with its spec/config documents.
type ChartWithSpec struct {
	Chart     charts.Chart
	QuerySpec json.RawMessage `json:"query_spec"`
	VizConfig json.RawMessage `json:"viz_config"`
}

// contentOwnership derives the ownership relation for a chart or dashboard.
func contentOwnership(ownerID, visibility string, actor user.SafeUser) authz.Ownership {
	return authz.OwnershipOf(authz.ContentEntity{OwnerID: ownerID, Visibility: visibility}, authActor(actor))
}

// canRead enforces the resource policy: owner, or workspace-shared content.
func canRead(c charts.Chart, actor user.SafeUser) bool {
	return authz.Decide(authz.ResourceChart, authz.ActionView, authActor(actor), contentOwnership(c.OwnerID, string(c.Visibility), actor))
}

// canWrite enforces the resource policy: owner or admin for edits.
func canWrite(c charts.Chart, actor user.SafeUser) bool {
	return authz.Decide(authz.ResourceChart, authz.ActionEdit, authActor(actor), contentOwnership(c.OwnerID, string(c.Visibility), actor))
}

// canRemove enforces the resource policy: owner or admin for deletes.
func canRemove(c charts.Chart, actor user.SafeUser) bool {
	return authz.Decide(authz.ResourceChart, authz.ActionDelete, authActor(actor), contentOwnership(c.OwnerID, string(c.Visibility), actor))
}

// Create saves a chart. Editors and admins only.
func (s *ChartService) Create(ctx context.Context, actor user.SafeUser, c charts.Chart, querySpec, vizConfig json.RawMessage) (ChartWithSpec, error) {
	if err := requireDecide(authz.ResourceChart, authz.ActionCreate, actor, authz.NotApplicable, "chart creation requires editor role"); err != nil {
		return ChartWithSpec{}, err
	}
	if c.Name == "" {
		return ChartWithSpec{}, fmt.Errorf("%w: name is required", ErrValidation)
	}
	if !charts.ValidViz(c.VizType) {
		return ChartWithSpec{}, fmt.Errorf("%w: unknown visualization type %q", ErrValidation, c.VizType)
	}
	// A chart can only be saved when its spec would run for its author.
	if err := s.validSpec(ctx, actor, c.DataSourceID, querySpec); err != nil {
		return ChartWithSpec{}, err
	}
	if vizConfig == nil {
		vizConfig = json.RawMessage("{}")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return ChartWithSpec{}, err
	}
	c.ID = id.String()
	c.OwnerID = actor.ID
	if c.Visibility == "" {
		c.Visibility = charts.VisibilityPrivate
	}
	created, err := s.repo.Create(ctx, c, querySpec, vizConfig)
	if err != nil {
		if isUniqueViolation(err) {
			return ChartWithSpec{}, fmt.Errorf("%w: you already have a chart named %q", ErrConflict, c.Name)
		}
		return ChartWithSpec{}, err
	}
	s.auditWrite(ctx, actor, "chart.create", created.ID)
	if s.lineage != nil {
		s.lineage(ctx, created, querySpec)
	}
	return ChartWithSpec{Chart: created, QuerySpec: querySpec, VizConfig: vizConfig}, nil
}

// Get returns one chart if readable by the actor.
func (s *ChartService) Get(ctx context.Context, actor user.SafeUser, id string) (ChartWithSpec, error) {
	c, querySpec, vizConfig, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return ChartWithSpec{}, err
	}
	if !canRead(c, actor) {
		return ChartWithSpec{}, fmt.Errorf("%w: chart is private", ErrForbidden)
	}
	return ChartWithSpec{Chart: c, QuerySpec: querySpec, VizConfig: vizConfig}, nil
}

// ChartList is one page of charts visible to the actor.
type ChartList struct {
	Items []ChartWithSpec
	Total int64
}

// GetByIDForShare loads a chart's spec/config WITHOUT an actor check — the
// share-token boundary has already validated access via the token. Package-
// private: reachable only through the app service graph.
func (s *ChartService) GetByIDForShare(ctx context.Context, id string) (ChartWithSpec, error) {
	c, querySpec, vizConfig, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return ChartWithSpec{}, err
	}
	return ChartWithSpec{Chart: c, QuerySpec: querySpec, VizConfig: vizConfig}, nil
}

// List returns visible charts.
func (s *ChartService) List(ctx context.Context, actor user.SafeUser, page, pageSize int) (ChartList, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	rows, total, err := s.repo.ListVisible(ctx, actor.ID, pageSize, (page-1)*pageSize)
	if err != nil {
		return ChartList{}, err
	}
	items := make([]ChartWithSpec, 0, len(rows))
	for _, c := range rows {
		_, querySpec, vizConfig, err := s.repo.GetByID(ctx, c.ID)
		if err != nil {
			continue // chart vanished mid-list; skip
		}
		items = append(items, ChartWithSpec{Chart: c, QuerySpec: querySpec, VizConfig: vizConfig})
	}
	return ChartList{Items: items, Total: total}, nil
}

// Update applies a partial update (owner or admin).
func (s *ChartService) Update(ctx context.Context, actor user.SafeUser, id string, patch charts.Patch, querySpec, vizConfig json.RawMessage) (ChartWithSpec, error) {
	existing, _, _, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return ChartWithSpec{}, err
	}
	if !canWrite(existing, actor) {
		return ChartWithSpec{}, fmt.Errorf("%w: only the owner or an admin can edit this chart", ErrForbidden)
	}
	if patch.VizType != nil && !charts.ValidViz(*patch.VizType) {
		return ChartWithSpec{}, fmt.Errorf("%w: unknown visualization type", ErrValidation)
	}
	if querySpec != nil {
		if err := s.validSpec(ctx, actor, existing.DataSourceID, querySpec); err != nil {
			return ChartWithSpec{}, err
		}
	}
	updated, err := s.repo.Update(ctx, id, patch, querySpec, vizConfig)
	if err != nil {
		return ChartWithSpec{}, err
	}
	s.auditWrite(ctx, actor, "chart.update", id)
	if s.lineage != nil {
		s.lineage(ctx, updated, querySpec)
	}
	_, querySpec, vizConfig, _ = s.repo.GetByID(ctx, id)
	return ChartWithSpec{Chart: updated, QuerySpec: querySpec, VizConfig: vizConfig}, nil
}

// Delete removes a chart (owner or admin).
func (s *ChartService) Delete(ctx context.Context, actor user.SafeUser, id string) error {
	existing, _, _, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if !canRemove(existing, actor) {
		return fmt.Errorf("%w: only the owner or an admin can delete this chart", ErrForbidden)
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.auditWrite(ctx, actor, "chart.delete", id)
	if s.remove != nil {
		s.remove(ctx, id)
	}
	return nil
}
