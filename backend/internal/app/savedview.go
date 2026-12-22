package app

// SavedViewService (V2 §10.10): named, re-runnable QuerySpecs with shared
// content rules. The spec is validated through the planning gate at write
// time — the same check /query/run applies — so a stored view can never
// hold something the gate would refuse.

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/savedview"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// SavedViewService creates, reads and manages saved views.
type SavedViewService struct {
	repo   ports.SavedViewRepo
	dsRepo ports.DataSourceRepo
	plan   SpecPlanner
	clock  ports.Clock
	logger *slog.Logger
	audit  *AuditService
}

// NewSavedViewService wires the saved-view service. The planner validates
// every stored spec against the published layer without executing it.
func NewSavedViewService(repo ports.SavedViewRepo, dsRepo ports.DataSourceRepo, plan SpecPlanner, clock ports.Clock, logger *slog.Logger, auditSvc *AuditService) *SavedViewService {
	return &SavedViewService{repo: repo, dsRepo: dsRepo, plan: plan, clock: clock, logger: logger, audit: auditSvc}
}

// SavedViewWithOwnership pairs a record with the caller's relation to it.
type SavedViewWithOwnership struct {
	View      savedview.SavedView
	Ownership authz.Ownership
}

// Create validates and stores a new view owned by the actor.
func (s *SavedViewService) Create(ctx context.Context, actor user.SafeUser, dataSourceID, name, visibility, rawSpec string) (savedview.SavedView, error) {
	if !authz.Decide(authz.ResourceSavedView, authz.ActionCreate, authActor(actor), authz.NotApplicable) {
		return savedview.SavedView{}, fmt.Errorf("%w: saving views requires the editor role", ErrForbidden)
	}
	view, err := s.build(ctx, actor, dataSourceID, name, visibility, rawSpec)
	if err != nil {
		return savedview.SavedView{}, err
	}
	created, err := s.repo.Create(ctx, view)
	if err != nil {
		if isUniqueViolation(err) {
			return savedview.SavedView{}, fmt.Errorf("%w: you already have a saved view named %q", ErrConflict, view.Name)
		}
		return savedview.SavedView{}, err
	}
	s.auditWrite(ctx, actor, "saved_view.create", created.ID)
	return created, nil
}

// List returns the actor's own views plus workspace-visible ones.
func (s *SavedViewService) List(ctx context.Context, actor user.SafeUser, page, pageSize int) ([]SavedViewWithOwnership, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 50
	}
	items, total, err := s.repo.ListVisible(ctx, actor.ID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	out := make([]SavedViewWithOwnership, 0, len(items))
	for _, v := range items {
		out = append(out, SavedViewWithOwnership{
			View:      v,
			Ownership: contentOwnership(v.OwnerID, string(v.Visibility), actor),
		})
	}
	return out, total, nil
}

// Get reads one view if the caller may see it.
func (s *SavedViewService) Get(ctx context.Context, actor user.SafeUser, id string) (savedview.SavedView, error) {
	view, err := s.repo.Get(ctx, id)
	if err != nil {
		return savedview.SavedView{}, err
	}
	if !s.canView(view, actor) {
		return savedview.SavedView{}, fmt.Errorf("%w: this saved view is private", ErrForbidden)
	}
	return view, nil
}

// Update changes name, visibility and/or spec (all optional; empty strings
// keep the current value) when the caller may edit the record.
func (s *SavedViewService) Update(ctx context.Context, actor user.SafeUser, id, name, visibility, rawSpec string) (savedview.SavedView, error) {
	view, err := s.repo.Get(ctx, id)
	if err != nil {
		return savedview.SavedView{}, err
	}
	if !authz.Decide(authz.ResourceSavedView, authz.ActionEdit, authActor(actor), contentOwnership(view.OwnerID, string(view.Visibility), actor)) {
		return savedview.SavedView{}, fmt.Errorf("%w: only the owner or an admin can edit this saved view", ErrForbidden)
	}
	if name != "" {
		view.Name = name
	}
	if visibility != "" {
		view.Visibility = savedview.Visibility(visibility)
	}
	if rawSpec != "" {
		if err := s.validateSpec(ctx, actor, view.DataSourceID, rawSpec); err != nil {
			return savedview.SavedView{}, err
		}
		view.Spec = []byte(rawSpec)
	}
	if err := view.Validate(); err != nil {
		return savedview.SavedView{}, err
	}
	updated, err := s.repo.Update(ctx, view)
	if err != nil {
		return savedview.SavedView{}, err
	}
	s.auditWrite(ctx, actor, "saved_view.update", updated.ID)
	return updated, nil
}

// Delete removes a view when the caller may delete it.
func (s *SavedViewService) Delete(ctx context.Context, actor user.SafeUser, id string) error {
	view, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if !authz.Decide(authz.ResourceSavedView, authz.ActionDelete, authActor(actor), contentOwnership(view.OwnerID, string(view.Visibility), actor)) {
		return fmt.Errorf("%w: only the owner or an admin can delete this saved view", ErrForbidden)
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.auditWrite(ctx, actor, "saved_view.delete", id)
	return nil
}

// Duplicate copies a visible view under the actor's ownership.
func (s *SavedViewService) Duplicate(ctx context.Context, actor user.SafeUser, id string) (savedview.SavedView, error) {
	source, err := s.repo.Get(ctx, id)
	if err != nil {
		return savedview.SavedView{}, err
	}
	if !s.canView(source, actor) {
		return savedview.SavedView{}, fmt.Errorf("%w: this saved view is private", ErrForbidden)
	}
	// The duplicate belongs to the duplicator: a viewer may copy what they
	// can see only if they may create — i.e. editors and admins.
	if !authz.Decide(authz.ResourceSavedView, authz.ActionCreate, authActor(actor), authz.NotApplicable) {
		return savedview.SavedView{}, fmt.Errorf("%w: duplicating views requires the editor role", ErrForbidden)
	}
	dup, err := s.build(ctx, actor, source.DataSourceID, source.Name+" (copy)", string(source.Visibility), string(source.Spec))
	if err != nil {
		return savedview.SavedView{}, err
	}
	// Names are unique per owner; on a collision walk the "(copy N)" ladder.
	for attempt := 2; ; attempt++ {
		created, err := s.repo.Create(ctx, dup)
		if err == nil {
			s.auditWrite(ctx, actor, "saved_view.duplicate", created.ID)
			return created, nil
		}
		if !isUniqueViolation(err) || attempt > 20 {
			return savedview.SavedView{}, err
		}
		dup.Name = fmt.Sprintf("%s (copy %d)", source.Name, attempt)
	}
}

// build assembles and validates a record before storage.
func (s *SavedViewService) build(ctx context.Context, actor user.SafeUser, dataSourceID, name, visibility, rawSpec string) (savedview.SavedView, error) {
	view := savedview.SavedView{
		OwnerID:      actor.ID,
		Name:         strings.TrimSpace(name),
		DataSourceID: dataSourceID,
		Spec:         []byte(rawSpec),
		Visibility:   savedview.Visibility(visibility),
		Version:      1,
	}
	if view.Visibility == "" {
		view.Visibility = savedview.VisPrivate
	}
	if err := view.Validate(); err != nil {
		return savedview.SavedView{}, err
	}
	if _, _, err := s.dsRepo.GetByID(ctx, dataSourceID); err != nil {
		return savedview.SavedView{}, err
	}
	if err := s.validateSpec(ctx, actor, dataSourceID, rawSpec); err != nil {
		return savedview.SavedView{}, err
	}
	return view, nil
}

// validateSpec plans the spec without executing: the same gate, the same
// policies, the same refusals as /query/run.
func (s *SavedViewService) validateSpec(ctx context.Context, actor user.SafeUser, dataSourceID, rawSpec string) error {
	spec, err := querying.ParseQuerySpec([]byte(rawSpec))
	if err != nil {
		return err // typed: INVALID_SPEC names the unknown field
	}
	if s.plan == nil {
		return fmt.Errorf("%w: semantic layer not ready", ErrValidation)
	}
	if _, err := s.plan(ctx, actor, dataSourceID, spec); err != nil {
		return err
	}
	return nil
}

func (s *SavedViewService) canView(view savedview.SavedView, actor user.SafeUser) bool {
	return authz.Decide(authz.ResourceSavedView, authz.ActionView, authActor(actor), contentOwnership(view.OwnerID, string(view.Visibility), actor))
}

func (s *SavedViewService) auditWrite(ctx context.Context, actor user.SafeUser, action, viewID string) {
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: action, Entity: audit.EntitySavedView, EntityID: viewID,
		At: s.clock.Now(),
	})
}
