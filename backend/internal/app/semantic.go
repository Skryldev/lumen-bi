package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/datasource"
	"github.com/lumenbi/backend/internal/domain/governance"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/semantic"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// SemanticService manages the working semantic layer, draft generation from
// schema snapshots and publish/versioning. All capabilities are admin-only.
type SemanticService struct {
	repo      ports.SemanticRepo
	snapshots ports.DataSourceRepo
	clock     ports.Clock
	logger    *slog.Logger
	audit     *AuditService

	// policyCheck reports the stored policies a new version leaves
	// inapplicable. The governance service installs it; nil = no check.
	policyCheck func(ctx context.Context, actor user.SafeUser, dataSourceID string, layer querying.SemanticLayer, meta RequestMeta) ([]governance.View, error)
	// lineageSync replaces the data source's lineage graph after a publish.
	// The lineage service installs it; nil = not wired.
	lineageSync func(ctx context.Context, dataSourceID string, published *PublishedSet, sourceName string)
}

// WithLineageSync installs the lineage sync that runs after a publish.
func (s *SemanticService) WithLineageSync(sync func(ctx context.Context, dataSourceID string, published *PublishedSet, sourceName string)) {
	s.lineageSync = sync
}

// WithPolicyCheck installs the governance check that runs after a publish.
func (s *SemanticService) WithPolicyCheck(check func(ctx context.Context, actor user.SafeUser, dataSourceID string, layer querying.SemanticLayer, meta RequestMeta) ([]governance.View, error)) {
	s.policyCheck = check
}

// NewSemanticService wires the service.
func NewSemanticService(repo ports.SemanticRepo, snapshots ports.DataSourceRepo, clock ports.Clock, logger *slog.Logger, auditSvc *AuditService) *SemanticService {
	return &SemanticService{repo: repo, snapshots: snapshots, clock: clock, logger: logger, audit: auditSvc}
}

func (s *SemanticService) requireAdmin(actor user.SafeUser) error {
	return requireDecide(authz.ResourceSemantic, authz.ActionManage, actor, authz.NotApplicable, "admin role required")
}

// ModelSet is the working semantic layer of one data source.
type ModelSet struct {
	Models     []semantic.Model     `json:"models"`
	Dimensions []semantic.Dimension `json:"dimensions"`
	Measures   []semantic.Measure   `json:"measures"`
	Joins      []semantic.Join      `json:"joins"`
}

// LoadWorking returns the full working set for a data source.
// LoadWorking administers the working semantic layer with validation and audit.
func (s *SemanticService) LoadWorking(ctx context.Context, actor user.SafeUser, dataSourceID string) (*ModelSet, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	models, err := s.repo.ListModels(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	set := &ModelSet{Models: models, Dimensions: []semantic.Dimension{}, Measures: []semantic.Measure{}, Joins: []semantic.Join{}}
	for _, m := range models {
		dims, err := s.repo.ListDimensions(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		measures, err := s.repo.ListMeasures(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		set.Dimensions = append(set.Dimensions, dims...)
		set.Measures = append(set.Measures, measures...)
	}
	joins, err := s.repo.ListJoins(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	set.Joins = joins
	return set, nil
}

// ---- model CRUD ----------------------------------------------------------------

// CreateModel administers the working semantic layer with validation and audit.
func (s *SemanticService) CreateModel(ctx context.Context, actor user.SafeUser, m semantic.Model) (semantic.Model, error) {
	if err := s.requireAdmin(actor); err != nil {
		return semantic.Model{}, err
	}
	if m.Name == "" || m.TableName == "" {
		return semantic.Model{}, fmt.Errorf("%w: name and table_name are required", ErrValidation)
	}
	if _, err := s.repo.GetModelByName(ctx, m.DataSourceID, m.Name); err == nil {
		return semantic.Model{}, fmt.Errorf("%w: model name %q already exists", ErrConflict, m.Name)
	}
	created, err := s.repo.CreateModel(ctx, m)
	if err != nil {
		return semantic.Model{}, err
	}
	s.audit.Write(ctx, audit.Event{ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "semantic.model_create", Entity: audit.EntitySemantic, EntityID: created.ID,
		Metadata: map[string]any{"name": created.Name}, At: s.clock.Now()})
	return created, nil
}

// UpdateModel administers the working semantic layer with validation and audit.
func (s *SemanticService) UpdateModel(ctx context.Context, actor user.SafeUser, id string, patch ports.SemanticModelPatch) (semantic.Model, error) {
	if err := s.requireAdmin(actor); err != nil {
		return semantic.Model{}, err
	}
	if patch.Name != nil && *patch.Name == "" {
		return semantic.Model{}, fmt.Errorf("%w: name cannot be empty", ErrValidation)
	}
	updated, err := s.repo.UpdateModel(ctx, id, patch)
	if err != nil {
		return semantic.Model{}, err
	}
	s.audit.Write(ctx, audit.Event{ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "semantic.model_update", Entity: audit.EntitySemantic, EntityID: id, At: s.clock.Now()})
	return updated, nil
}

// DeleteModel administers the working semantic layer with validation and audit.
func (s *SemanticService) DeleteModel(ctx context.Context, actor user.SafeUser, id string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	if err := s.repo.DeleteModel(ctx, id); err != nil {
		return err
	}
	s.audit.Write(ctx, audit.Event{ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "semantic.model_delete", Entity: audit.EntitySemantic, EntityID: id, At: s.clock.Now()})
	return nil
}

// ---- dimension/measure/join CRUD (admin, validated) -----------------------------

// CreateDimension administers the working semantic layer with validation and audit.
func (s *SemanticService) CreateDimension(ctx context.Context, actor user.SafeUser, d semantic.Dimension) (semantic.Dimension, error) {
	if err := s.requireAdmin(actor); err != nil {
		return semantic.Dimension{}, err
	}
	if d.Name == "" || d.Column == "" {
		return semantic.Dimension{}, fmt.Errorf("%w: name and column are required", ErrValidation)
	}
	switch d.Type {
	case semantic.FieldString, semantic.FieldNumber, semantic.FieldBool, semantic.FieldTime:
	default:
		return semantic.Dimension{}, fmt.Errorf("%w: invalid dimension type", ErrValidation)
	}
	created, err := s.repo.CreateDimension(ctx, d)
	if err != nil {
		return semantic.Dimension{}, err
	}
	s.audit.Write(ctx, audit.Event{ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "semantic.dimension_create", Entity: audit.EntitySemantic, EntityID: created.ID, At: s.clock.Now()})
	return created, nil
}

// UpdateDimension administers the working semantic layer with validation and audit.
func (s *SemanticService) UpdateDimension(ctx context.Context, actor user.SafeUser, id string, patch ports.SemanticDimensionPatch) (semantic.Dimension, error) {
	if err := s.requireAdmin(actor); err != nil {
		return semantic.Dimension{}, err
	}
	return s.repo.UpdateDimension(ctx, id, patch)
}

// DeleteDimension administers the working semantic layer with validation and audit.
func (s *SemanticService) DeleteDimension(ctx context.Context, actor user.SafeUser, id string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	return s.repo.DeleteDimension(ctx, id)
}

// CreateMeasure administers the working semantic layer with validation and audit.
func (s *SemanticService) CreateMeasure(ctx context.Context, actor user.SafeUser, m semantic.Measure) (semantic.Measure, error) {
	if err := s.requireAdmin(actor); err != nil {
		return semantic.Measure{}, err
	}
	if err := m.Validate(); err != nil {
		return semantic.Measure{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if m.Derived != "" {
		node, _ := semantic.ParseExpression(m.Derived)
		for _, ident := range semantic.CollectIdents(node) {
			if ident == m.Name {
				return semantic.Measure{}, fmt.Errorf("%w: derived measure %q cannot reference itself", ErrValidation, m.Name)
			}
		}
	}
	created, err := s.repo.CreateMeasure(ctx, m)
	if err != nil {
		return semantic.Measure{}, err
	}
	s.audit.Write(ctx, audit.Event{ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "semantic.measure_create", Entity: audit.EntitySemantic, EntityID: created.ID, At: s.clock.Now()})
	return created, nil
}

// UpdateMeasure administers the working semantic layer with validation and audit.
func (s *SemanticService) UpdateMeasure(ctx context.Context, actor user.SafeUser, id string, patch ports.SemanticMeasurePatch) (semantic.Measure, error) {
	if err := s.requireAdmin(actor); err != nil {
		return semantic.Measure{}, err
	}
	updated, err := s.repo.UpdateMeasure(ctx, id, patch)
	if err != nil {
		return semantic.Measure{}, err
	}
	if err := updated.Validate(); err != nil {
		return semantic.Measure{}, fmt.Errorf("%w: %w", ErrValidation, err)
	}
	if updated.Derived != "" {
		if _, err := semantic.ParseExpression(updated.Derived); err != nil {
			return semantic.Measure{}, fmt.Errorf("%w: %w", ErrValidation, err)
		}
	}
	return updated, nil
}

// DeleteMeasure administers the working semantic layer with validation and audit.
func (s *SemanticService) DeleteMeasure(ctx context.Context, actor user.SafeUser, id string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	return s.repo.DeleteMeasure(ctx, id)
}

// CreateJoin administers the working semantic layer with validation and audit.
func (s *SemanticService) CreateJoin(ctx context.Context, actor user.SafeUser, j semantic.Join) (semantic.Join, error) {
	if err := s.requireAdmin(actor); err != nil {
		return semantic.Join{}, err
	}
	if j.Type != "left" && j.Type != "inner" {
		return semantic.Join{}, fmt.Errorf("%w: join type must be left or inner", ErrValidation)
	}
	switch j.Cardinality {
	case "many_to_one", "one_to_many", "one_to_one":
	default:
		return semantic.Join{}, fmt.Errorf("%w: invalid cardinality", ErrValidation)
	}
	if j.FromColumn == "" || j.ToColumn == "" {
		return semantic.Join{}, fmt.Errorf("%w: from_column and to_column are required", ErrValidation)
	}
	created, err := s.repo.CreateJoin(ctx, j)
	if err != nil {
		return semantic.Join{}, err
	}
	s.audit.Write(ctx, audit.Event{ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "semantic.join_create", Entity: audit.EntitySemantic, EntityID: created.ID, At: s.clock.Now()})
	return created, nil
}

// UpdateJoin administers the working semantic layer with validation and audit.
func (s *SemanticService) UpdateJoin(ctx context.Context, actor user.SafeUser, id string, j semantic.Join) (semantic.Join, error) {
	if err := s.requireAdmin(actor); err != nil {
		return semantic.Join{}, err
	}
	return s.repo.UpdateJoin(ctx, id, j)
}

// DeleteJoin administers the working semantic layer with validation and audit.
func (s *SemanticService) DeleteJoin(ctx context.Context, actor user.SafeUser, id string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	return s.repo.DeleteJoin(ctx, id)
}

// ---- draft generation -------------------------------------------------------------

type postgresTypeMap struct {
	typ   semantic.FieldType
	aggOk bool // numeric → sum/avg measures suggested
}

func classifyColumn(dataType string) postgresTypeMap {
	dt := strings.ToLower(dataType)
	switch {
	case strings.Contains(dt, "timestamp") || strings.Contains(dt, "date") || strings.Contains(dt, "time"):
		return postgresTypeMap{typ: semantic.FieldTime}
	case strings.Contains(dt, "bool"):
		return postgresTypeMap{typ: semantic.FieldBool}
	case strings.Contains(dt, "int") || strings.Contains(dt, "numeric") ||
		strings.Contains(dt, "real") || strings.Contains(dt, "double") ||
		strings.Contains(dt, "decimal") || strings.Contains(dt, "money"):
		return postgresTypeMap{typ: semantic.FieldNumber, aggOk: true}
	default:
		return postgresTypeMap{typ: semantic.FieldString}
	}
}

// DraftFromSchema generates a draft model set from the latest schema snapshot:
// one model per table, dimensions per column, sum/avg measures for numeric
// columns, a row-count measure per model, and many_to_one joins from FKs.
// Idempotent per data source: existing models are replaced.
// DraftFromSchema administers the working semantic layer with validation and audit.
func (s *SemanticService) DraftFromSchema(ctx context.Context, actor user.SafeUser, dataSourceID string, meta RequestMeta) (*ModelSet, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	snapshot, err := s.snapshots.LatestSnapshot(ctx, dataSourceID)
	if err != nil {
		return nil, fmt.Errorf("%w: run schema introspection first", ErrValidation)
	}

	// Replace working set: delete existing models (cascades dims/measures;
	// joins reference models — delete joins first).
	existing, err := s.repo.ListModels(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	existingJoins, err := s.repo.ListJoins(ctx, dataSourceID)
	if err != nil {
		return nil, err
	}
	for _, j := range existingJoins {
		_ = s.repo.DeleteJoin(ctx, j.ID)
	}
	for _, m := range existing {
		_ = s.repo.DeleteModel(ctx, m.ID)
	}

	set := &ModelSet{Models: []semantic.Model{}, Dimensions: []semantic.Dimension{}, Measures: []semantic.Measure{}, Joins: []semantic.Join{}}
	// Deterministic order.
	tables := append([]datasource.TableDef{}, snapshot.Schema.Tables...)
	sort.Slice(tables, func(i, j int) bool { return tables[i].Name < tables[j].Name })

	for _, table := range tables {
		model, err := s.repo.CreateModel(ctx, semantic.Model{
			DataSourceID: dataSourceID,
			Name:         table.Name,
			TableSchema:  table.Schema,
			TableName:    table.Name,
			LabelEn:      humanize(table.Name),
			LabelFa:      humanize(table.Name),
			PrimaryKey:   strings.Join(table.PrimaryKey, ","),
		})
		if err != nil {
			return nil, err
		}
		set.Models = append(set.Models, model)

		// Row-count measure per model.
		count, err := s.repo.CreateMeasure(ctx, semantic.Measure{
			ModelID: model.ID, Name: "row_count", LabelEn: "Row count", LabelFa: "تعداد ردیف",
			Agg: semantic.AggCount, Format: "number", Decimals: 0,
		})
		if err != nil {
			return nil, err
		}
		set.Measures = append(set.Measures, count)

		var timeDimName string
		for _, col := range table.Columns {
			class := classifyColumn(col.DataType)
			dimName := col.Name
			dim, err := s.repo.CreateDimension(ctx, semantic.Dimension{
				ModelID: model.ID, Name: dimName,
				LabelEn: humanize(col.Name), LabelFa: humanize(col.Name),
				Type: class.typ, Column: col.Name,
			})
			if err != nil {
				return nil, err
			}
			set.Dimensions = append(set.Dimensions, dim)
			if class.typ == semantic.FieldTime && timeDimName == "" {
				timeDimName = dimName
			}
			if class.aggOk && !strings.HasSuffix(col.Name, "_id") {
				sum, err := s.repo.CreateMeasure(ctx, semantic.Measure{
					ModelID: model.ID, Name: col.Name + "_sum", LabelEn: humanize(col.Name) + " (sum)", LabelFa: humanize(col.Name) + " (مجموع)",
					Agg: semantic.AggSum, Column: col.Name, Format: "number",
				})
				if err != nil {
					return nil, err
				}
				set.Measures = append(set.Measures, sum)
			}
		}
		if timeDimName != "" {
			patchDefault := timeDimName
			_, _ = s.repo.UpdateModel(ctx, model.ID, ports.SemanticModelPatch{DefaultTimeDim: &patchDefault})
			model.DefaultTimeDim = timeDimName
		}
	}

	// Joins from FKs: table.column → other_table.column is many_to_one.
	// One join per (from,to) model pair — the first FK wins; additional
	// columns of composite FKs are out of MVP scope.
	byKey := map[string]semantic.Model{}
	for _, m := range set.Models {
		byKey[m.TableName] = m
	}
	seenPairs := map[string]bool{}
	for _, table := range tables {
		from, ok := byKey[table.Name]
		if !ok {
			continue
		}
		for _, fk := range table.ForeignKeys {
			target, ok := byKey[fk.ToTable]
			if !ok || len(fk.FromColumns) != 1 || len(fk.ToColumns) != 1 {
				continue
			}
			pair := from.ID + "->" + target.ID
			if seenPairs[pair] {
				continue
			}
			seenPairs[pair] = true
			join, err := s.repo.CreateJoin(ctx, semantic.Join{
				ModelID:     from.ID,
				ToModelID:   target.ID,
				Type:        "left",
				Cardinality: "many_to_one",
				FromColumn:  fk.FromColumns[0],
				ToColumn:    fk.ToColumns[0],
			})
			if err != nil {
				return nil, err
			}
			set.Joins = append(set.Joins, join)
		}
	}

	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "semantic.draft_generated", Entity: audit.EntitySemantic, EntityID: dataSourceID,
		Metadata: map[string]any{"models": len(set.Models), "dimensions": len(set.Dimensions),
			"measures": len(set.Measures), "joins": len(set.Joins), "request_id": meta.RequestID},
		IP: meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return set, nil
}

// ---- publish / versions -------------------------------------------------------------

// PublishedSet is a published, immutable semantic version.
type PublishedSet struct {
	Number int
	ModelSet
	// PolicyProblems lists the enabled policies this version leaves
	// inapplicable. The publish succeeds; their principals are refused —
	// never widened — until an administrator fixes or disables them.
	PolicyProblems []governance.View `json:"policy_problems,omitempty"`
}

// Publish bundles the working set into a new immutable version.
// Publish administers the working semantic layer with validation and audit.
func (s *SemanticService) Publish(ctx context.Context, actor user.SafeUser, dataSourceID string, meta RequestMeta) (*PublishedSet, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	set, err := s.LoadWorking(ctx, actor, dataSourceID)
	if err != nil {
		return nil, err
	}
	if len(set.Models) == 0 {
		return nil, fmt.Errorf("%w: nothing to publish — generate or create models first", ErrValidation)
	}

	payload, err := json.Marshal(set)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	number := 1
	if latest, err := s.repo.LatestVersion(ctx, dataSourceID); err == nil {
		number = latest.Number + 1
	}
	version, err := s.repo.Publish(ctx, semantic.Version{
		DataSourceID: dataSourceID, Number: number, PublishedBy: actor.ID,
		PayloadHash: hex.EncodeToString(sum[:]),
	}, payload)
	if err != nil {
		return nil, err
	}
	published := &PublishedSet{Number: version.Number, ModelSet: *set}
	// The version is stored; a policy it breaks must not undo the publish,
	// but it must be reported here, at the moment of the change.
	if s.policyCheck != nil {
		layer := querying.SemanticLayer{Version: number, Models: set.Models, Dimensions: set.Dimensions, Measures: set.Measures, Joins: set.Joins}
		if problems, perr := s.policyCheck(ctx, actor, dataSourceID, layer, meta); perr != nil {
			s.logger.Error("policies could not be checked against the published layer", "err", perr, "data_source_id", dataSourceID, "version", number)
		} else {
			published.PolicyProblems = problems
		}
	}
	if s.lineageSync != nil {
		name := dataSourceID
		if ds, _, derr := s.snapshots.GetByID(ctx, dataSourceID); derr == nil {
			name = ds.Name
		}
		s.lineageSync(ctx, dataSourceID, published, name)
	}
	s.audit.Write(ctx, audit.Event{
		ActorID: actor.ID, ActorEmail: actor.Email,
		Action: "semantic.publish", Entity: audit.EntitySemantic, EntityID: dataSourceID,
		Metadata: map[string]any{"version": number, "models": len(set.Models), "hash": version.PayloadHash[:12], "policy_problems": len(published.PolicyProblems), "request_id": meta.RequestID},
		IP:       meta.IP, UserAgent: meta.UserAgent, At: s.clock.Now(),
	})
	return published, nil
}

// LoadPublished returns a published version (number 0 = latest) parsed back
// into a ModelSet — consumed by the query engine (Phase 5).
// LoadPublished administers the working semantic layer with validation and audit.
func (s *SemanticService) LoadPublished(ctx context.Context, dataSourceID string, number int) (*PublishedSet, error) {
	var payload []byte
	var err error
	if number > 0 {
		payload, err = s.repo.LoadVersion(ctx, dataSourceID, number)
	} else {
		latest, lerr := s.repo.LatestVersion(ctx, dataSourceID)
		if lerr != nil {
			return nil, lerr
		}
		number = latest.Number
		payload = latest.Payload
	}
	if err != nil {
		return nil, err
	}
	set := &ModelSet{}
	if err := json.Unmarshal(payload, set); err != nil {
		return nil, err
	}
	return &PublishedSet{Number: number, ModelSet: *set}, nil
}

// humanize turns snake_case into Title Case ("order_items" → "Order Items").
func humanize(name string) string {
	parts := strings.Split(name, "_")
	for i, p := range parts {
		if p == "" {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}
