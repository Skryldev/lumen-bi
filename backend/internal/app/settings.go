package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/settings"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// settingsCacheTTL is how long a read is served from memory. Settings change
// rarely; a query must not pay a metadata-database round trip for them.
const settingsCacheTTL = 5 * time.Second

// SettingsService reads and writes the workspace settings: the query
// complexity budget and the workspace time zone.
//
// Resolution is layered per setting — default, then environment, then the
// stored value — so a deployment can set a baseline in the environment and an
// administrator can tighten or relax it at runtime. A stored value that no
// longer validates makes every read fail (and be logged) rather than silently
// fall back: a wrong time zone would quietly change what "today" means.
type SettingsService struct {
	repo   ports.SettingsRepo // nil: environment and defaults only
	env    settings.Workspace
	clock  ports.Clock
	logger *slog.Logger
	audit  *AuditService

	mu        sync.Mutex
	cached    settings.Workspace
	loaded    bool
	fetchedAt time.Time
}

// NewSettingsService wires the service.
func NewSettingsService(repo ports.SettingsRepo, env settings.Workspace, clock ports.Clock, logger *slog.Logger, auditSvc *AuditService) *SettingsService {
	if logger == nil {
		logger = slog.Default()
	}
	return &SettingsService{repo: repo, env: env, clock: clock, logger: logger, audit: auditSvc}
}

// Effective returns the resolved settings.
func (s *SettingsService) Effective(ctx context.Context) (settings.Effective, error) {
	stored, err := s.stored(ctx)
	if err != nil {
		return settings.Effective{}, err
	}
	eff, err := settings.Resolve(s.env, stored)
	if err != nil {
		s.logger.Error("workspace settings are invalid", "err", err)
		return settings.Effective{}, fmt.Errorf("workspace settings are invalid: %w", err)
	}
	return eff, nil
}

// stored returns the settings kept in the database, cached for a few seconds.
func (s *SettingsService) stored(ctx context.Context) (settings.Workspace, error) {
	if s.repo == nil {
		return settings.Workspace{}, nil
	}
	s.mu.Lock()
	fresh := s.loaded && s.clock.Now().Sub(s.fetchedAt) < settingsCacheTTL
	cached := s.cached
	s.mu.Unlock()
	if fresh {
		return cached, nil
	}
	raw, err := s.repo.All(ctx)
	if err != nil {
		return settings.Workspace{}, err
	}
	var ws settings.Workspace
	if doc, ok := raw[settings.KeyTimezone]; ok {
		if err := json.Unmarshal(doc, &ws.Timezone); err != nil {
			return settings.Workspace{}, fmt.Errorf("setting %s: %w", settings.KeyTimezone, err)
		}
	}
	if doc, ok := raw[settings.KeyBudget]; ok {
		if err := json.Unmarshal(doc, &ws.Budget); err != nil {
			return settings.Workspace{}, fmt.Errorf("setting %s: %w", settings.KeyBudget, err)
		}
	}
	s.mu.Lock()
	s.cached, s.loaded, s.fetchedAt = ws, true, s.clock.Now()
	s.mu.Unlock()
	return ws, nil
}

// View lists every effective setting and where it comes from.
func (s *SettingsService) View(ctx context.Context) (settings.List, error) {
	eff, err := s.Effective(ctx)
	if err != nil {
		return settings.List{}, err
	}
	return eff.List(), nil
}

// Update applies a patch to the stored settings (admin only). Fields the
// patch leaves out keep their stored value.
func (s *SettingsService) Update(ctx context.Context, actor user.SafeUser, patch settings.Workspace, meta RequestMeta) (settings.List, error) {
	if err := requireDecide(authz.ResourceWorkspace, authz.ActionManage, actor, authz.NotApplicable, "admin role required"); err != nil {
		return settings.List{}, err
	}
	if err := patch.Validate(); err != nil {
		return settings.List{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if s.repo == nil {
		return settings.List{}, fmt.Errorf("%w: settings cannot be changed in this deployment", ErrValidation)
	}
	current, err := s.stored(ctx)
	if err != nil {
		return settings.List{}, err
	}
	changed := patch.Changed(current)
	if len(changed) > 0 {
		merged := patch.Merge(current)
		if patch.Timezone != "" {
			if err := s.put(ctx, settings.KeyTimezone, merged.Timezone); err != nil {
				return settings.List{}, err
			}
		}
		if patch.Budget != (querying.BudgetOverrides{}) {
			if err := s.put(ctx, settings.KeyBudget, merged.Budget); err != nil {
				return settings.List{}, err
			}
		}
		s.mu.Lock()
		s.loaded = false
		s.mu.Unlock()
		s.audit.Write(ctx, audit.Event{
			ActorID: actor.ID, ActorEmail: actor.Email,
			Action: "settings.update", Entity: audit.EntitySettings,
			Metadata: map[string]any{"keys": changed, "request_id": meta.RequestID},
			IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
		})
		s.logger.Info("workspace settings updated", "actor_id", actor.ID, "keys", changed)
	}
	return s.View(ctx)
}

// put stores one setting only when its document is valid JSON.
func (s *SettingsService) put(ctx context.Context, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.repo.Put(ctx, key, raw)
}
