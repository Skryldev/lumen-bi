package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	gosingleflight "golang.org/x/sync/singleflight"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// SecurityResolver resolves the row and column policies that apply to a
// principal on a data source. Governance wires it; nil means no policy exists.
type SecurityResolver func(ctx context.Context, actor user.SafeUser, dataSourceID string) (*querying.SecurityContext, error)

// MetricsLoader returns the published registry metrics a spec may reference.
// The metric registry wires it; nil means there are none.
type MetricsLoader func(ctx context.Context, dataSourceID string) (map[string]querying.MetricDefinition, error)

// RoleResolver returns a user's role by ID.
type RoleResolver func(ctx context.Context, userID string) (authz.Role, error)

// QueryService plans, compiles, caches and executes specs. Every path that
// touches customer data — run, validate, explain, export and public share
// links — goes through Plan, so authorization, the complexity budget and the
// principal's policies cannot be bypassed by choosing another endpoint.
type QueryService struct {
	semantic  *SemanticService
	settings  *SettingsService
	dsRepo    ports.DataSourceRepo
	secrets   ports.Secrets
	executor  ports.Executor
	cache     ports.Cache
	clock     ports.Clock
	logger    *slog.Logger
	audit     *AuditService
	exeLimits ports.ExecuteLimits
	cacheTTL  time.Duration
	flight    gosingleflight.Group

	security  SecurityResolver
	telemetry ports.Telemetry
	history   ports.QueryHistoryRepo
	// userEmailOf resolves an account's email for history rows; the JWT
	// claims carry only the subject and the role.
	userEmailOf func(ctx context.Context, userID string) (string, error)
	metrics     MetricsLoader
	roles       RoleResolver
}

// NewQueryService wires the service. cache and settings may be nil (no
// caching, default settings).
func NewQueryService(semantic *SemanticService, settings *SettingsService, dsRepo ports.DataSourceRepo, secrets ports.Secrets, executor ports.Executor, cache ports.Cache, clock ports.Clock, logger *slog.Logger, auditSvc *AuditService, cacheTTL time.Duration) *QueryService {
	if logger == nil {
		logger = slog.Default()
	}
	return &QueryService{
		semantic:  semantic,
		settings:  settings,
		dsRepo:    dsRepo,
		secrets:   secrets,
		executor:  executor,
		cache:     cache,
		clock:     clock,
		logger:    logger,
		audit:     auditSvc,
		exeLimits: ports.DefaultExecuteLimits(),
		cacheTTL:  cacheTTL,
	}
}

// WithSecurityResolver installs the governance policy resolver.
func (s *QueryService) WithSecurityResolver(r SecurityResolver) *QueryService {
	s.security = r
	return s
}

// WithHistory wires the structured query-history store; nil disables the
// history write (tests without a metadata DB).
func (s *QueryService) WithHistory(r ports.QueryHistoryRepo) *QueryService {
	s.history = r
	return s
}

// WithUserEmailResolver installs the lookup that gives a history row its
// user email (the access token does not carry it).
func (s *QueryService) WithUserEmailResolver(r func(ctx context.Context, userID string) (string, error)) *QueryService {
	s.userEmailOf = r
	return s
}

// WithTelemetry instruments query outcomes and durations; nil (the default)
// means not instrumented.
func (s *QueryService) WithTelemetry(t ports.Telemetry) *QueryService {
	s.telemetry = t
	return s
}

// WithMetricsLoader installs the metric registry loader.
func (s *QueryService) WithMetricsLoader(l MetricsLoader) *QueryService {
	s.metrics = l
	return s
}

// WithRoleResolver installs the lookup used for share-link queries.
func (s *QueryService) WithRoleResolver(r RoleResolver) *QueryService {
	s.roles = r
	return s
}

// QueryResult is the API-facing query response.
type QueryResult struct {
	Columns    []ports.Column `json:"columns"`
	Rows       [][]any        `json:"rows"`
	RowCount   int            `json:"row_count"`
	Truncated  bool           `json:"truncated"`
	DurationMS int64          `json:"duration_ms"`
	Cached     bool           `json:"cached"`
	CachedAt   *time.Time     `json:"cached_at,omitempty"`
}

// ExecutionError is a failure of the statement against the data source,
// carrying a user-safe message. It is the only failure of Run whose text
// reaches the client; every other one is internal and is reported as a
// generic error.
type ExecutionError struct{ Message string }

func (e *ExecutionError) Error() string { return e.Message }

// cacheEntry is what gets serialized into Redis.
type cacheEntry struct {
	ResultSet QueryResult `json:"result"`
	CachedAt  time.Time   `json:"cached_at"`
}

// Plan resolves a spec into a logical plan for the actor. It is the single
// gate in front of customer data: the principal is identified and authorized,
// the published semantic layer, the workspace settings, the actor's row and
// column policies and the registry metrics all feed the plan. Nothing outside
// this method compiles SQL.
func (s *QueryService) Plan(ctx context.Context, actor user.SafeUser, dataSourceID string, spec querying.Spec) (*querying.LogicalQueryPlan, error) {
	if err := s.requireExplore(actor); err != nil {
		return nil, err
	}
	published, err := s.semantic.LoadPublished(ctx, dataSourceID, 0)
	if err != nil {
		return nil, &querying.PlanError{Code: querying.CodeNotPublished,
			Message: "no published semantic model for this data source — publish one first"}
	}
	location, budget := time.UTC, querying.DefaultBudget()
	if s.settings != nil {
		eff, serr := s.settings.Effective(ctx)
		if serr != nil {
			return nil, serr
		}
		location, budget = eff.Location, eff.Budget
	}
	var security *querying.SecurityContext
	if s.security != nil {
		// A policy that cannot be resolved stops the query: falling back to
		// "no policy" would widen access.
		security, err = s.security(ctx, actor, dataSourceID)
		if err != nil {
			s.logger.Error("row and column policies could not be resolved", "err", err, "data_source_id", dataSourceID)
			return nil, fmt.Errorf("row and column policies could not be resolved: %w", err)
		}
	}
	catalog := map[string]querying.MetricDefinition{}
	if s.metrics != nil {
		catalog, err = s.metrics(ctx, dataSourceID)
		if err != nil {
			return nil, fmt.Errorf("metric registry could not be loaded: %w", err)
		}
	}
	return querying.Plan(querying.PlanInput{
		Spec:      spec,
		Principal: querying.Principal{ID: actor.ID, Role: string(actor.Role)},
		Semantic: querying.SemanticLayer{
			Version: published.Number, Models: published.Models,
			Dimensions: published.Dimensions, Measures: published.Measures, Joins: published.Joins,
		},
		AsOf:     s.clock.Now(),
		Location: location,
		Metrics:  catalog,
		Security: security,
		Budget:   budget,
	})
}

// Run plans, compiles, caches and executes a spec.
func (s *QueryService) Run(ctx context.Context, actor user.SafeUser, dataSourceID string, spec querying.Spec, meta RequestMeta) (*QueryResult, error) {
	plan, err := s.Plan(ctx, actor, dataSourceID, spec)
	if err != nil {
		s.auditQuery(ctx, actor, dataSourceID, spec, 0, 0, false, rejectStatus(err), "", meta)
		return nil, err
	}
	policies := policyVersionOf(plan)
	compiled, err := querying.Compile(plan)
	if err != nil {
		return nil, err
	}
	key, err := s.cacheKey(dataSourceID, plan)
	if err != nil {
		return nil, err
	}

	// Cache read (best-effort).
	if s.cache != nil {
		if raw, found := s.cache.Get(ctx, key); found {
			var entry cacheEntry
			if json.Unmarshal(raw, &entry) == nil {
				result := entry.ResultSet
				result.Cached = true
				cachedAt := entry.CachedAt
				result.CachedAt = &cachedAt
				s.auditQuery(ctx, actor, dataSourceID, spec, result.DurationMS, result.RowCount, true, "cache_hit", policies, meta)
				return &result, nil
			}
		}
	}

	// Single-flight: concurrent identical queries share one execution.
	flightKey := dataSourceID + ":" + key
	value, flightErr, _ := s.flight.Do(flightKey, func() (any, error) {
		cfg, cerr := s.decryptConfig(ctx, dataSourceID)
		if cerr != nil {
			return nil, cerr
		}
		rs, xerr := s.executor.Execute(ctx, cfg, compiled.SQL, compiled.Params, s.exeLimits)
		if xerr != nil {
			return nil, &ExecutionError{Message: xerr.Error()}
		}
		return rs, nil
	})
	if flightErr != nil {
		s.auditQuery(ctx, actor, dataSourceID, spec, 0, 0, false, "error: "+flightErr.Error(), policies, meta)
		return nil, flightErr
	}
	rs, ok := value.(ports.ResultSet)
	if !ok {
		return nil, fmt.Errorf("unexpected query result type")
	}

	result := &QueryResult{
		Columns:    rs.Columns,
		Rows:       rs.Rows,
		RowCount:   rs.RowCount,
		Truncated:  rs.Truncated,
		DurationMS: rs.DurationMS,
		Cached:     false,
	}

	// Period comparison (SEM-13): the sibling plan runs over the shifted
	// bounds and the answers merge — "<measure> previous" and "<measure> Δ%"
	// columns appear after the measures. The comparison is additive: if it
	// fails, the main answer stands and the failure is logged.
	if plan.Comparison != nil {
		if cq := plan.ComparisonQuery(); cq != nil {
			if compiled, cerr := querying.Compile(cq); cerr == nil {
				if key2, kerr := s.cacheKey(dataSourceID, cq); kerr == nil {
					previous, ferr, _ := s.flight.Do(dataSourceID+":"+key2, func() (any, error) {
						cfg, derr := s.decryptConfig(ctx, dataSourceID)
						if derr != nil {
							return nil, derr
						}
						return s.executor.Execute(ctx, cfg, compiled.SQL, compiled.Params, s.exeLimits)
					})
					if ferr != nil {
						s.logger.Warn("the comparison query failed; the main answer stands", "err", ferr, "comparison", string(plan.Comparison.Type))
					} else if prev, ok := previous.(ports.ResultSet); ok {
						s.logger.Info("DBG comparison executed", "rows", prev.RowCount, "truncated", prev.Truncated)
						mergeComparison(result, &QueryResult{Columns: prev.Columns, Rows: prev.Rows}, dimensionLabelsOf(plan), measureLabelsOf(plan))
						_ = previous
						// The sibling answer is cached under its own key: a
						// query that compares the same period reuses it.
						if !prev.Truncated {
							if raw, merr := json.Marshal(cacheEntry{ResultSet: QueryResult{Columns: prev.Columns, Rows: prev.Rows, RowCount: prev.RowCount, DurationMS: prev.DurationMS}, CachedAt: s.clock.Now()}); merr == nil {
								s.cache.Set(ctx, key2, raw, s.cacheTTL)
							}
						}
					}
				}
			}
		}
	}

	// Cache write (best-effort; truncated results are not cached — a shorter
	// window would serve truncated data under the same key).
	if s.cache != nil && !rs.Truncated {
		entry := cacheEntry{ResultSet: *result, CachedAt: s.clock.Now()}
		if raw, merr := json.Marshal(entry); merr == nil {
			s.cache.Set(ctx, key, raw, s.cacheTTL)
		}
	}

	s.auditQuery(ctx, actor, dataSourceID, spec, result.DurationMS, result.RowCount, false, "ok", policies, meta)
	return result, nil
}

// RunShared runs a public share-link query as the dashboard's owner. A link
// exposes exactly what its owner may see: the owner's policies are applied
// and the audit trail names the owner and the link.
func (s *QueryService) RunShared(ctx context.Context, ownerID, shareLinkID, dataSourceID string, spec querying.Spec, meta RequestMeta) (*QueryResult, error) {
	if s.roles == nil {
		return nil, fmt.Errorf("share-link queries are not wired")
	}
	role, err := s.roles(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	meta.ShareLinkID = shareLinkID
	return s.Run(ctx, user.SafeUser{ID: ownerID, Role: role}, dataSourceID, spec, meta)
}

// policyVersionOf names the policies a plan was built under, or "".
func policyVersionOf(plan *querying.LogicalQueryPlan) string {
	if plan.Security == nil && plan.Restrictions == nil {
		return ""
	}
	if plan.Security != nil {
		return plan.Security.PolicyVersion
	}
	return plan.Restrictions.PolicyVersion
}

// rejectStatus is the audit status of a query that never executed.
// metricStatusClass collapses an audit status into one bounded label value.
// Free-form error text must never become a metric label: the classes are
// ok, cache_hit, rejected (plan-code suffixed, a closed enum) and error.
func metricStatusClass(status string) string {
	switch {
	case status == "ok" || status == "cache_hit":
		return status
	case strings.HasPrefix(status, "rejected:"):
		// The audit text is "rejected: <code>"; the bounded label form is
		// canonical, without the space.
		return "rejected:" + strings.TrimSpace(strings.TrimPrefix(status, "rejected:"))
	default:
		return "error"
	}
}

func rejectStatus(err error) string {
	if code, ok := querying.AsPlanCode(err); ok {
		return "rejected: " + string(code)
	}
	return "error"
}

// SpecValidation is the non-executing spec check result.
type SpecValidation struct {
	OK       bool                   `json:"ok"`
	Columns  []ports.Column         `json:"columns"`
	Warnings []string               `json:"warnings"`
	Code     string                 `json:"code,omitempty"`
	Message  string                 `json:"message,omitempty"`
	Details  []querying.ErrorDetail `json:"details,omitempty"`
}

// ValidateSpec checks a spec against the published layer without running it.
func (s *QueryService) ValidateSpec(ctx context.Context, actor user.SafeUser, dataSourceID string, spec querying.Spec) (*SpecValidation, error) {
	plan, err := s.Plan(ctx, actor, dataSourceID, spec)
	if err != nil {
		var pe *querying.PlanError
		if errors.As(err, &pe) {
			return &SpecValidation{OK: false, Columns: []ports.Column{}, Warnings: []string{pe.Message}, Code: string(pe.Code), Message: pe.Message, Details: pe.Details}, nil
		}
		return nil, err
	}
	// Output columns in output order, with their semantic types.
	cols := make([]ports.Column, 0, len(plan.Dimensions)+len(plan.Measures))
	for _, d := range plan.Dimensions {
		typ := string(d.Field.Type)
		if d.Grain != "" {
			typ = "time"
		}
		cols = append(cols, ports.Column{Name: d.Label, Type: typ})
	}
	for _, m := range plan.Measures {
		cols = append(cols, ports.Column{Name: m.Label, Type: "numeric"})
	}
	warnings := []string{}
	for _, d := range plan.Diagnostics {
		if d.Severity == "warning" {
			warnings = append(warnings, d.Message)
		}
	}
	return &SpecValidation{OK: true, Columns: cols, Warnings: warnings}, nil
}

// QueryExplanation is the planner's account of one query: the logical plan,
// the SQL it compiles to (placeholders only, never values) and, on request,
// the database's cost estimate. Policy predicates appear with their field
// and operator; their values are never shown.
type QueryExplanation struct {
	SemanticVersion int                         `json:"semantic_version"`
	BaseModel       string                      `json:"base_model"`
	Table           string                      `json:"table"`
	Joins           []querying.JoinStep         `json:"joins"`
	Dimensions      []querying.DimensionNode    `json:"dimensions"`
	Measures        []querying.MeasureNode      `json:"measures"`
	Filters         []querying.FilterNode       `json:"filters"`
	Policy          *querying.SecurityPredicate `json:"policy,omitempty"`
	Restrictions    *querying.ColumnRestriction `json:"restrictions,omitempty"`
	Sort            []querying.SortNode         `json:"sort"`
	Limit           int                         `json:"limit"`
	Complexity      querying.Complexity         `json:"complexity"`
	Diagnostics     []querying.Diagnostic       `json:"diagnostics"`
	SQL             string                      `json:"sql"`
	ParamCount      int                         `json:"param_count"`
	PlanHash        string                      `json:"plan_hash"`
	// Comparison is the second execution a period comparison runs, with its
	// shifted bounds; nil when the spec does not compare.
	Comparison *querying.ComparisonPlan `json:"comparison,omitempty"`
	Estimate   *ports.ExplainResult     `json:"estimate,omitempty"`
}

// Explain plans a spec and returns the plan with its compiled SQL. With
// estimate, it also asks the data source what the statement would cost; the
// statement is never executed either way.
func (s *QueryService) Explain(ctx context.Context, actor user.SafeUser, dataSourceID string, spec querying.Spec, estimate bool, meta RequestMeta) (*QueryExplanation, error) {
	plan, err := s.Plan(ctx, actor, dataSourceID, spec)
	if err != nil {
		s.auditQuery(ctx, actor, dataSourceID, spec, 0, 0, false, rejectStatus(err), "", meta)
		return nil, err
	}
	compiled, err := querying.Compile(plan)
	if err != nil {
		return nil, err
	}
	hash, err := plan.Hash()
	if err != nil {
		return nil, err
	}
	out := &QueryExplanation{
		SemanticVersion: plan.SemanticVersion, BaseModel: plan.BaseModel, Table: plan.Scan.Table,
		Joins: plan.Joins, Dimensions: plan.Dimensions, Measures: plan.Measures,
		Sort: plan.Sort, Limit: plan.Limit, Complexity: plan.Complexity, Diagnostics: plan.Diagnostics,
		SQL: compiled.SQL, ParamCount: len(compiled.Params), PlanHash: hash,
		Comparison: plan.Comparison,
	}
	if plan.Scan.Schema != "" {
		out.Table = plan.Scan.Schema + "." + plan.Scan.Table
	}
	// The client's own filters are shown as planned. Policy predicates are
	// shown without their values.
	out.Filters = append([]querying.FilterNode{}, plan.Filters...)
	for i := range out.Filters {
		out.Filters[i].TimeOp = ""
	}
	if plan.Security != nil {
		policy := *plan.Security
		policy.Predicates = append([]querying.FilterNode{}, plan.Security.Predicates...)
		for i := range policy.Predicates {
			policy.Predicates[i].Values = nil
			policy.Predicates[i].TimeOp = ""
		}
		out.Policy = &policy
	}
	out.Restrictions = plan.Restrictions
	if estimate {
		cfg, cerr := s.decryptConfig(ctx, dataSourceID)
		if cerr != nil {
			return nil, cerr
		}
		estimate, eerr := s.executor.Explain(ctx, cfg, compiled.SQL, compiled.Params, s.exeLimits)
		if eerr != nil {
			s.auditQuery(ctx, actor, dataSourceID, spec, 0, 0, false, "explain_error: "+eerr.Error(), policyVersionOf(plan), meta)
			return nil, &ExecutionError{Message: eerr.Error()}
		}
		out.Estimate = &estimate
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "query.explain", Entity: audit.EntityQuery, EntityID: dataSourceID,
		Metadata: map[string]any{"plan_hash": hash, "estimate": estimate, "request_id": meta.RequestID, "share_link_id": meta.ShareLinkID, "policy_version": policyVersionOf(plan)},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return out, nil
}

func (s *QueryService) requireExplore(actor user.SafeUser) error {
	return requireDecide(authz.ResourceQuery, authz.ActionRun, actor, authz.NotApplicable, "explore capability required")
}

func (s *QueryService) decryptConfig(ctx context.Context, dataSourceID string) (ports.DBConfig, error) {
	_, sealed, err := s.dsRepo.GetByID(ctx, dataSourceID)
	if err != nil {
		return ports.DBConfig{}, err
	}
	// Same AAD + encoding scheme as DataSourceService.sealConfig.
	rawBytes, derr := base64.StdEncoding.DecodeString(sealed)
	if derr != nil {
		return ports.DBConfig{}, fmt.Errorf("credential decryption failed: %w", derr)
	}
	raw, err := s.secrets.Open(ctx, rawBytes, "datasource:"+dataSourceID)
	if err != nil {
		return ports.DBConfig{}, fmt.Errorf("credential decryption failed (wrong master key?): %w", err)
	}
	var cfg struct {
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Database string `json:"database"`
		User     string `json:"user"`
		Password string `json:"password"`
		SSLMode  string `json:"ssl_mode"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return ports.DBConfig{}, err
	}
	return ports.DBConfig{
		Host: cfg.Host, Port: cfg.Port, Database: cfg.Database,
		User: cfg.User, Password: cfg.Password, SSLMode: cfg.SSLMode,
	}, nil
}

// cacheKey = sha256(data source | plan hash) per spec §9.
//
// The plan hash covers the normalized spec, the semantic version, the plan
// format, the resolved time bounds and the principal's row and column
// policies with their version. Two requests share an entry only when they
// must return the same rows under the same policy.
func (s *QueryService) cacheKey(dataSourceID string, plan *querying.LogicalQueryPlan) (string, error) {
	h, err := plan.Hash()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(dataSourceID + "|" + h))
	return hex.EncodeToString(sum[:]), nil
}

// auditQuery records every executed, cached or rejected query per spec §5.8.
//
// policyVersion is the version of the row and column policies the plan was
// built under; it is empty when none applied.
func (s *QueryService) auditQuery(ctx context.Context, actor user.SafeUser, dataSourceID string, spec querying.Spec, durationMS int64, rows int, cached bool, status, policyVersion string, meta RequestMeta) {
	if s.telemetry != nil {
		class := metricStatusClass(status)
		s.telemetry.Inc("query_executions_total", "status", class)
		if durationMS > 0 {
			s.telemetry.Observe("query_duration_seconds", float64(durationMS)/1000, "status", class)
		}
	}
	specJSON, _ := json.Marshal(spec)
	sum := sha256.Sum256(specJSON)
	metadata := map[string]any{
		"spec_hash":   hex.EncodeToString(sum[:16]),
		"duration_ms": durationMS,
		"rows":        rows,
		"cached":      cached,
		"status":      status,
		"request_id":  meta.RequestID,
	}
	if meta.ShareLinkID != "" {
		metadata["share_link_id"] = meta.ShareLinkID
	}
	if policyVersion != "" {
		metadata["policy_version"] = policyVersion
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "query.run", Entity: audit.EntityQuery, EntityID: dataSourceID,
		Metadata: metadata,
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	s.recordHistory(ctx, actor, dataSourceID, spec, durationMS, rows, cached, status, metadata["spec_hash"].(string))
}

// recordHistory writes the structured history row (V2 §10.9). Best-effort
// like the audit write: a history failure is logged, never surfaced to the
// query. The row carries display metadata only — the spec hash, never
// filter values or credentials.
func (s *QueryService) recordHistory(ctx context.Context, actor user.SafeUser, dataSourceID string, spec querying.Spec, durationMS int64, rows int, cached bool, status, specHash string) {
	if s.history == nil {
		return
	}
	name := dataSourceID
	if ds, _, err := s.dsRepo.GetByID(ctx, dataSourceID); err == nil {
		name = ds.Name
	}
	email := actor.Email
	if email == "" && s.userEmailOf != nil {
		if resolved, err := s.userEmailOf(ctx, actor.ID); err == nil {
			email = resolved
		}
	}
	entry := ports.QueryHistoryEntry{
		UserID:         actor.ID,
		UserEmail:      email,
		DataSourceID:   dataSourceID,
		DataSourceName: name,
		ModelName:      spec.Model,
		SpecHash:       specHash,
		Status:         metricStatusClass(status),
		DurationMS:     durationMS,
		Rows:           rows,
		Cached:         cached,
		CreatedAt:      s.clock.Now(),
	}
	if err := s.history.Insert(ctx, entry); err != nil {
		s.logger.Error("query history write failed", "err", err, "model", spec.Model)
	}
}

// dimensionLabelsOf and measureLabelsOf split a plan's outputs: the
// dimensions come first, the measures last, in output order.
func dimensionLabelsOf(plan *querying.LogicalQueryPlan) []string {
	out := make([]string, 0, len(plan.Dimensions))
	for _, d := range plan.Dimensions {
		out = append(out, d.Label)
	}
	return out
}

func measureLabelsOf(plan *querying.LogicalQueryPlan) []string {
	out := make([]string, 0, len(plan.Measures))
	for _, m := range plan.Measures {
		out = append(out, m.Label)
	}
	return out
}

// mergeComparison annotates the main rows with the comparison period:
// after the measures, each measure gains a "<label> previous" column and a
// "<label> Δ%" column (percent change, one decimal; null when the previous
// value is zero or not numeric). Rows are matched on their dimension
// values; rows the comparison period has and the main one does not are not
// added — the comparison annotates the main answer, it does not grow it.
func mergeComparison(result *QueryResult, previous *QueryResult, dimensionLabels, measureLabels []string) {
	if len(measureLabels) == 0 || len(previous.Rows) == 0 {
		return
	}
	dimCount := len(dimensionLabels)
	key := func(row []any) string {
		parts := make([]string, dimCount)
		for i := 0; i < dimCount && i < len(row); i++ {
			parts[i] = fmt.Sprint(row[i])
		}
		return strings.Join(parts, "\x00")
	}
	previousByKey := make(map[string][]any, len(previous.Rows))
	for _, row := range previous.Rows {
		if len(row) >= dimCount+len(measureLabels) {
			previousByKey[key(row)] = row[dimCount : dimCount+len(measureLabels)]
		}
	}
	columns := make([]ports.Column, 0, dimCount+len(measureLabels)*3)
	columns = append(columns, result.Columns[:dimCount]...)
	for _, name := range measureLabels {
		columns = append(columns,
			ports.Column{Name: name, Type: "numeric"},
			ports.Column{Name: name + " previous", Type: "numeric"},
			ports.Column{Name: name + " Δ%", Type: "numeric"},
		)
	}
	rows := make([][]any, 0, len(result.Rows))
	for _, row := range result.Rows {
		if len(row) < dimCount+len(measureLabels) {
			continue
		}
		current := row[dimCount : dimCount+len(measureLabels)]
		merged := append(append([]any{}, row[:dimCount]...), current...)
		prev := previousByKey[key(row)]
		for i := range measureLabels {
			var prevValue any
			if i < len(prev) {
				prevValue = prev[i]
			}
			merged = append(merged, prevValue, deltaPercent(current[i], prevValue))
		}
		rows = append(rows, merged)
	}
	result.Columns = columns
	result.Rows = rows
	result.RowCount = len(rows)
}

// deltaPercent renders the percent change from previous to current, one
// decimal; nil when either side is missing or not numeric, or previous is 0.
func deltaPercent(current, previous any) any {
	cur, ok := toFloat(current)
	if !ok {
		return nil
	}
	prev, ok := toFloat(previous)
	if !ok || prev == 0 {
		return nil
	}
	return math.Round(((cur-prev)/prev)*1000) / 10
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int64:
		return float64(t), true
	case int:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	}
	return 0, false
}

// InvalidateAll clears cached query results after semantic publishes or
// data-source edits. Full-prefix invalidation: simple and always correct.
func (s *QueryService) InvalidateAll(ctx context.Context) {
	if s.cache != nil {
		s.cache.DeletePrefix(ctx, "")
	}
}
