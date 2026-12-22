package http

// Saved views (V2 §10.10): named, re-runnable QuerySpecs under the shared
// content rules. Handlers translate transport types and delegate to the
// service, which enforces ownership/visibility server-side.

import (
	"context"
	"encoding/json"

	"github.com/lumenbi/backend/internal/domain/savedview"
)

// ListSavedViews implements GET /saved-views.
func (s *Server) ListSavedViews(ctx context.Context, request ListSavedViewsRequestObject) (ListSavedViewsResponseObject, error) {
	actor := actorSafe(ctx)
	page, pageSize := pageParams(request.Params.Page, request.Params.PageSize)
	items, total, err := s.svc.SavedViews.List(ctx, actor, page, pageSize)
	if err != nil {
		return nil, fail(err)
	}
	out := make([]SavedView, 0, len(items))
	for _, entry := range items {
		out = append(out, toSavedViewAPI(entry.View))
	}
	return ListSavedViews200JSONResponse(SavedViewPage{
		Items: out, Page: page, PageSize: pageSize, Total: total,
	}), nil
}

// CreateSavedView implements POST /saved-views.
func (s *Server) CreateSavedView(ctx context.Context, request CreateSavedViewRequestObject) (CreateSavedViewResponseObject, error) {
	actor := actorSafe(ctx)
	spec, err := json.Marshal(request.Body.QuerySpec)
	if err != nil {
		return nil, fail(err)
	}
	visibility := ""
	if request.Body.Visibility != nil {
		visibility = string(*request.Body.Visibility)
	}
	created, err := s.svc.SavedViews.Create(ctx, actor,
		request.Body.DataSourceId.String(), request.Body.Name, visibility, string(spec))
	if err != nil {
		return nil, fail(err)
	}
	return CreateSavedView201JSONResponse(toSavedViewAPI(created)), nil
}

// GetSavedView implements GET /saved-views/{id}.
func (s *Server) GetSavedView(ctx context.Context, request GetSavedViewRequestObject) (GetSavedViewResponseObject, error) {
	view, err := s.svc.SavedViews.Get(ctx, actorSafe(ctx), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	return GetSavedView200JSONResponse(toSavedViewAPI(view)), nil
}

// UpdateSavedView implements PATCH /saved-views/{id}.
func (s *Server) UpdateSavedView(ctx context.Context, request UpdateSavedViewRequestObject) (UpdateSavedViewResponseObject, error) {
	actor := actorSafe(ctx)
	name, visibility := "", ""
	if request.Body.Name != nil {
		name = *request.Body.Name
	}
	if request.Body.Visibility != nil {
		visibility = string(*request.Body.Visibility)
	}
	spec := ""
	if request.Body.QuerySpec != nil {
		raw, err := json.Marshal(request.Body.QuerySpec)
		if err != nil {
			return nil, fail(err)
		}
		spec = string(raw)
	}
	updated, err := s.svc.SavedViews.Update(ctx, actor, request.Id.String(), name, visibility, spec)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateSavedView200JSONResponse(toSavedViewAPI(updated)), nil
}

// DeleteSavedView implements DELETE /saved-views/{id}.
func (s *Server) DeleteSavedView(ctx context.Context, request DeleteSavedViewRequestObject) (DeleteSavedViewResponseObject, error) {
	if err := s.svc.SavedViews.Delete(ctx, actorSafe(ctx), request.Id.String()); err != nil {
		return nil, fail(err)
	}
	return DeleteSavedView204Response{}, nil
}

// DuplicateSavedView implements POST /saved-views/{id}/duplicate.
func (s *Server) DuplicateSavedView(ctx context.Context, request DuplicateSavedViewRequestObject) (DuplicateSavedViewResponseObject, error) {
	duplicate, err := s.svc.SavedViews.Duplicate(ctx, actorSafe(ctx), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	return DuplicateSavedView201JSONResponse(toSavedViewAPI(duplicate)), nil
}

func toSavedViewAPI(v savedview.SavedView) SavedView {
	spec := map[string]any{}
	if len(v.Spec) > 0 {
		_ = json.Unmarshal(v.Spec, &spec)
	}
	return SavedView{
		Id:           openapiUUID(v.ID),
		OwnerId:      openapiUUID(v.OwnerID),
		Name:         v.Name,
		DataSourceId: openapiUUID(v.DataSourceID),
		QuerySpec:    spec,
		Visibility:   SavedViewVisibility(v.Visibility),
		Version:      v.Version,
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
}
