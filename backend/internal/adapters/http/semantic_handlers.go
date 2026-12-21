package http

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/semantic"
	"github.com/lumenbi/backend/internal/ports"
)

// All semantic handlers are admin-only (capability map in middleware_auth.go).

// GetSemanticWorkingSet implements the generated strict interface.
func (s *Server) GetSemanticWorkingSet(ctx context.Context, request GetSemanticWorkingSetRequestObject) (GetSemanticWorkingSetResponseObject, error) {
	set, err := s.svc.Semantic.LoadWorking(ctx, actorSafe(ctx), request.DsId.String())
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedModelSet(set)
	if err != nil {
		return nil, fail(err)
	}
	return GetSemanticWorkingSet200JSONResponse(payload), nil
}

// GenerateSemanticDraft implements the generated strict interface.
func (s *Server) GenerateSemanticDraft(ctx context.Context, request GenerateSemanticDraftRequestObject) (GenerateSemanticDraftResponseObject, error) {
	set, err := s.svc.Semantic.DraftFromSchema(ctx, actorSafe(ctx), request.DsId.String(), opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedModelSet(set)
	if err != nil {
		return nil, fail(err)
	}
	return GenerateSemanticDraft200JSONResponse(payload), nil
}

// PublishSemanticSet implements the generated strict interface.
func (s *Server) PublishSemanticSet(ctx context.Context, request PublishSemanticSetRequestObject) (PublishSemanticSetResponseObject, error) {
	published, err := s.svc.Semantic.Publish(ctx, actorSafe(ctx), request.DsId.String(), opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	// Publishing changes the compiled layer: cached query results are stale.
	s.svc.Query.InvalidateAll(ctx)
	payload, err := toGeneratedPublishedSet(published)
	if err != nil {
		return nil, fail(err)
	}
	return PublishSemanticSet201JSONResponse(payload), nil
}

// GetLatestSemanticVersion implements the generated strict interface.
func (s *Server) GetLatestSemanticVersion(ctx context.Context, request GetLatestSemanticVersionRequestObject) (GetLatestSemanticVersionResponseObject, error) {
	published, err := s.svc.Semantic.LoadPublished(ctx, request.DsId.String(), 0)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedPublishedSet(published)
	if err != nil {
		return nil, fail(err)
	}
	return GetLatestSemanticVersion200JSONResponse(payload), nil
}

// GetSemanticVersion implements the generated strict interface.
func (s *Server) GetSemanticVersion(ctx context.Context, request GetSemanticVersionRequestObject) (GetSemanticVersionResponseObject, error) {
	published, err := s.svc.Semantic.LoadPublished(ctx, request.DsId.String(), request.Number)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedPublishedSet(published)
	if err != nil {
		return nil, fail(err)
	}
	return GetSemanticVersion200JSONResponse(payload), nil
}

// ---- models -----------------------------------------------------------------

// CreateSemanticModel implements the generated strict interface.
func (s *Server) CreateSemanticModel(ctx context.Context, request CreateSemanticModelRequestObject) (CreateSemanticModelResponseObject, error) {
	created, err := s.svc.Semantic.CreateModel(ctx, actorSafe(ctx), semantic.Model{
		DataSourceID:   request.Body.DataSourceId.String(),
		Name:           request.Body.Name,
		TableSchema:    stringOr(request.Body.TableSchema, "public"),
		TableName:      request.Body.TableName,
		LabelEn:        deref(request.Body.LabelEn, ""),
		LabelFa:        deref(request.Body.LabelFa, ""),
		Description:    deref(request.Body.Description, ""),
		PrimaryKey:     deref(request.Body.PrimaryKey, ""),
		DefaultTimeDim: deref(request.Body.DefaultTimeDimension, ""),
	})
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedModel(created)
	if err != nil {
		return nil, fail(err)
	}
	return CreateSemanticModel201JSONResponse(payload), nil
}

// UpdateSemanticModel implements the generated strict interface.
func (s *Server) UpdateSemanticModel(ctx context.Context, request UpdateSemanticModelRequestObject) (UpdateSemanticModelResponseObject, error) {
	patch := ports.SemanticModelPatch{
		Name:           request.Body.Name,
		LabelEn:        request.Body.LabelEn,
		LabelFa:        request.Body.LabelFa,
		Description:    request.Body.Description,
		Hidden:         request.Body.Hidden,
		PrimaryKey:     request.Body.PrimaryKey,
		DefaultTimeDim: request.Body.DefaultTimeDimension,
	}
	updated, err := s.svc.Semantic.UpdateModel(ctx, actorSafe(ctx), request.Id.String(), patch)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedModel(updated)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateSemanticModel200JSONResponse(payload), nil
}

// DeleteSemanticModel implements the generated strict interface.
func (s *Server) DeleteSemanticModel(ctx context.Context, request DeleteSemanticModelRequestObject) (DeleteSemanticModelResponseObject, error) {
	if err := s.svc.Semantic.DeleteModel(ctx, actorSafe(ctx), request.Id.String()); err != nil {
		return nil, fail(err)
	}
	return DeleteSemanticModel204Response{}, nil
}

// ---- dimensions -----------------------------------------------------------------

// CreateSemanticDimension implements the generated strict interface.
func (s *Server) CreateSemanticDimension(ctx context.Context, request CreateSemanticDimensionRequestObject) (CreateSemanticDimensionResponseObject, error) {
	created, err := s.svc.Semantic.CreateDimension(ctx, actorSafe(ctx), semantic.Dimension{
		ModelID: request.Body.ModelId.String(),
		Name:    request.Body.Name,
		LabelEn: deref(request.Body.LabelEn, ""),
		LabelFa: deref(request.Body.LabelFa, ""),
		Type:    semantic.FieldType(request.Body.Type),
		Column:  request.Body.Column,
		Format:  deref(request.Body.Format, ""),
		Hidden:  boolOr(request.Body.Hidden, false),
	})
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedDimension(created)
	if err != nil {
		return nil, fail(err)
	}
	return CreateSemanticDimension201JSONResponse(payload), nil
}

// UpdateSemanticDimension implements the generated strict interface.
func (s *Server) UpdateSemanticDimension(ctx context.Context, request UpdateSemanticDimensionRequestObject) (UpdateSemanticDimensionResponseObject, error) {
	patch := ports.SemanticDimensionPatch{
		Name:    request.Body.Name,
		LabelEn: request.Body.LabelEn,
		LabelFa: request.Body.LabelFa,
		Column:  request.Body.Column,
		Format:  request.Body.Format,
		Hidden:  request.Body.Hidden,
	}
	if request.Body.Type != nil {
		t := semantic.FieldType(*request.Body.Type)
		patch.Type = &t
	}
	updated, err := s.svc.Semantic.UpdateDimension(ctx, actorSafe(ctx), request.Id.String(), patch)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedDimension(updated)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateSemanticDimension200JSONResponse(payload), nil
}

// DeleteSemanticDimension implements the generated strict interface.
func (s *Server) DeleteSemanticDimension(ctx context.Context, request DeleteSemanticDimensionRequestObject) (DeleteSemanticDimensionResponseObject, error) {
	if err := s.svc.Semantic.DeleteDimension(ctx, actorSafe(ctx), request.Id.String()); err != nil {
		return nil, fail(err)
	}
	return DeleteSemanticDimension204Response{}, nil
}

// ---- measures -----------------------------------------------------------------

// CreateSemanticMeasure implements the generated strict interface.
func (s *Server) CreateSemanticMeasure(ctx context.Context, request CreateSemanticMeasureRequestObject) (CreateSemanticMeasureResponseObject, error) {
	created, err := s.svc.Semantic.CreateMeasure(ctx, actorSafe(ctx), semantic.Measure{
		ModelID:  request.Body.ModelId.String(),
		Name:     request.Body.Name,
		LabelEn:  deref(request.Body.LabelEn, ""),
		LabelFa:  deref(request.Body.LabelFa, ""),
		Agg:      semantic.Aggregation(deref((*string)(request.Body.Agg), "")),
		Column:   deref(request.Body.Column, ""),
		Format:   deref((*string)(request.Body.Format), "number"),
		Decimals: derefInt(request.Body.Decimals, 2),
		Derived:  deref(request.Body.Derived, ""),
		Hidden:   boolOr(request.Body.Hidden, false),
	})
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedMeasure(created)
	if err != nil {
		return nil, fail(err)
	}
	return CreateSemanticMeasure201JSONResponse(payload), nil
}

// UpdateSemanticMeasure implements the generated strict interface.
func (s *Server) UpdateSemanticMeasure(ctx context.Context, request UpdateSemanticMeasureRequestObject) (UpdateSemanticMeasureResponseObject, error) {
	patch := ports.SemanticMeasurePatch{
		Name:     request.Body.Name,
		LabelEn:  request.Body.LabelEn,
		LabelFa:  request.Body.LabelFa,
		Column:   request.Body.Column,
		Format:   request.Body.Format,
		Decimals: request.Body.Decimals,
		Derived:  request.Body.Derived,
		Hidden:   request.Body.Hidden,
	}
	if request.Body.Agg != nil {
		a := semantic.Aggregation(*request.Body.Agg)
		patch.Agg = &a
	}
	updated, err := s.svc.Semantic.UpdateMeasure(ctx, actorSafe(ctx), request.Id.String(), patch)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedMeasure(updated)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateSemanticMeasure200JSONResponse(payload), nil
}

// DeleteSemanticMeasure implements the generated strict interface.
func (s *Server) DeleteSemanticMeasure(ctx context.Context, request DeleteSemanticMeasureRequestObject) (DeleteSemanticMeasureResponseObject, error) {
	if err := s.svc.Semantic.DeleteMeasure(ctx, actorSafe(ctx), request.Id.String()); err != nil {
		return nil, fail(err)
	}
	return DeleteSemanticMeasure204Response{}, nil
}

// ---- joins -----------------------------------------------------------------

// CreateSemanticJoin implements the generated strict interface.
func (s *Server) CreateSemanticJoin(ctx context.Context, request CreateSemanticJoinRequestObject) (CreateSemanticJoinResponseObject, error) {
	created, err := s.svc.Semantic.CreateJoin(ctx, actorSafe(ctx), semantic.Join{
		ModelID:     request.Body.ModelId.String(),
		ToModelID:   request.Body.ToModelId.String(),
		Type:        string(request.Body.Type),
		Cardinality: string(request.Body.Cardinality),
		FromColumn:  request.Body.FromColumn,
		ToColumn:    request.Body.ToColumn,
	})
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedJoin(created)
	if err != nil {
		return nil, fail(err)
	}
	return CreateSemanticJoin201JSONResponse(payload), nil
}

// UpdateSemanticJoin implements the generated strict interface.
func (s *Server) UpdateSemanticJoin(ctx context.Context, request UpdateSemanticJoinRequestObject) (UpdateSemanticJoinResponseObject, error) {
	updated, err := s.svc.Semantic.UpdateJoin(ctx, actorSafe(ctx), request.Id.String(), semantic.Join{
		Type:        string(request.Body.Type),
		Cardinality: string(request.Body.Cardinality),
		FromColumn:  request.Body.FromColumn,
		ToColumn:    request.Body.ToColumn,
	})
	if err != nil {
		return nil, fail(err)
	}
	payload, err := toGeneratedJoin(updated)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateSemanticJoin200JSONResponse(payload), nil
}

// DeleteSemanticJoin implements the generated strict interface.
func (s *Server) DeleteSemanticJoin(ctx context.Context, request DeleteSemanticJoinRequestObject) (DeleteSemanticJoinResponseObject, error) {
	if err := s.svc.Semantic.DeleteJoin(ctx, actorSafe(ctx), request.Id.String()); err != nil {
		return nil, fail(err)
	}
	return DeleteSemanticJoin204Response{}, nil
}
