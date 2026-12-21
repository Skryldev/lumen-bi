package http

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/charts"
)

// ---- helpers -----------------------------------------------------------------

func chartCreateBody(ctx context.Context, body *CreateChartJSONRequestBody) (charts.Chart, json.RawMessage) {
	visibility := charts.VisibilityPrivate
	if body.Visibility != nil {
		visibility = charts.Visibility(*body.Visibility)
	}
	// The spec is taken from the bytes as received, so an unknown field is
	// rejected by the planner instead of being dropped by the decoder.
	specRaw, _ := json.Marshal(body.QuerySpec)
	if raw, ok := rawField(ctx, "query_spec"); ok {
		specRaw = raw
	}
	return charts.Chart{
		Name:         body.Name,
		DataSourceID: body.DataSourceId.String(),
		VizType:      charts.VizType(body.VizType),
		Visibility:   visibility,
	}, json.RawMessage(specRaw)
}

func adminCheck(ctx context.Context, capability authz.Capability) bool {
	a, ok := ActorFromCtx(ctx)
	if !ok {
		return false
	}
	return authz.Can(capability, authz.Actor{ID: a.ID, Role: a.Role})
}

var _ = http.StatusOK

// ---- handlers -----------------------------------------------------------------

// ListCharts implements GET /charts.
func (s *Server) ListCharts(ctx context.Context, request ListChartsRequestObject) (ListChartsResponseObject, error) {
	page, pageSize := pageParams(request.Params.Page, request.Params.PageSize)
	list, err := s.svc.Charts.List(ctx, actorSafe(ctx), page, pageSize)
	if err != nil {
		return nil, fail(err)
	}
	items := make([]ChartSummary, 0, len(list.Items))
	for _, c := range list.Items {
		items = append(items, ChartSummary{
			Id:           openapiUUID(c.Chart.ID),
			OwnerId:      openapiUUID(c.Chart.OwnerID),
			Name:         c.Chart.Name,
			DataSourceId: openapiUUID(c.Chart.DataSourceID),
			VizType:      ChartSummaryVizType(c.Chart.VizType),
			Visibility:   ChartSummaryVisibility(c.Chart.Visibility),
			CreatedAt:    c.Chart.CreatedAt,
			UpdatedAt:    c.Chart.UpdatedAt,
		})
	}
	return ListCharts200JSONResponse(ChartList{
		Items:    items,
		Page:     page,
		PageSize: pageSize,
		Total:    int(list.Total),
	}), nil
}

// CreateChart implements POST /charts.
// CreateChart implements POST /charts.
func (s *Server) CreateChart(ctx context.Context, request CreateChartRequestObject) (CreateChartResponseObject, error) {
	if !adminCheck(ctx, authz.ChartCreate) {
		return nil, &httpError{status: http.StatusForbidden, code: "forbidden", message: "chart creation requires editor role"}
	}
	c, spec := chartCreateBody(ctx, request.Body)
	vizConfig := json.RawMessage("{}")
	if request.Body.VizConfig != nil {
		if raw, merr := json.Marshal(*request.Body.VizConfig); merr == nil {
			vizConfig = json.RawMessage(raw)
		}
	}
	created, err := s.svc.Charts.Create(ctx, actorSafe(ctx), c, spec, vizConfig)
	if err != nil {
		return nil, fail(err)
	}
	payload, cerr := toAPIChartFull(created)
	if cerr != nil {
		return nil, fail(cerr)
	}
	return CreateChart201JSONResponse(payload), nil
}

// GetChart implements GET /charts/{id}.
func (s *Server) GetChart(ctx context.Context, request GetChartRequestObject) (GetChartResponseObject, error) {
	c, err := s.svc.Charts.Get(ctx, actorSafe(ctx), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	payload, cerr := toAPIChartFull(c)
	if cerr != nil {
		return nil, fail(cerr)
	}
	return GetChart200JSONResponse(payload), nil
}

// UpdateChart implements PATCH /charts/{id}.
func (s *Server) UpdateChart(ctx context.Context, request UpdateChartRequestObject) (UpdateChartResponseObject, error) {
	patch := charts.Patch{
		Name:       request.Body.Name,
		VizType:    nil,
		Visibility: nil,
	}
	if request.Body.VizType != nil {
		v := charts.VizType(*request.Body.VizType)
		patch.VizType = &v
	}
	if request.Body.Visibility != nil {
		v := charts.Visibility(*request.Body.Visibility)
		patch.Visibility = &v
	}
	var querySpec json.RawMessage
	if request.Body.QuerySpec != nil {
		if raw, ok := rawField(ctx, "query_spec"); ok {
			querySpec = raw
		} else if raw, merr := json.Marshal(*request.Body.QuerySpec); merr == nil {
			querySpec = json.RawMessage(raw)
		}
	}
	var vizConfig json.RawMessage
	if request.Body.VizConfig != nil {
		if raw, merr := json.Marshal(*request.Body.VizConfig); merr == nil {
			vizConfig = json.RawMessage(raw)
		}
	}
	updated, err := s.svc.Charts.Update(ctx, actorSafe(ctx), request.Id.String(), patch, querySpec, vizConfig)
	if err != nil {
		return nil, fail(err)
	}
	payload, cerr := toAPIChartFull(updated)
	if cerr != nil {
		return nil, fail(cerr)
	}
	return UpdateChart200JSONResponse(payload), nil
}

// DeleteChart implements DELETE /charts/{id}.
func (s *Server) DeleteChart(ctx context.Context, request DeleteChartRequestObject) (DeleteChartResponseObject, error) {
	if err := s.svc.Charts.Delete(ctx, actorSafe(ctx), request.Id.String()); err != nil {
		return nil, fail(err)
	}
	return DeleteChart204Response{}, nil
}
