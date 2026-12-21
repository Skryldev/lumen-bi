package postgres

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lumenbi/backend/internal/domain/governance"
	"github.com/lumenbi/backend/internal/ports"
)

// GovernanceRepo implements ports.GovernanceRepo over sqlc queries.
type GovernanceRepo struct {
	q *Queries
}

var _ ports.GovernanceRepo = (*GovernanceRepo)(nil)

// NewGovernanceRepo exposes the governance repository.
func NewGovernanceRepo(db DBTX) *GovernanceRepo {
	return &GovernanceRepo{q: New(db)}
}

func policyToDomain(r DataPolicy) governance.Policy {
	p := governance.Policy{
		ID:           r.ID.String(),
		DataSourceID: r.DataSourceID.String(),
		Name:         r.Name,
		Kind:         governance.Kind(r.Kind),
		UserID:       fromPgUUID(r.UserID),
		Field:        strPtr(r.Field),
		Op:           strPtr(r.Op),
		Enabled:      r.Enabled,
		CreatedBy:    fromPgUUID(r.CreatedBy),
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,
	}
	if r.Role != nil {
		p.Role = *r.Role
	}
	// A stored value is JSON: numbers come back as float64, lists as lists.
	if len(r.Value) > 0 {
		_ = json.Unmarshal(r.Value, &p.Value)
	}
	if len(r.Hidden) > 0 {
		_ = json.Unmarshal(r.Hidden, &p.Hidden)
	}
	return p.Normalize()
}

// policyParams maps a policy onto the columns of the table. Empty strings
// are NULL for the nullable columns, so that "everyone" and "any role" are
// one representation whichever way they were written.
func policyParams(p governance.Policy) (UpdateDataPolicyParams, error) {
	value, err := json.Marshal(p.Value)
	if err != nil {
		return UpdateDataPolicyParams{}, err
	}
	hidden, err := json.Marshal(p.Hidden)
	if err != nil {
		return UpdateDataPolicyParams{}, err
	}
	params := UpdateDataPolicyParams{
		Name: p.Name, Hidden: hidden, Enabled: p.Enabled,
		Role: nilString(p.Role), Field: nilString(p.Field), Op: nilString(p.Op),
		UserID: pgtype.UUID{}, Value: nil,
	}
	if p.UserID != "" {
		params.UserID, err = toPgUUID(p.UserID)
		if err != nil {
			return UpdateDataPolicyParams{}, err
		}
	}
	if p.Kind == governance.KindRow {
		params.Value = value
	}
	return params, nil
}

func nilString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Create stores a new policy.
func (r *GovernanceRepo) Create(ctx context.Context, p governance.Policy) (governance.Policy, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return governance.Policy{}, err
	}
	ds, err := chartUUID(p.DataSourceID)
	if err != nil {
		return governance.Policy{}, err
	}
	var createdBy pgtype.UUID
	if p.CreatedBy != "" {
		createdBy, err = toPgUUID(p.CreatedBy)
		if err != nil {
			return governance.Policy{}, err
		}
	}
	params, err := policyParams(p)
	if err != nil {
		return governance.Policy{}, err
	}
	row, err := r.q.CreateDataPolicy(ctx, CreateDataPolicyParams{
		ID: id, DataSourceID: ds, Kind: string(p.Kind),
		Name: params.Name, Role: params.Role, UserID: params.UserID, Field: params.Field, Op: params.Op,
		Value: params.Value, Hidden: params.Hidden, Enabled: params.Enabled, CreatedBy: createdBy,
	})
	if err != nil {
		return governance.Policy{}, err
	}
	return policyToDomain(row), nil
}

// Get loads one policy.
func (r *GovernanceRepo) Get(ctx context.Context, id string) (governance.Policy, error) {
	parsed, err := chartUUID(id)
	if err != nil {
		return governance.Policy{}, ports.ErrNotFound
	}
	row, err := r.q.GetDataPolicy(ctx, parsed)
	if err != nil {
		return governance.Policy{}, mapNotFound(err)
	}
	return policyToDomain(row), nil
}

// List returns every policy of a data source in a stable order.
func (r *GovernanceRepo) List(ctx context.Context, dataSourceID string) ([]governance.Policy, error) {
	ds, err := chartUUID(dataSourceID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	rows, err := r.q.ListDataPolicies(ctx, ds)
	if err != nil {
		return nil, err
	}
	out := make([]governance.Policy, 0, len(rows))
	for _, row := range rows {
		out = append(out, policyToDomain(row))
	}
	return out, nil
}

// Update changes a policy.
func (r *GovernanceRepo) Update(ctx context.Context, id string, patch governance.Patch) (governance.Policy, error) {
	parsed, err := chartUUID(id)
	if err != nil {
		return governance.Policy{}, ports.ErrNotFound
	}
	current, err := r.q.GetDataPolicy(ctx, parsed)
	if err != nil {
		return governance.Policy{}, mapNotFound(err)
	}
	params, err := policyParams(policyToDomain(current).Apply(patch))
	if err != nil {
		return governance.Policy{}, err
	}
	row, err := r.q.UpdateDataPolicy(ctx, UpdateDataPolicyParams{
		ID: parsed, Name: params.Name, Role: params.Role, UserID: params.UserID, Field: params.Field,
		Op: params.Op, Value: params.Value, Hidden: params.Hidden, Enabled: params.Enabled,
	})
	if err != nil {
		return governance.Policy{}, mapNotFound(err)
	}
	return policyToDomain(row), nil
}

// Delete removes a policy.
func (r *GovernanceRepo) Delete(ctx context.Context, id string) error {
	parsed, err := chartUUID(id)
	if err != nil {
		return ports.ErrNotFound
	}
	if err := r.q.DeleteDataPolicy(ctx, parsed); err != nil {
		return mapNotFound(err)
	}
	return nil
}
