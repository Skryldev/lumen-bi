// Package postgres implements the port interfaces over sqlc-generated
// queries against the metadata DB.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lumenbi/backend/internal/domain/audit"
	"github.com/lumenbi/backend/internal/domain/auth"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/user"
	"github.com/lumenbi/backend/internal/ports"
)

// Repos bundles the sqlc-backed repositories.
type Repos struct {
	Users      *UserRepo
	Token      *TokenRepo
	Audit      *AuditRepo
	DataSource *DataSourceRepo
	Semantic   *SemanticRepo
	Charts     *ChartRepo
	Dashboards *DashboardRepo
	Shares     *ShareLinkRepo
	Settings   *SettingsRepo
	Governance *GovernanceRepo
	Lineage    *LineageRepo
	Metrics    *MetricRepo
	History    *QueryHistoryRepo
	SavedViews *SavedViewRepo
}

// NewRepositories wires all repositories over one DBTX.
func NewRepositories(db DBTX) *Repos {
	q := New(db)
	return &Repos{
		Users:      &UserRepo{q: q},
		Token:      &TokenRepo{q: q},
		Audit:      &AuditRepo{q: q},
		DataSource: NewDataSourceRepo(db),
		Semantic:   NewSemanticRepo(db),
		Charts:     NewChartRepo(db),
		Dashboards: NewDashboardRepo(db),
		Shares:     NewShareLinkRepo(db),
		Settings:   NewSettingsRepo(db),
		Governance: NewGovernanceRepo(db),
		Lineage:    NewLineageRepo(db),
		Metrics:    NewMetricRepo(db),
		History:    NewQueryHistoryRepo(db),
		SavedViews: NewSavedViewRepo(db),
	}
}

// ---- pgtype helpers --------------------------------------------------------

// toPgUUID maps a uuid string to the pgtype.UUID used for NULLABLE uuid
// columns (non-nullable columns are plain uuid.UUID thanks to sqlc overrides).
func toPgUUID(id string) (pgtype.UUID, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return pgtype.UUID{}, err
	}
	return pgtype.UUID{Bytes: parsed, Valid: true}, nil
}

func fromPgUUID(p pgtype.UUID) string {
	if !p.Valid {
		return ""
	}
	return uuid.UUID(p.Bytes).String()
}

func timePtr(p pgtype.Timestamptz) *time.Time {
	if !p.Valid {
		return nil
	}
	t := p.Time
	return &t
}

func strPtr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ptrStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// ---- UserRepo ---------------------------------------------------------------

// UserRepo implements ports.UserRepo over sqlc queries.
type UserRepo struct {
	q *Queries
}

var _ ports.UserRepo = (*UserRepo)(nil)

func userToDomain(row User) user.User {
	return user.User{
		ID:           row.ID.String(),
		Email:        row.Email,
		Name:         row.Name,
		PasswordHash: row.PasswordHash,
		Role:         authz.Role(row.Role),
		IsActive:     row.IsActive,
		CreatedAt:    row.CreatedAt,
		UpdatedAt:    row.UpdatedAt,
	}
}

// CountAll implements the corresponding port method.
func (r *UserRepo) CountAll(ctx context.Context) (int64, error) {
	return r.q.CountUsers(ctx)
}

// GetByEmail implements the corresponding port method.
func (r *UserRepo) GetByEmail(ctx context.Context, email string) (user.User, error) {
	row, err := r.q.GetUserByEmail(ctx, email)
	if err != nil {
		return user.User{}, mapNotFound(err)
	}
	return userToDomain(row), nil
}

// GetByID implements the corresponding port method.
func (r *UserRepo) GetByID(ctx context.Context, id string) (user.User, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return user.User{}, ports.ErrNotFound
	}
	row, err := r.q.GetUserByID(ctx, parsed)
	if err != nil {
		return user.User{}, mapNotFound(err)
	}
	return userToDomain(row), nil
}

// Create implements the corresponding port method.
func (r *UserRepo) Create(ctx context.Context, u user.User) (user.User, error) {
	id, err := uuid.Parse(u.ID)
	if err != nil {
		return user.User{}, err
	}
	row, err := r.q.CreateUser(ctx, CreateUserParams{
		ID:           id,
		Email:        u.Email,
		Name:         u.Name,
		PasswordHash: u.PasswordHash,
		Role:         string(u.Role),
	})
	if err != nil {
		return user.User{}, err
	}
	return userToDomain(row), nil
}

// List implements the corresponding port method.
func (r *UserRepo) List(ctx context.Context, q string, limit, offset int) ([]user.User, error) {
	rows, err := r.q.ListUsers(ctx, ListUsersParams{Column1: q, Limit: int32(limit), Offset: int32(offset)})
	if err != nil {
		return nil, err
	}
	out := make([]user.User, 0, len(rows))
	for _, row := range rows {
		out = append(out, userToDomain(row))
	}
	return out, nil
}

// CountFiltered implements the corresponding port method.
func (r *UserRepo) CountFiltered(ctx context.Context, q string) (int64, error) {
	return r.q.CountUsersFiltered(ctx, q)
}

// UpdateName implements the corresponding port method.
func (r *UserRepo) UpdateName(ctx context.Context, id, name string) (user.User, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return user.User{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateUserProfile(ctx, UpdateUserProfileParams{ID: parsed, Name: name})
	if err != nil {
		return user.User{}, mapNotFound(err)
	}
	return userToDomain(row), nil
}

// UpdateRole implements the corresponding port method.
func (r *UserRepo) UpdateRole(ctx context.Context, id, role string) (user.User, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return user.User{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateUserRole(ctx, UpdateUserRoleParams{ID: parsed, Role: role})
	if err != nil {
		return user.User{}, mapNotFound(err)
	}
	return userToDomain(row), nil
}

// UpdateActive implements the corresponding port method.
func (r *UserRepo) UpdateActive(ctx context.Context, id string, active bool) (user.User, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return user.User{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateUserActive(ctx, UpdateUserActiveParams{ID: parsed, IsActive: active})
	if err != nil {
		return user.User{}, mapNotFound(err)
	}
	return userToDomain(row), nil
}

// UpdatePassword implements the corresponding port method.
func (r *UserRepo) UpdatePassword(ctx context.Context, id, passwordHash string) (user.User, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return user.User{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateUserPassword(ctx, UpdateUserPasswordParams{ID: parsed, PasswordHash: passwordHash})
	if err != nil {
		return user.User{}, mapNotFound(err)
	}
	return userToDomain(row), nil
}

// CountActiveAdmins implements the corresponding port method.
func (r *UserRepo) CountActiveAdmins(ctx context.Context) (int64, error) {
	return r.q.CountActiveAdmins(ctx)
}

// ---- TokenRepo --------------------------------------------------------------

// TokenRepo implements ports.TokenRepo over sqlc queries.
type TokenRepo struct {
	q *Queries
}

var _ ports.TokenRepo = (*TokenRepo)(nil)

// Create implements the corresponding port method.
func (r *TokenRepo) Create(ctx context.Context, t auth.RefreshToken) error {
	id, err := uuid.Parse(t.ID)
	if err != nil {
		return err
	}
	userID, err := uuid.Parse(t.UserID)
	if err != nil {
		return err
	}
	familyID, err := uuid.Parse(t.FamilyID)
	if err != nil {
		return err
	}
	return r.q.CreateRefreshToken(ctx, CreateRefreshTokenParams{
		ID:        id,
		UserID:    userID,
		TokenHash: t.TokenHash,
		FamilyID:  familyID,
		ExpiresAt: t.ExpiresAt,
		UserAgent: ptrStr(t.UserAgent),
		Ip:        ptrStr(t.IP),
	})
}

func tokenToDomain(row GetRefreshTokenByHashRow) auth.RefreshToken {
	return auth.RefreshToken{
		ID:        row.ID.String(),
		UserID:    row.UserID.String(),
		TokenHash: row.TokenHash,
		FamilyID:  row.FamilyID.String(),
		ExpiresAt: row.ExpiresAt,
		RevokedAt: timePtr(row.RevokedAt),
		UserAgent: strPtr(row.UserAgent),
		IP:        strPtr(row.Ip),
	}
}

// GetByHash implements the corresponding port method.
func (r *TokenRepo) GetByHash(ctx context.Context, tokenHash string) (auth.RefreshToken, error) {
	row, err := r.q.GetRefreshTokenByHash(ctx, tokenHash)
	if err != nil {
		return auth.RefreshToken{}, mapNotFound(err)
	}
	return tokenToDomain(row), nil
}

// Revoke implements the corresponding port method.
func (r *TokenRepo) Revoke(ctx context.Context, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.RevokeRefreshToken(ctx, parsed)
}

// RevokeFamily implements the corresponding port method.
func (r *TokenRepo) RevokeFamily(ctx context.Context, familyID string) error {
	parsed, err := uuid.Parse(familyID)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.RevokeRefreshTokenFamily(ctx, parsed)
}

// RevokeAllForUser implements the corresponding port method.
func (r *TokenRepo) RevokeAllForUser(ctx context.Context, userID string) error {
	parsed, err := uuid.Parse(userID)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.RevokeAllUserTokens(ctx, parsed)
}

// DeleteExpired implements the corresponding port method.
func (r *TokenRepo) DeleteExpired(ctx context.Context) error {
	return r.q.DeleteExpiredTokens(ctx)
}

// ---- AuditRepo ---------------------------------------------------------------

// AuditRepo implements ports.AuditRepo over sqlc queries.
type AuditRepo struct {
	q *Queries
}

var _ ports.AuditRepo = (*AuditRepo)(nil)

func eventToDomain(row AuditEvent) audit.Event {
	var metadata map[string]any
	if len(row.Metadata) > 0 {
		_ = json.Unmarshal(row.Metadata, &metadata) // best-effort; corrupt JSON reads as nil
	}
	return audit.Event{
		ID:         row.ID.String(),
		ActorID:    fromPgUUID(row.ActorID),
		ActorEmail: strPtr(row.ActorEmail),
		Action:     row.Action,
		Entity:     row.Entity,
		EntityID:   strPtr(row.EntityID),
		Metadata:   metadata,
		IP:         strPtr(row.Ip),
		UserAgent:  strPtr(row.UserAgent),
		At:         row.At,
	}
}

// Create implements the corresponding port method.
func (r *AuditRepo) Create(ctx context.Context, e audit.Event) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	actorID, err := toPgUUID(e.ActorID)
	if err != nil {
		actorID = pgtype.UUID{} // anonymous event (failed login, pre-setup)
	}
	metadata, err := json.Marshal(e.Metadata)
	if err != nil {
		metadata = []byte(`{}`)
	}
	return r.q.CreateAuditEvent(ctx, CreateAuditEventParams{
		ID:         id,
		ActorID:    actorID,
		ActorEmail: ptrStr(e.ActorEmail),
		Action:     e.Action,
		Entity:     e.Entity,
		EntityID:   ptrStr(e.EntityID),
		Metadata:   metadata,
		Ip:         ptrStr(e.IP),
		UserAgent:  ptrStr(e.UserAgent),
		At:         e.At,
	})
}

// List implements the corresponding port method.
func (r *AuditRepo) List(ctx context.Context, f audit.Filter, limit, offset int) ([]audit.Event, error) {
	rows, err := r.q.ListAuditEvents(ctx, ListAuditEventsParams{
		Column1: f.ActorID,
		Column2: f.Action,
		Column3: f.Entity,
		Column4: f.From,
		Column5: f.To,
		Limit:   int32(limit),
		Offset:  int32(offset),
	})
	if err != nil {
		return nil, err
	}
	out := make([]audit.Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, eventToDomain(row))
	}
	return out, nil
}

// Count implements the corresponding port method.
func (r *AuditRepo) Count(ctx context.Context, f audit.Filter) (int64, error) {
	return r.q.CountAuditEvents(ctx, CountAuditEventsParams{
		Column1: f.ActorID,
		Column2: f.Action,
		Column3: f.Entity,
		Column4: f.From,
		Column5: f.To,
	})
}

// ListExport implements the corresponding port method.
func (r *AuditRepo) ListExport(ctx context.Context, f audit.Filter, limit int) ([]audit.Event, error) {
	rows, err := r.q.ListAuditEventsExport(ctx, ListAuditEventsExportParams{
		Column1: f.ActorID,
		Column2: f.Action,
		Column3: f.Entity,
		Column4: f.From,
		Column5: f.To,
	})
	if err != nil {
		return nil, err
	}
	out := make([]audit.Event, 0, len(rows))
	for _, row := range rows {
		out = append(out, eventToDomain(row))
	}
	return out, nil
}

// ---- shared ------------------------------------------------------------------

var errNoRows = pgx.ErrNoRows

func mapNotFound(err error) error {
	if errors.Is(err, errNoRows) {
		return ports.ErrNotFound
	}
	return err
}

// SchemaVersion reads the applied migration version from goose's store, for
// the readiness probe.
type SchemaVersion struct{ db DBTX }

// NewSchemaVersion wires the version reader over the metadata pool.
func NewSchemaVersion(db DBTX) *SchemaVersion { return &SchemaVersion{db: db} }

// AppliedVersion returns the highest applied migration version (0 when the
// store is empty — no migrations have run yet).
func (s *SchemaVersion) AppliedVersion(ctx context.Context) (int64, error) {
	var applied int64
	err := s.db.QueryRow(ctx, `SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version`).Scan(&applied)
	return applied, err
}
