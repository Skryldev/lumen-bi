package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lumenbi/backend/internal/domain/dashboard"
	"github.com/lumenbi/backend/internal/ports"
)

// DashboardRepo implements ports.DashboardRepo.
type DashboardRepo struct {
	q *Queries
}

// ErrConflictSentinel aliases ports.ErrConflict for optimistic-lock mismatches.
var ErrConflictSentinel = ports.ErrConflict

var _ ports.DashboardRepo = (*DashboardRepo)(nil)

// NewDashboardRepo exposes the dashboard repository.
func NewDashboardRepo(db DBTX) *DashboardRepo {
	return &DashboardRepo{q: New(db)}
}

func dashToDomain(r Dashboard) dashboard.Dashboard {
	return dashboard.Dashboard{
		ID:         r.ID.String(),
		OwnerID:    r.OwnerID.String(),
		Name:       r.Name,
		Visibility: dashboard.Visibility(r.Visibility),
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  r.UpdatedAt,
		ETag:       r.Etag,
	}
}

func cardToDomain(r DashboardCard) dashboard.Card {
	chartID := ""
	if r.ChartID.Valid {
		chartID = uuid.UUID(r.ChartID.Bytes).String()
	}
	var position, overrides map[string]any
	_ = json.Unmarshal(r.Position, &position)
	_ = json.Unmarshal(r.Overrides, &overrides)
	if position == nil {
		position = map[string]any{}
	}
	if overrides == nil {
		overrides = map[string]any{}
	}
	text := ""
	if r.Text != nil {
		text = *r.Text
	}
	return dashboard.Card{
		ID:          r.ID.String(),
		DashboardID: r.DashboardID.String(),
		ChartID:     chartID,
		Kind:        r.Kind,
		Position:    position,
		Overrides:   overrides,
		Text:        text,
	}
}

func dashUUID(id string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return uuid.UUID{}, ports.ErrNotFound
	}
	return parsed, nil
}

// Create stores a new dashboard with initial layout.
func (r *DashboardRepo) Create(ctx context.Context, d dashboard.Dashboard, layout, filtersJSON, settings []byte) (dashboard.Dashboard, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return dashboard.Dashboard{}, err
	}
	owner, err := dashUUID(d.OwnerID)
	if err != nil {
		return dashboard.Dashboard{}, err
	}
	etag := newETag()
	row, err := r.q.CreateDashboard(ctx, CreateDashboardParams{
		ID: id, OwnerID: owner, Name: d.Name,
		Layout: layout, Filters: filtersJSON, Settings: settings,
		Visibility: string(d.Visibility), Etag: etag,
	})
	if err != nil {
		return dashboard.Dashboard{}, err
	}
	return dashToDomain(row), nil
}

// GetByID loads the dashboard with layout/filters/settings payloads.
func (r *DashboardRepo) GetByID(ctx context.Context, id string) (dashboard.Dashboard, []byte, []byte, []byte, error) {
	parsed, err := dashUUID(id)
	if err != nil {
		return dashboard.Dashboard{}, nil, nil, nil, ports.ErrNotFound
	}
	row, err := r.q.GetDashboard(ctx, parsed)
	if err != nil {
		return dashboard.Dashboard{}, nil, nil, nil, mapNotFound(err)
	}
	return dashToDomain(row), row.Layout, row.Filters, row.Settings, nil
}

// ListVisible returns dashboards owned by or shared with the user.
func (r *DashboardRepo) ListVisible(ctx context.Context, userID string, limit, offset int) ([]dashboard.Dashboard, int64, error) {
	parsed, err := dashUUID(userID)
	if err != nil {
		return nil, 0, ports.ErrNotFound
	}
	rows, err := r.q.ListDashboardsVisible(ctx, ListDashboardsVisibleParams{
		OwnerID: parsed, Limit: int32(limit), Offset: int32(offset),
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := r.q.CountDashboardsVisible(ctx, parsed)
	if err != nil {
		return nil, 0, err
	}
	out := make([]dashboard.Dashboard, 0, len(rows))
	for _, row := range rows {
		out = append(out, dashToDomain(row))
	}
	return out, total, nil
}

// UpdateMeta renames / changes visibility (regenerates the ETag).
func (r *DashboardRepo) UpdateMeta(ctx context.Context, id string, d dashboard.Dashboard) (dashboard.Dashboard, error) {
	parsed, err := dashUUID(id)
	if err != nil {
		return dashboard.Dashboard{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateDashboardMeta(ctx, UpdateDashboardMetaParams{
		ID: parsed, Name: d.Name, Visibility: string(d.Visibility), Etag: newETag(),
	})
	if err != nil {
		return dashboard.Dashboard{}, mapNotFound(err)
	}
	return dashToDomain(row), nil
}

// UpdateLayout applies layout/filters/settings with optimistic locking.
func (r *DashboardRepo) UpdateLayout(ctx context.Context, id string, layout, filtersJSON, settings []byte, newETag, expectedETag string) (dashboard.Dashboard, error) {
	parsed, err := dashUUID(id)
	if err != nil {
		return dashboard.Dashboard{}, ports.ErrNotFound
	}
	row, err := r.q.UpdateDashboardLayout(ctx, UpdateDashboardLayoutParams{
		ID: parsed, Layout: layout, Filters: filtersJSON, Settings: settings,
		Etag: newETag, Etag_2: expectedETag,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return dashboard.Dashboard{}, ErrConflictSentinel
		}
		return dashboard.Dashboard{}, mapNotFound(err)
	}
	return dashToDomain(row), nil
}

// Delete removes the dashboard and its cards (cascade).
func (r *DashboardRepo) Delete(ctx context.Context, id string) error {
	parsed, err := dashUUID(id)
	if err != nil {
		return ports.ErrNotFound
	}
	return r.q.DeleteDashboard(ctx, parsed)
}

// ListCards returns the dashboard's cards.
func (r *DashboardRepo) ListCards(ctx context.Context, dashboardID string) ([]dashboard.Card, error) {
	parsed, err := dashUUID(dashboardID)
	if err != nil {
		return nil, ports.ErrNotFound
	}
	rows, err := r.q.ListCardsByDashboard(ctx, parsed)
	if err != nil {
		return nil, err
	}
	out := make([]dashboard.Card, 0, len(rows))
	for _, row := range rows {
		out = append(out, cardToDomain(row))
	}
	return out, nil
}

// ReplaceCards swaps the card set transactionally.
func (r *DashboardRepo) ReplaceCards(ctx context.Context, dashboardID string, cards []dashboard.Card) error {
	parsed, err := dashUUID(dashboardID)
	if err != nil {
		return ports.ErrNotFound
	}
	if err := r.q.DeleteDashboardCards(ctx, parsed); err != nil {
		return err
	}
	for i := range cards {
		card := cards[i]
		id, iderr := uuid.NewV7()
		if iderr != nil {
			return iderr
		}
		position, perr := json.Marshal(orEmptyMap(card.Position))
		if perr != nil {
			return perr
		}
		overrides, oerr := json.Marshal(orEmptyMap(card.Overrides))
		if oerr != nil {
			return oerr
		}
		var chartID pgtype.UUID
		if card.ChartID != "" {
			parsed, perr := uuid.Parse(card.ChartID)
			if perr != nil {
				return fmt.Errorf("card %q: invalid chart_id: %w", card.ID, perr)
			}
			chartID = pgtype.UUID{Bytes: parsed, Valid: true}
		}
		if _, err := r.q.UpsertDashboardCard(ctx, UpsertDashboardCardParams{
			ID: id, DashboardID: parsed, ChartID: chartID, Kind: card.Kind,
			Position: position, Overrides: overrides, Text: textPtr(card.Text),
		}); err != nil {
			return err
		}
	}
	return nil
}

func orEmptyMap(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func textPtr(t string) *string {
	if t == "" {
		return nil
	}
	return &t
}

func newETag() string {
	id, _ := uuid.NewV7()
	return id.String()
}
