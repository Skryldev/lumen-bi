package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/governance"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// GovernanceService administers the row and column policies of every data
// source and resolves them for each query (ADR-0010). It is the only
// SecurityResolver of the query service: nothing but a stored, validated
// policy ever reaches the planner, on any path.
//
// Policies are read on every query and never cached. A cached policy set
// would delay a new restriction by the cache's age, and widening access for
// a few seconds is not a trade worth making for one indexed read.
type GovernanceService struct {
	repo     ports.GovernanceRepo
	data     ports.DataSourceRepo
	semantic *SemanticService
	settings *SettingsService
	users    ports.UserRepo
	audit    *AuditService
	clock    ports.Clock
	logger   *slog.Logger
}

// NewGovernanceService wires the service. settings may be nil (UTC).
func NewGovernanceService(repo ports.GovernanceRepo, data ports.DataSourceRepo, semantic *SemanticService, settings *SettingsService, users ports.UserRepo, auditSvc *AuditService, clock ports.Clock, logger *slog.Logger) *GovernanceService {
	if logger == nil {
		logger = slog.Default()
	}
	return &GovernanceService{repo: repo, data: data, semantic: semantic, settings: settings, users: users, audit: auditSvc, clock: clock, logger: logger}
}

func (s *GovernanceService) requireAdmin(actor user.SafeUser) error {
	return requireDecide(authz.ResourceDataSource, authz.ActionManage, actor, authz.NotApplicable, "admin role required")
}

// PolicySet is a data source's policies with what its published layer says
// about each one.
type PolicySet struct {
	DataSourceID    string            `json:"data_source_id"`
	SemanticVersion int               `json:"semantic_version"`
	Policies        []governance.View `json:"policies"`
}

// List returns every policy of a data source, each checked against the
// published layer — disabled ones too, so a problem is visible before a
// policy is switched back on.
func (s *GovernanceService) List(ctx context.Context, actor user.SafeUser, dataSourceID string) (*PolicySet, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	if err := s.requireDataSource(ctx, dataSourceID); err != nil {
		return nil, err
	}
	policies, err := s.repo.List(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	layer, version, err := s.layerOf(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	now, loc := s.now()
	set := &PolicySet{DataSourceID: dataSourceID, SemanticVersion: version, Policies: []governance.View{}}
	if policies != nil {
		set.Policies = governance.Inspect(policies, layer, now, loc)
	}
	return set, nil
}

// Create stores a policy after proving the planner can apply it to the
// published layer. An inapplicable rule is refused and nothing is stored.
func (s *GovernanceService) Create(ctx context.Context, actor user.SafeUser, dataSourceID string, in governance.Policy, enabled *bool, meta RequestMeta) (*governance.View, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	p := governance.Policy{
		DataSourceID: dataSourceID, Name: in.Name, Kind: in.Kind, Role: in.Role, UserID: in.UserID,
		Field: in.Field, Op: in.Op, Value: in.Value, Hidden: in.Hidden,
		Enabled: enabled == nil || *enabled, CreatedBy: actor.ID,
	}.Normalize()
	// The data source is checked first: an unknown one is a 404 whatever the
	// body says.
	if err := s.requireDataSource(ctx, dataSourceID); err != nil {
		return nil, err
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	layer, _, err := s.publishedLayer(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	now, loc := s.now()
	if err := governance.Check(p, *layer, now, loc); err != nil {
		return nil, err
	}
	stored, err := s.repo.Create(ctx, p)
	if err != nil {
		return nil, err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "policy.create", Entity: audit.EntityPolicy, EntityID: stored.ID,
		Metadata: policyMetadata(stored, meta, nil),
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return &governance.View{Policy: stored, Status: governance.StatusOk}, nil
}

// Update changes a policy. A changed rule is checked exactly as on creation,
// so a policy can never be edited into something the planner would refuse.
func (s *GovernanceService) Update(ctx context.Context, actor user.SafeUser, id string, patch governance.Patch, meta RequestMeta) (*governance.View, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	current, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	next := current.Apply(patch).Normalize()
	if err := next.Validate(); err != nil {
		return nil, err
	}
	// A disabled policy applies to nobody, so switching one off is always
	// allowed — that is the remedy for a policy a publish has broken. A
	// policy that is enabled, or whose rule changed while enabled, must
	// still be applicable.
	if next.Enabled && (!sameRule(current, next) || !current.Enabled) {
		layer, _, err := s.publishedLayer(ctx, current.DataSourceID)
		if err != nil {
			return nil, err
		}
		now, loc := s.now()
		if err := governance.Check(next, *layer, now, loc); err != nil {
			return nil, err
		}
	}
	stored, err := s.repo.Update(ctx, id, patchOf(current, next))
	if err != nil {
		return nil, err
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "policy.update", Entity: audit.EntityPolicy, EntityID: stored.ID,
		Metadata: policyMetadata(stored, meta, changed(current, stored)),
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	// The status is read back rather than assumed: a rename leaves a policy
	// exactly as broken as it was.
	layer, _, err := s.layerOf(ctx, current.DataSourceID)
	if err != nil {
		return nil, err
	}
	now, loc := s.now()
	return &(governance.Inspect([]governance.Policy{stored}, layer, now, loc)[0]), nil
}

// Delete removes a policy. Its principals are unrestricted from their next
// query on; no cached result produced under it is ever served again.
func (s *GovernanceService) Delete(ctx context.Context, actor user.SafeUser, id string, meta RequestMeta) error {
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
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "policy.delete", Entity: audit.EntityPolicy, EntityID: id,
		Metadata: policyMetadata(current, meta, nil),
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return nil
}

// Effective resolves a data source's policies for one user exactly as a
// query would: the answer to "what does this user see?" without being that
// user.
func (s *GovernanceService) Effective(ctx context.Context, actor user.SafeUser, dataSourceID, userID string) (*governance.Effective, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	if err := s.requireDataSource(ctx, dataSourceID); err != nil {
		return nil, err
	}
	target, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	policies, err := s.repo.List(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	principal := governance.Principal{ID: target.ID, Role: target.Role}
	out := &governance.Effective{
		UserID: target.ID, Role: string(target.Role), DataSourceID: dataSourceID,
		Rows: []querying.RowRule{}, Hidden: []string{}, Policies: []string{},
	}
	for _, p := range policies {
		if p.AppliesTo(principal) {
			out.Policies = append(out.Policies, p.Name)
		}
	}
	if sec := governance.Resolve(policies, principal); sec != nil {
		out.PolicyVersion = sec.PolicyVersion
		// An empty list is an empty list, never null: the client renders it.
		if sec.Rows != nil {
			out.Rows = sec.Rows
		}
		if sec.Hidden != nil {
			out.Hidden = sec.Hidden
		}
	}
	return out, nil
}

// Resolve is the query service's security resolver. An administrator is
// never restricted and costs no query; everyone else gets the context built
// from the policies that apply to them. A failure to read the policies is
// returned, never swallowed: the query service then refuses the query rather
// than plan it without policies.
func (s *GovernanceService) Resolve(ctx context.Context, actor user.SafeUser, dataSourceID string) (*querying.SecurityContext, error) {
	if actor.Role == authz.RoleAdmin {
		return nil, nil
	}
	policies, err := s.repo.List(ctx, dataSourceID)
	if err != nil {
		return nil, fmt.Errorf("policies of data source %s could not be read: %w", dataSourceID, err)
	}
	return governance.Resolve(policies, governance.Principal{ID: actor.ID, Role: actor.Role}), nil
}

// CheckLayer reports the enabled policies a published layer leaves
// inapplicable. The semantic service calls it after every publish, so an
// administrator learns at the moment of the change — not from a user's
// error — that a policy needs attention.
func (s *GovernanceService) CheckLayer(ctx context.Context, actor user.SafeUser, dataSourceID string, layer querying.SemanticLayer, meta RequestMeta) ([]governance.View, error) {
	policies, err := s.repo.List(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	now, loc := s.now()
	broken := governance.Broken(governance.Inspect(policies, &layer, now, loc))
	if len(broken) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(broken))
	for _, v := range broken {
		names = append(names, v.Name)
	}
	s.logger.Warn("published semantic layer leaves policies inapplicable", "data_source_id", dataSourceID, "version", layer.Version, "policies", names)
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "policy.broken", Entity: audit.EntityPolicy, EntityID: dataSourceID,
		Metadata: map[string]any{"data_source_id": dataSourceID, "semantic_version": layer.Version, "policies": names, "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return broken, nil
}

// ---- helpers -----------------------------------------------------------------

func (s *GovernanceService) now() (time.Time, *time.Location) {
	if s.settings == nil {
		return s.clock.Now(), time.UTC
	}
	eff, err := s.settings.Effective(context.Background())
	if err != nil || eff.Location == nil {
		return s.clock.Now(), time.UTC
	}
	return s.clock.Now(), eff.Location
}

func (s *GovernanceService) requireDataSource(ctx context.Context, id string) error {
	if _, _, err := s.data.GetByID(ctx, id); err != nil {
		return err
	}
	return nil
}

// layerOf returns the published layer as the planner sees it, or nil and a
// zero version when nothing is published.
func (s *GovernanceService) layerOf(ctx context.Context, dataSourceID string) (*querying.SemanticLayer, int, error) {
	published, err := s.semantic.LoadPublished(ctx, dataSourceID, 0)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	layer := querying.SemanticLayer{
		Version: published.Number, Models: published.Models,
		Dimensions: published.Dimensions, Measures: published.Measures, Joins: published.Joins,
	}
	return &layer, published.Number, nil
}

// publishedLayer is layerOf for a write: a policy can only be defined
// against something published, because that is what it is checked against.
func (s *GovernanceService) publishedLayer(ctx context.Context, dataSourceID string) (*querying.SemanticLayer, int, error) {
	layer, version, err := s.layerOf(ctx, dataSourceID)
	if err != nil {
		return nil, 0, err
	}
	if layer == nil {
		return nil, 0, fmt.Errorf("%w: publish a semantic layer before defining policies for this data source", ErrValidation)
	}
	return layer, version, nil
}

// patchOf expresses the difference between two versions of a policy.
func patchOf(current, next governance.Policy) governance.Patch {
	patch := governance.Patch{}
	if current.Name != next.Name {
		patch.Name = &next.Name
	}
	if current.Role != next.Role {
		patch.Role = &next.Role
	}
	if current.UserID != next.UserID {
		patch.UserID = &next.UserID
	}
	if current.Field != next.Field {
		patch.Field = &next.Field
	}
	if current.Op != next.Op {
		patch.Op = &next.Op
	}
	if fmt.Sprint(current.Value) != fmt.Sprint(next.Value) {
		patch.Value = &next.Value
	}
	if fmt.Sprint(current.Hidden) != fmt.Sprint(next.Hidden) {
		patch.Hidden = &next.Hidden
	}
	if current.Enabled != next.Enabled {
		patch.Enabled = &next.Enabled
	}
	return patch
}

// sameRule reports whether two versions of a policy carry the same rule.
func sameRule(a, b governance.Policy) bool {
	return a.Field == b.Field && a.Op == b.Op && fmt.Sprint(a.Value) == fmt.Sprint(b.Value) &&
		fmt.Sprint(a.Hidden) == fmt.Sprint(b.Hidden)
}

// changed names the fields an update touched, for the audit trail.
func changed(current, next governance.Policy) []string {
	var out []string
	if current.Name != next.Name {
		out = append(out, "name")
	}
	if current.Role != next.Role || current.UserID != next.UserID {
		out = append(out, "applies_to")
	}
	if current.Field != next.Field || current.Op != next.Op || fmt.Sprint(current.Value) != fmt.Sprint(next.Value) {
		out = append(out, "rule")
	}
	if fmt.Sprint(current.Hidden) != fmt.Sprint(next.Hidden) {
		out = append(out, "hidden")
	}
	if current.Enabled != next.Enabled {
		out = append(out, "enabled")
	}
	return out
}

// policyMetadata describes a policy for the audit trail: whom it applies to
// and what it does, never more than an administrator already sees.
func policyMetadata(p governance.Policy, meta RequestMeta, changes []string) map[string]any {
	m := map[string]any{
		"data_source_id": p.DataSourceID, "kind": string(p.Kind), "name": p.Name,
		"enabled": p.Enabled, "request_id": meta.RequestID,
	}
	if p.Role != "" {
		m["role"] = p.Role
	}
	if p.UserID != "" {
		m["user_id"] = p.UserID
	}
	if p.Kind == governance.KindRow {
		m["field"], m["op"] = p.Field, p.Op
	}
	if len(p.Hidden) > 0 {
		m["hidden"] = p.Hidden
	}
	if changes != nil {
		m["changed"] = changes
	}
	return m
}
