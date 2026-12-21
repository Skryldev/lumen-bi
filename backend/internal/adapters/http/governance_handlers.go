package http

import (
	"context"
	"encoding/json"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/governance"
	"github.com/lumenbi/backend/internal/domain/querying"
)

// policyBody is the strict shape of a create or an update request. It is
// parsed from the bytes as received: an unknown field is rejected, not
// dropped, and value keeps whatever JSON type the administrator sent.
type policyBody struct {
	Name    *string          `json:"name"`
	Kind    *string          `json:"kind"`
	Role    *string          `json:"role"`
	UserID  *string          `json:"user_id"`
	Field   *string          `json:"field"`
	Op      *string          `json:"op"`
	Value   *json.RawMessage `json:"value"`
	Hidden  *[]string        `json:"hidden"`
	Enabled *bool            `json:"enabled"`
}

func decodePolicyBody(ctx context.Context) (*policyBody, error) {
	raw, ok := rawBody(ctx)
	if !ok {
		return nil, &httpError{status: 400, code: "validation_failed", message: "a JSON body is required"}
	}
	var body policyBody
	if err := strictJSON(raw, &body); err != nil {
		return nil, err
	}
	return &body, nil
}

// valueOf decodes the bound value of a row rule. Numbers become float64,
// exactly as they do in a QuerySpec read from a request or from storage.
func valueOf(raw json.RawMessage) (any, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, &querying.PlanError{Code: querying.CodeInvalidSpec, Message: "value must be one JSON value", Details: nil}
	}
	return v, nil
}

func createPolicyOf(body *policyBody) (governance.Policy, error) {
	policy := governance.Policy{}
	if body.Name != nil {
		policy.Name = *body.Name
	}
	if body.Kind != nil {
		policy.Kind = governance.Kind(*body.Kind)
	}
	if body.Role != nil {
		policy.Role = *body.Role
	}
	if body.UserID != nil {
		policy.UserID = *body.UserID
	}
	if body.Field != nil {
		policy.Field = *body.Field
	}
	if body.Op != nil {
		policy.Op = *body.Op
	}
	if body.Hidden != nil {
		policy.Hidden = *body.Hidden
	}
	if body.Value != nil {
		value, err := valueOf(*body.Value)
		if err != nil {
			return policy, err
		}
		policy.Value = value
	}
	return policy, nil
}

func patchOf(body *policyBody) (governance.Patch, error) {
	patch := governance.Patch{
		Name: body.Name, Role: body.Role, UserID: body.UserID,
		Field: body.Field, Op: body.Op, Hidden: body.Hidden, Enabled: body.Enabled,
	}
	if body.Value != nil {
		value, err := valueOf(*body.Value)
		if err != nil {
			return patch, err
		}
		patch.Value = &value
	}
	return patch, nil
}

// ListDataPolicies implements GET /datasources/{id}/policies (admin).
func (s *Server) ListDataPolicies(ctx context.Context, request ListDataPoliciesRequestObject) (ListDataPoliciesResponseObject, error) {
	set, err := s.svc.Governance.List(ctx, actorSafe(ctx), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[*app.PolicySet, DataPolicySet](set)
	if err != nil {
		return nil, fail(err)
	}
	return ListDataPolicies200JSONResponse(payload), nil
}

// CreateDataPolicy implements POST /datasources/{id}/policies (admin).
func (s *Server) CreateDataPolicy(ctx context.Context, request CreateDataPolicyRequestObject) (CreateDataPolicyResponseObject, error) {
	body, err := decodePolicyBody(ctx)
	if err != nil {
		return nil, fail(err)
	}
	policy, err := createPolicyOf(body)
	if err != nil {
		return nil, fail(err)
	}
	view, err := s.svc.Governance.Create(ctx, actorSafe(ctx), request.Id.String(), policy, body.Enabled, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[*governance.View, DataPolicy](view)
	if err != nil {
		return nil, fail(err)
	}
	return CreateDataPolicy201JSONResponse(payload), nil
}

// GetEffectivePolicies implements GET /datasources/{id}/policies/effective (admin).
func (s *Server) GetEffectivePolicies(ctx context.Context, request GetEffectivePoliciesRequestObject) (GetEffectivePoliciesResponseObject, error) {
	effective, err := s.svc.Governance.Effective(ctx, actorSafe(ctx), request.Id.String(), request.Params.UserId.String())
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[*governance.Effective, EffectivePolicies](effective)
	if err != nil {
		return nil, fail(err)
	}
	return GetEffectivePolicies200JSONResponse(payload), nil
}

// UpdateDataPolicy implements PATCH /policies/{id} (admin).
func (s *Server) UpdateDataPolicy(ctx context.Context, request UpdateDataPolicyRequestObject) (UpdateDataPolicyResponseObject, error) {
	body, err := decodePolicyBody(ctx)
	if err != nil {
		return nil, fail(err)
	}
	patch, err := patchOf(body)
	if err != nil {
		return nil, fail(err)
	}
	view, err := s.svc.Governance.Update(ctx, actorSafe(ctx), request.Id.String(), patch, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[*governance.View, DataPolicy](view)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateDataPolicy200JSONResponse(payload), nil
}

// DeleteDataPolicy implements DELETE /policies/{id} (admin).
func (s *Server) DeleteDataPolicy(ctx context.Context, request DeleteDataPolicyRequestObject) (DeleteDataPolicyResponseObject, error) {
	if err := s.svc.Governance.Delete(ctx, actorSafe(ctx), request.Id.String(), opFromCtx(ctx).meta); err != nil {
		return nil, fail(err)
	}
	return DeleteDataPolicy204Response{}, nil
}
