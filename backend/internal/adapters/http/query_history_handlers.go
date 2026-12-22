package http

// Query history (V2 §10.9): structured execution records, scoped
// server-side — callers see their own rows, administrators see everyone's.

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/ports"
)

// ListQueryHistory implements GET /query-history.
func (s *Server) ListQueryHistory(ctx context.Context, request ListQueryHistoryRequestObject) (ListQueryHistoryResponseObject, error) {
	actor, err := actorFrom(ctx)
	if err != nil {
		return nil, fail(err)
	}
	page, pageSize := pageParams(request.Params.Page, request.Params.PageSize)
	var userID string
	if request.Params.UserId != nil {
		userID = request.Params.UserId.String()
	}
	result, err := s.svc.History.List(ctx, authz.Actor{ID: actor.ID, Role: actor.Role}, userID, derefStatusParam(request.Params.Status), page, pageSize)
	if err != nil {
		return nil, fail(err)
	}
	items := make([]QueryHistoryItem, 0, len(result.Items))
	for _, e := range result.Items {
		items = append(items, toQueryHistoryItem(e))
	}
	return ListQueryHistory200JSONResponse(QueryHistoryPage{
		Items:    items,
		Page:     result.Page,
		PageSize: result.PageSize,
		Total:    result.Total,
	}), nil
}

func derefStatusParam(v *ListQueryHistoryParamsStatus) string {
	if v == nil {
		return ""
	}
	return string(*v)
}

func toQueryHistoryItem(e ports.QueryHistoryEntry) QueryHistoryItem {
	item := QueryHistoryItem{
		Id:             openapiUUID(e.ID),
		UserEmail:      e.UserEmail,
		DataSourceId:   openapiUUID(e.DataSourceID),
		DataSourceName: e.DataSourceName,
		ModelName:      e.ModelName,
		SpecHash:       e.SpecHash,
		Status:         e.Status,
		DurationMs:     int(e.DurationMS),
		Rows:           e.Rows,
		Cached:         e.Cached,
		CreatedAt:      e.CreatedAt,
		UserId:         nullableUUID(e.UserID),
	}
	if e.PolicyVersion != "" {
		pv := e.PolicyVersion
		item.PolicyVersion = &pv
	}
	return item
}
