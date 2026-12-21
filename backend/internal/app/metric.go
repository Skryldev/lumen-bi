package app

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/governance"
	"github.com/lumenbi/backend/internal/domain/metrics"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// MetricService is the governed metric registry (ADR-0009): admin-authored
// business calculations over the published semantic layer, versioned, and
// queryable once published. The query service reads published metrics
// through Loader, so a spec can reference a metric by name exactly like a
// semantic measure.
type MetricService struct {
	repo   ports.MetricRepo
	semSvc *SemanticService
	audit  *AuditService
	clock  ports.Clock
	log    *slog.Logger
	// lineage records metric nodes and their dependencies (ADR-0011);
	// lineageRemove forgets a deleted metric. Nil = not wired.
	lineage       func(ctx context.Context, m metrics.Metric, refMetricIDs, refMeasureIDs []string)
	lineageRemove func(ctx context.Context, id string)
}

// NewMetricService wires the service.
func NewMetricService(repo ports.MetricRepo, semSvc *SemanticService, auditSvc *AuditService, clock ports.Clock, logger *slog.Logger) *MetricService {
	if logger == nil {
		logger = slog.Default()
	}
	return &MetricService{repo: repo, semSvc: semSvc, audit: auditSvc, clock: clock, log: logger}
}

// WithLineageSync installs the hooks that maintain the metric's graph.
func (s *MetricService) WithLineageSync(sync func(ctx context.Context, m metrics.Metric, refMetricIDs, refMeasureIDs []string), remove func(ctx context.Context, id string)) {
	s.lineage, s.lineageRemove = sync, remove
}

func (s *MetricService) requireAdmin(actor user.SafeUser) error {
	return requireDecide(authz.ResourceMetric, authz.ActionManage, actor, authz.NotApplicable, "admin role required")
}

// validate checks a metric on its own and against the published layer: the
// formula must parse, and every identifier it references must be another
// metric of this data source or a measure of the metric's model (bare, or
// qualified as model.name). Cycles are detected across the whole set.
// normalizeMetric fills the defaults the schema requires before anything is
// stored: an omitted format is a number.
func normalizeMetric(m metrics.Metric) metrics.Metric {
	if m.Format == "" {
		m.Format = metrics.FormatNumber
	}
	return m
}

func (s *MetricService) validate(ctx context.Context, m metrics.Metric, all []metrics.Metric) (refIDs []string, err error) {
	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	published, err := s.semSvc.LoadPublished(ctx, m.DataSourceID, 0)
	if err != nil {
		return nil, fmt.Errorf("%w: publish a semantic layer before defining metrics", ErrValidation)
	}
	fields := governance.IndexFields(querying.SemanticLayer{
		Models: published.Models, Dimensions: published.Dimensions, Measures: published.Measures, Joins: published.Joins,
	})
	modelName := ""
	for _, model := range published.Models {
		if model.ID == m.ModelID {
			modelName = model.Name
		}
	}
	if modelName == "" {
		return nil, fmt.Errorf("%w: the metric's model is not in the published layer", ErrValidation)
	}
	refs, err := m.FormulaIdentRefs()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	otherNames := make(map[string]string, len(all)) // metric name → id
	for _, other := range all {
		if other.ID != m.ID {
			otherNames[other.Name] = other.ID
		}
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		key := ref
		if !strings.Contains(ref, ".") && otherNames[ref] == "" {
			key = modelName + "." + ref
		}
		switch {
		case otherNames[ref] != "":
			refIDs = append(refIDs, otherNames[ref])
		case !fields.Has(key):
			return nil, fmt.Errorf("%w: the formula references %q, which is neither a metric nor a measure of the published layer", ErrValidation, ref)
		case fields.HasDimension(key):
			return nil, fmt.Errorf("%w: the formula references %q, which is a dimension — formulas aggregate measures", ErrValidation, ref)
		}
		seen[ref] = true
	}
	// Cycles across the metric set: this metric's formula plus every other
	// metric's must resolve in some order.
	refsMap := make(map[string][]string, len(all)+1)
	formulas := make(map[string]string, len(all)+1)
	for _, other := range all {
		if other.ID == m.ID {
			continue
		}
		if list, err := other.FormulaIdentRefs(); err == nil {
			refsMap[other.Name] = list
			formulas[other.Name] = other.Formula
		}
	}
	refsMap[m.Name] = refs
	leaves := make([]string, 0)
	// Leaf = anything that is not itself a metric name.
	for name, list := range refsMap {
		_ = name
		for _, ref := range list {
			if _, isMetric := refsMap[ref]; !isMetric {
				leaves = append(leaves, ref)
			}
		}
	}
	if _, err := metrics.NewDependencyGraphFromRefs(refsMap, leaves).ResolveOrder([]string{m.Name}); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	return refIDs, nil
}

// Create stores a metric as a draft.
func (s *MetricService) Create(ctx context.Context, actor user.SafeUser, m metrics.Metric, meta RequestMeta) (metrics.Metric, error) {
	if err := s.requireAdmin(actor); err != nil {
		return metrics.Metric{}, err
	}
	m.Name = strings.TrimSpace(m.Name)
	m = normalizeMetric(m)
	all, err := s.repo.List(ctx, m.DataSourceID)
	if err != nil {
		return metrics.Metric{}, err
	}
	for _, other := range all {
		if other.Name == m.Name {
			return metrics.Metric{}, fmt.Errorf("%w: a metric named %q already exists", ErrConflict, m.Name)
		}
	}
	refIDs, err := s.validate(ctx, m, all)
	if err != nil {
		return metrics.Metric{}, err
	}
	m.Status, m.Version, m.OwnerID = metrics.StatusDraft, 1, actor.ID
	created, err := s.repo.Create(ctx, m)
	if err != nil {
		if isUniqueViolation(err) {
			return metrics.Metric{}, fmt.Errorf("%w: a metric named %q already exists", ErrConflict, m.Name)
		}
		return metrics.Metric{}, err
	}
	if err := s.repo.ReplaceDependencies(ctx, created.ID, refIDs); err != nil {
		return metrics.Metric{}, err
	}
	s.record(ctx, actor, "metric.create", created, meta, nil)
	s.syncLineage(ctx, created, all)
	return created, nil
}

// Update changes a draft. A published metric is versioned: any change bumps
// the version, so a plan built under the old definition can never be served
// from cache after the change.
func (s *MetricService) Update(ctx context.Context, actor user.SafeUser, id string, next metrics.Metric, meta RequestMeta) (metrics.Metric, error) {
	if err := s.requireAdmin(actor); err != nil {
		return metrics.Metric{}, err
	}
	current, err := s.repo.Get(ctx, id)
	if err != nil {
		return metrics.Metric{}, err
	}
	next.ID, next.DataSourceID, next.ModelID, next.OwnerID = current.ID, current.DataSourceID, current.ModelID, current.OwnerID
	// The status changes only through Publish; an update never unpublishes.
	next.Status = current.Status
	next.Name = strings.TrimSpace(next.Name)
	next = normalizeMetric(next)
	all, err := s.repo.List(ctx, current.DataSourceID)
	if err != nil {
		return metrics.Metric{}, err
	}
	for _, other := range all {
		if other.ID != current.ID && other.Name == next.Name {
			return metrics.Metric{}, fmt.Errorf("%w: a metric named %q already exists", ErrConflict, next.Name)
		}
	}
	refIDs, err := s.validate(ctx, next, all)
	if err != nil {
		return metrics.Metric{}, err
	}
	next.Version = current.Version
	if metricChanged(current, next) {
		next.Version = current.Version + 1
	}
	updated, err := s.repo.Update(ctx, next)
	if err != nil {
		return metrics.Metric{}, err
	}
	if err := s.repo.ReplaceDependencies(ctx, updated.ID, refIDs); err != nil {
		return metrics.Metric{}, err
	}
	s.record(ctx, actor, "metric.update", updated, meta, []string{"version"})
	s.syncLineage(ctx, updated, all)
	return updated, nil
}

// Publish makes a metric queryable. It is checked exactly as a draft would
// be, so nothing queryable can reference something the planner refuses.
func (s *MetricService) Publish(ctx context.Context, actor user.SafeUser, id string, meta RequestMeta) (metrics.Metric, error) {
	if err := s.requireAdmin(actor); err != nil {
		return metrics.Metric{}, err
	}
	current, err := s.repo.Get(ctx, id)
	if err != nil {
		return metrics.Metric{}, err
	}
	all, err := s.repo.List(ctx, current.DataSourceID)
	if err != nil {
		return metrics.Metric{}, err
	}
	if _, err := s.validate(ctx, current, all); err != nil {
		return metrics.Metric{}, err
	}
	current.Status = metrics.StatusPublished
	published, err := s.repo.Update(ctx, current)
	if err != nil {
		return metrics.Metric{}, err
	}
	s.record(ctx, actor, "metric.publish", published, meta, nil)
	return published, nil
}

// Delete removes a metric. Queries referencing it refuse from their next
// plan on (UNKNOWN_FIELD); no cached result produced under it survives,
// because the plan hash covered the formula.
func (s *MetricService) Delete(ctx context.Context, actor user.SafeUser, id string, meta RequestMeta) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	current, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.record(ctx, actor, "metric.delete", current, meta, nil)
	if s.lineageRemove != nil {
		s.lineageRemove(ctx, current.ID)
	}
	return nil
}

// List returns every metric of a data source. Reading the registry is
// reading the catalog: every role that may run queries may read it.
func (s *MetricService) List(ctx context.Context, actor user.SafeUser, dataSourceID string) ([]metrics.Metric, error) {
	if err := requireDecide(authz.ResourceMetric, authz.ActionView, actor, authz.NotApplicable, "the data catalog is required"); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, dataSourceID)
}

// Loader is the query service's MetricsLoader: the published metrics of a
// data source, keyed by name. Only published ones are queryable.
func (s *MetricService) Loader(ctx context.Context, dataSourceID string) (map[string]querying.MetricDefinition, error) {
	published, err := s.repo.ListPublished(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	modelNames := map[string]string{}
	if semSvc := s.semSvc; semSvc != nil {
		if set, err := semSvc.LoadPublished(ctx, dataSourceID, 0); err == nil {
			for _, m := range set.Models {
				modelNames[m.ID] = m.Name
			}
		}
	}
	catalog := make(map[string]querying.MetricDefinition, len(published))
	for _, m := range published {
		def := querying.MetricDefinition{
			Name: m.Name, Formula: m.Formula,
			Model: modelNames[m.ModelID], Format: string(m.Format), Decimals: m.Decimals,
		}
		catalog[m.Name] = def
	}
	return catalog, nil
}

func (s *MetricService) syncLineage(ctx context.Context, m metrics.Metric, all []metrics.Metric) {
	if s.lineage == nil {
		return
	}
	refMetricIDs, refMeasureIDs, err := s.dependencies(ctx, m, all)
	if err != nil {
		s.log.Error("lineage metric sync skipped", "err", err, "metric_id", m.ID)
		return
	}
	s.lineage(ctx, m, refMetricIDs, refMeasureIDs)
}

// dependencies resolves the formula's references: other metrics by id, and
// the semantic measures it reads (by field id, so renames keep the edges).
func (s *MetricService) dependencies(ctx context.Context, m metrics.Metric, all []metrics.Metric) (refMetricIDs, refMeasureIDs []string, err error) {
	refs, err := m.FormulaIdentRefs()
	if err != nil {
		return nil, nil, err
	}
	published, pubErr := s.semSvc.LoadPublished(ctx, m.DataSourceID, 0)
	measureIDs := map[string]string{}
	if pubErr == nil {
		modelByID := map[string]string{}
		for _, model := range published.Models {
			modelByID[model.ID] = model.Name
		}
		for _, measure := range published.Measures {
			if name, ok := modelByID[measure.ModelID]; ok {
				measureIDs[name+"."+measure.Name] = measure.ID
			}
		}
	}
	modelName := ""
	if published != nil {
		modelName = modelByID2(published, m.ModelID)
	}
	for _, ref := range refs {
		matched := false
		for _, other := range all {
			if other.ID != m.ID && other.Name == ref {
				refMetricIDs = append(refMetricIDs, other.ID)
				matched = true
			}
		}
		if matched {
			continue
		}
		for _, key := range []string{ref, modelName + "." + ref} {
			if id, ok := measureIDs[key]; ok {
				refMeasureIDs = append(refMeasureIDs, id)
				break
			}
		}
	}
	return refMetricIDs, refMeasureIDs, nil
}

func modelByID2(published *PublishedSet, modelID string) string {
	for _, m := range published.Models {
		if m.ID == modelID {
			return m.Name
		}
	}
	return ""
}

func (s *MetricService) record(ctx context.Context, actor user.SafeUser, action string, m metrics.Metric, meta RequestMeta, extra []string) {
	metadata := map[string]any{
		"name": m.Name, "status": string(m.Status), "version": m.Version, "request_id": meta.RequestID,
	}
	if extra != nil {
		metadata["changed"] = extra
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: action, Entity: "metric", EntityID: m.ID,
		Metadata: metadata, IP: meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
}

func metricChanged(current, next metrics.Metric) bool {
	return current.Formula != next.Formula || current.Name != next.Name ||
		current.Format != next.Format || current.Decimals != next.Decimals ||
		current.LabelEn != next.LabelEn || current.LabelFa != next.LabelFa ||
		current.Description != next.Description || current.Unit != next.Unit
}
