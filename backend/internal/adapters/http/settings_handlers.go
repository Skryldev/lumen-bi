package http

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/domain/settings"
)

// settingsPatch reads the settings patch from the captured body. The budget
// object is closed: an unknown key is rejected, not dropped.
func settingsPatch(ctx context.Context, body *UpdateAdminSettingsRequest) (settings.Workspace, error) {
	patch := settings.Workspace{}
	if raw, ok := rawBody(ctx); ok {
		var strict struct {
			Timezone *string `json:"timezone"`
			Budget   *struct {
				MaxJoins    *int `json:"max_joins"`
				MaxFilters  *int `json:"max_filters"`
				MaxGroupBys *int `json:"max_group_bys"`
				MaxMeasures *int `json:"max_measures"`
				MaxSorts    *int `json:"max_sorts"`
				MaxRowLimit *int `json:"max_row_limit"`
				MaxPoints   *int `json:"max_points"`
			} `json:"budget"`
		}
		if err := strictJSON(raw, &strict); err != nil {
			return patch, err
		}
		if strict.Timezone != nil {
			patch.Timezone = *strict.Timezone
		}
		if strict.Budget != nil {
			patch.Budget = querying.BudgetOverrides{
				MaxJoins: strict.Budget.MaxJoins, MaxFilters: strict.Budget.MaxFilters,
				MaxGroupBys: strict.Budget.MaxGroupBys, MaxMeasures: strict.Budget.MaxMeasures,
				MaxSorts: strict.Budget.MaxSorts, MaxRowLimit: strict.Budget.MaxRowLimit,
				MaxPoints: strict.Budget.MaxPoints,
			}
		}
		return patch, nil
	}
	if body.Timezone != nil {
		patch.Timezone = *body.Timezone
	}
	if body.Budget != nil {
		patch.Budget = querying.BudgetOverrides{
			MaxJoins: body.Budget.MaxJoins, MaxFilters: body.Budget.MaxFilters,
			MaxGroupBys: body.Budget.MaxGroupBys, MaxMeasures: body.Budget.MaxMeasures,
			MaxSorts: body.Budget.MaxSorts, MaxRowLimit: body.Budget.MaxRowLimit,
			MaxPoints: body.Budget.MaxPoints,
		}
	}
	return patch, nil
}

// GetAdminSettings implements GET /admin/settings (admin).
func (s *Server) GetAdminSettings(ctx context.Context, _ GetAdminSettingsRequestObject) (GetAdminSettingsResponseObject, error) {
	list, err := s.svc.Settings.View(ctx)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[settings.List, AdminSettings](list)
	if err != nil {
		return nil, fail(err)
	}
	return GetAdminSettings200JSONResponse(payload), nil
}

// UpdateAdminSettings implements PUT /admin/settings (admin).
func (s *Server) UpdateAdminSettings(ctx context.Context, request UpdateAdminSettingsRequestObject) (UpdateAdminSettingsResponseObject, error) {
	patch, err := settingsPatch(ctx, request.Body)
	if err != nil {
		return nil, fail(err)
	}
	list, err := s.svc.Settings.Update(ctx, actorSafe(ctx), patch, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[settings.List, AdminSettings](list)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateAdminSettings200JSONResponse(payload), nil
}
