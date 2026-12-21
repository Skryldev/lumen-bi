package http

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/dashboard"
)

// ---- mapping -----------------------------------------------------------------

func toAPIDashboard(d dashboard.Dashboard) DashboardSummary {
	return DashboardSummary{
		Id:         openapiUUID(d.ID),
		OwnerId:    openapiUUID(d.OwnerID),
		Name:       d.Name,
		Visibility: DashboardSummaryVisibility(d.Visibility),
		CreatedAt:  d.CreatedAt,
		UpdatedAt:  d.UpdatedAt,
		Etag:       d.ETag,
	}
}

func toAPIDashboardFull(d dashboard.Dashboard, layout, filters, settings []byte, cards []dashboard.Card) (DashboardFull, error) {
	var layoutAny []any
	if err := json.Unmarshal(layout, &layoutAny); err != nil {
		layoutAny = []any{}
	}
	var filtersAny []any
	if err := json.Unmarshal(filters, &filtersAny); err != nil {
		filtersAny = []any{}
	}
	var settingsAny map[string]any
	if err := json.Unmarshal(settings, &settingsAny); err != nil {
		settingsAny = map[string]any{}
	}
	if layoutAny == nil {
		layoutAny = []any{}
	}
	if filtersAny == nil {
		filtersAny = []any{}
	}
	if settingsAny == nil {
		settingsAny = map[string]any{}
	}
	cardPayloads := make([]DashboardCardPayload, 0, len(cards))
	for _, c := range cards {
		var chartID *string
		if c.ChartID != "" {
			v := c.ChartID
			chartID = &v
		}
		text := ""
		if c.Text != "" {
			text = c.Text
		}
		kind := DashboardCardPayloadKind(c.Kind)
		overrides := c.Overrides
		cardPayloads = append(cardPayloads, DashboardCardPayload{
			Id:        c.ID,
			ChartId:   chartID,
			Kind:      kind,
			Position:  c.Position,
			Overrides: &overrides,
			Text:      &text,
		})
	}
	return DashboardFull{
		Id:         openapiUUID(d.ID),
		OwnerId:    openapiUUID(d.OwnerID),
		Name:       d.Name,
		Visibility: DashboardFullVisibility(d.Visibility),
		Layout:     layoutAny,
		Filters:    filtersAny,
		Settings:   settingsAny,
		Cards:      cardPayloads,
		CreatedAt:  d.CreatedAt,
		UpdatedAt:  d.UpdatedAt,
		Etag:       d.ETag,
	}, nil
}

// ---- handlers -----------------------------------------------------------------

// ListDashboards implements GET /dashboards.
func (s *Server) ListDashboards(ctx context.Context, request ListDashboardsRequestObject) (ListDashboardsResponseObject, error) {
	page, pageSize := pageParams(request.Params.Page, request.Params.PageSize)
	list, err := s.svc.Dashboards.List(ctx, actorSafe(ctx), page, pageSize)
	if err != nil {
		return nil, fail(err)
	}
	items := make([]DashboardSummary, 0, len(list.Items))
	for _, d := range list.Items {
		items = append(items, toAPIDashboard(d))
	}
	return ListDashboards200JSONResponse(DashboardList{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    int(list.Total),
	}), nil
}

// CreateDashboard implements POST /dashboards.
func (s *Server) CreateDashboard(ctx context.Context, request CreateDashboardRequestObject) (CreateDashboardResponseObject, error) {
	if !adminCheck(ctx, authz.DashboardCreate) {
		return nil, &httpError{status: http.StatusForbidden, code: "forbidden", message: "dashboard creation requires editor role"}
	}
	visibility := dashboard.VisibilityPrivate
	if request.Body.Visibility != nil {
		visibility = dashboard.Visibility(*request.Body.Visibility)
	}
	layout, filters, settings := marshalDashboardPayloads(
		deref(request.Body.Layout, []any{}), deref(request.Body.Filters, []any{}), deref(request.Body.Settings, map[string]any{}))
	created, err := s.svc.Dashboards.Create(ctx, actorSafe(ctx), request.Body.Name, visibility, layout, filters, settings, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	if err != nil {
		return nil, fail(err)
	}
	full, gerr := s.svc.Dashboards.Get(ctx, actorSafe(ctx), created.ID)
	if gerr != nil {
		return nil, fail(gerr)
	}
	payload, perr := dashboardFullPayload(created, full)
	if perr != nil {
		return nil, fail(perr)
	}
	return CreateDashboard201JSONResponse(payload), nil
}

// GetDashboard implements GET /dashboards/{id}.
func (s *Server) GetDashboard(ctx context.Context, request GetDashboardRequestObject) (GetDashboardResponseObject, error) {
	full, err := s.svc.Dashboards.Get(ctx, actorSafe(ctx), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	payload, perr := dashboardFullPayload(full.Dashboard, full)
	if perr != nil {
		return nil, fail(perr)
	}
	return GetDashboard200JSONResponse(payload), nil
}

// UpdateDashboardMeta implements PATCH /dashboards/{id}.
func (s *Server) UpdateDashboardMeta(ctx context.Context, request UpdateDashboardMetaRequestObject) (UpdateDashboardMetaResponseObject, error) {
	visibility := dashboard.VisibilityPrivate
	if request.Body.Visibility != nil {
		visibility = dashboard.Visibility(*request.Body.Visibility)
	}
	updated, err := s.svc.Dashboards.UpdateMeta(ctx, actorSafe(ctx), request.Id.String(), request.Body.Name, visibility)
	if err != nil {
		return nil, fail(err)
	}
	full, gerr := s.svc.Dashboards.Get(ctx, actorSafe(ctx), updated.ID)
	if gerr != nil {
		return nil, fail(gerr)
	}
	payload, perr := dashboardFullPayload(updated, full)
	if perr != nil {
		return nil, fail(perr)
	}
	return UpdateDashboardMeta200JSONResponse(payload), nil
}

// DeleteDashboard implements DELETE /dashboards/{id}.
func (s *Server) DeleteDashboard(ctx context.Context, request DeleteDashboardRequestObject) (DeleteDashboardResponseObject, error) {
	if err := s.svc.Dashboards.Delete(ctx, actorSafe(ctx), request.Id.String()); err != nil {
		return nil, fail(err)
	}
	return DeleteDashboard204Response{}, nil
}

// DuplicateDashboard implements POST /dashboards/{id}/duplicate.
func (s *Server) DuplicateDashboard(ctx context.Context, request DuplicateDashboardRequestObject) (DuplicateDashboardResponseObject, error) {
	created, err := s.svc.Dashboards.Duplicate(ctx, actorSafe(ctx), request.Id.String(), opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	full, gerr := s.svc.Dashboards.Get(ctx, actorSafe(ctx), created.ID)
	if gerr != nil {
		return nil, fail(gerr)
	}
	payload, perr := dashboardFullPayload(created, full)
	if perr != nil {
		return nil, fail(perr)
	}
	return DuplicateDashboard201JSONResponse(payload), nil
}

// UpdateDashboardLayout implements PUT /dashboards/{id}/layout.
func (s *Server) UpdateDashboardLayout(ctx context.Context, request UpdateDashboardLayoutRequestObject) (UpdateDashboardLayoutResponseObject, error) {
	input := app.UpdateLayoutInput{ExpectedETag: request.Params.IfMatch}
	layout, filters, settings := marshalDashboardPayloads(request.Body.Layout, request.Body.Filters, request.Body.Settings)
	input.Layout = layout
	input.Filters = filters
	input.Settings = settings
	if request.Body.Cards != nil {
		for i := range request.Body.Cards {
			src := request.Body.Cards[i]
			kind := string(src.Kind)
			overrides := orEmptyMapPtr(src.Overrides)
			card := dashboard.Card{Kind: kind, Position: orEmpty(src.Position), Overrides: overrides}
			if src.ChartId != nil {
				card.ChartID = src.ChartId.String()
			}
			if src.Text != nil {
				card.Text = *src.Text
			}
			input.Cards = append(input.Cards, card)
		}
	}
	updated, _, err := s.svc.Dashboards.UpdateLayout(ctx, actorSafe(ctx), request.Id.String(), input, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateDashboardLayout200JSONResponse(LayoutUpdateResult{Ok: true, Etag: updated.ETag}), nil
}

// ---- helpers -----------------------------------------------------------------

func marshalDashboardPayloads(layout []any, filters []any, settings map[string]any) ([]byte, []byte, []byte) {
	layoutB, _ := json.Marshal(orEmptySlice(layout))
	filtersB, _ := json.Marshal(orEmptySlice(filters))
	settingsB, _ := json.Marshal(orEmpty(settings))
	return layoutB, filtersB, settingsB
}

func orEmptySlice(s []any) []any {
	if s == nil {
		return []any{}
	}
	return s
}

func orEmptyMapPtr(m *map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return *m
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// dashboardFullPayload builds the generated DashboardFull payload.
func dashboardFullPayload(d dashboard.Dashboard, full *app.DashboardWithCards) (DashboardFull, error) {
	return toAPIDashboardFull(d, full.Layout, full.Filters, full.Settings, full.Cards)
}
