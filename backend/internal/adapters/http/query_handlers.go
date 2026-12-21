package http

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/querying"
)

// specFromRequest reads the spec from the request's captured body and parses
// it strictly. The generated decoder has already read the body and dropped
// any unknown field, so strictness is only possible on the bytes as
// received; when they are not available the typed struct is used.
func specFromRequest(ctx context.Context, typed any) (querying.Spec, error) {
	if raw, ok := rawField(ctx, "spec"); ok {
		return querying.ParseQuerySpec(raw)
	}
	raw, err := json.Marshal(typed)
	if err != nil {
		return querying.Spec{}, err
	}
	return querying.ParseQuerySpec(raw)
}

// RunQuery implements POST /query/run. A rejected spec is a typed 400 (or
// 403); a statement that fails against the data source returns 200 with
// ok:false and a scrubbed message; anything else is a generic error.
func (s *Server) RunQuery(ctx context.Context, request RunQueryRequestObject) (RunQueryResponseObject, error) {
	spec, err := specFromRequest(ctx, request.Body.Spec)
	if err != nil {
		return nil, fail(err)
	}
	result, runErr := s.svc.Query.Run(ctx, actorSafe(ctx), request.Body.DataSourceId.String(), spec, opFromCtx(ctx).meta)
	if runErr != nil {
		var exec *app.ExecutionError
		switch {
		case querying.IsPlanError(runErr):
			return nil, fail(runErr)
		case errors.As(runErr, &exec):
			msg := exec.Message
			return RunQuery200JSONResponse(QueryRunResponse{
				Ok:         false,
				Columns:    []QueryColumn{},
				Rows:       [][]any{},
				RowCount:   0,
				Truncated:  false,
				DurationMs: 0,
				Cached:     false,
				Error:      &msg,
			}), nil
		default:
			return nil, fail(runErr)
		}
	}
	payload, err := jsonRoundtrip[*app.QueryResult, QueryRunResponse](result)
	if err != nil {
		return nil, fail(err)
	}
	payload.Ok = true // success path; ok:false only for execution failures
	return RunQuery200JSONResponse(payload), nil
}

// ValidateQuery implements POST /query/validate (no execution).
func (s *Server) ValidateQuery(ctx context.Context, request ValidateQueryRequestObject) (ValidateQueryResponseObject, error) {
	spec, err := specFromRequest(ctx, request.Body.Spec)
	if err != nil {
		return nil, fail(err)
	}
	validation, err := s.svc.Query.ValidateSpec(ctx, actorSafe(ctx), request.Body.DataSourceId.String(), spec)
	if err != nil {
		return nil, fail(err)
	}
	cols := make([]QueryColumn, 0, len(validation.Columns))
	for _, c := range validation.Columns {
		cols = append(cols, QueryColumn{Name: c.Name, Type: c.Type})
	}
	payload := SpecValidation{Ok: validation.OK, Columns: cols, Warnings: validation.Warnings}
	if payload.Warnings == nil {
		payload.Warnings = []string{}
	}
	if validation.Code != "" {
		code, message := validation.Code, validation.Message
		payload.Code, payload.Message = &code, &message
	}
	if generated := generatedDetails(validation.Details); len(generated) > 0 {
		payload.Details = &generated
	}
	return ValidateQuery200JSONResponse(payload), nil
}

// generatedDetails renders planning details in the wire schema.
func generatedDetails(details []querying.ErrorDetail) []ErrorDetail {
	out := make([]ErrorDetail, 0, len(details))
	for _, d := range details {
		loc, typ := []string{d.Key}, detailType(d.Value)
		out = append(out, ErrorDetail{Loc: &loc, Msg: renderDetail(d.Value), Type: &typ, Value: d.Value})
	}
	return out
}

// ExplainQuery implements POST /query/explain: the logical plan and its SQL,
// never a result.
func (s *Server) ExplainQuery(ctx context.Context, request ExplainQueryRequestObject) (ExplainQueryResponseObject, error) {
	spec, err := specFromRequest(ctx, request.Body.Spec)
	if err != nil {
		return nil, fail(err)
	}
	estimate := request.Body.Estimate != nil && *request.Body.Estimate
	explanation, err := s.svc.Query.Explain(ctx, actorSafe(ctx), request.Body.DataSourceId.String(), spec, estimate, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[*app.QueryExplanation, QueryExplainResponse](explanation)
	if err != nil {
		return nil, fail(err)
	}
	payload.Ok = true
	return ExplainQuery200JSONResponse(payload), nil
}
