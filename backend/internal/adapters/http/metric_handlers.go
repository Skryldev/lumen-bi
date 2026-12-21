package http

import (
	"context"
	"net/http"

	"github.com/lumenbi/backend/internal/domain/metrics"
)

// metricBody is the strict shape of a create or an update request.
type metricBody struct {
	Name        *string `json:"name"`
	ModelID     *string `json:"model_id"`
	LabelEn     *string `json:"label_en"`
	LabelFa     *string `json:"label_fa"`
	Description *string `json:"description"`
	Formula     *string `json:"formula"`
	Format      *string `json:"format"`
	Unit        *string `json:"unit"`
	Decimals    *int    `json:"decimals"`
}

func decodeMetricBody(ctx context.Context) (*metricBody, error) {
	raw, ok := rawBody(ctx)
	if !ok {
		return nil, &httpError{status: http.StatusBadRequest, code: "validation_failed", message: "a JSON body is required"}
	}
	var body metricBody
	if err := strictJSON(raw, &body); err != nil {
		return nil, err
	}
	return &body, nil
}

func metricOf(body *metricBody, dataSourceID string) metrics.Metric {
	m := metrics.Metric{DataSourceID: dataSourceID}
	if body.Name != nil {
		m.Name = *body.Name
	}
	if body.ModelID != nil {
		m.ModelID = *body.ModelID
	}
	if body.LabelEn != nil {
		m.LabelEn = *body.LabelEn
	}
	if body.LabelFa != nil {
		m.LabelFa = *body.LabelFa
	}
	if body.Description != nil {
		m.Description = *body.Description
	}
	if body.Formula != nil {
		m.Formula = *body.Formula
	}
	if body.Format != nil {
		m.Format = metrics.Format(*body.Format)
	}
	if body.Unit != nil {
		m.Unit = *body.Unit
	}
	if body.Decimals != nil {
		m.Decimals = *body.Decimals
	}
	return m
}

// ListMetrics implements GET /datasources/{id}/metrics (catalog readers).
func (s *Server) ListMetrics(ctx context.Context, request ListMetricsRequestObject) (ListMetricsResponseObject, error) {
	items, err := s.svc.Metrics.List(ctx, actorSafe(ctx), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[metricList, MetricList](metricList{DataSourceID: request.Id.String(), Items: items})
	if err != nil {
		return nil, fail(err)
	}
	return ListMetrics200JSONResponse(payload), nil
}

type metricList struct {
	DataSourceID string           `json:"data_source_id"`
	Items        []metrics.Metric `json:"items"`
}

// CreateMetric implements POST /datasources/{id}/metrics (admin).
func (s *Server) CreateMetric(ctx context.Context, request CreateMetricRequestObject) (CreateMetricResponseObject, error) {
	body, err := decodeMetricBody(ctx)
	if err != nil {
		return nil, fail(err)
	}
	created, err := s.svc.Metrics.Create(ctx, actorSafe(ctx), metricOf(body, request.Id.String()), opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[metrics.Metric, Metric](created)
	if err != nil {
		return nil, fail(err)
	}
	return CreateMetric201JSONResponse(payload), nil
}

// UpdateMetric implements PATCH /metrics/{id} (admin).
func (s *Server) UpdateMetric(ctx context.Context, request UpdateMetricRequestObject) (UpdateMetricResponseObject, error) {
	body, err := decodeMetricBody(ctx)
	if err != nil {
		return nil, fail(err)
	}
	next := metricOf(body, "")
	next.ID = request.Id.String()
	updated, err := s.svc.Metrics.Update(ctx, actorSafe(ctx), request.Id.String(), next, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[metrics.Metric, Metric](updated)
	if err != nil {
		return nil, fail(err)
	}
	return UpdateMetric200JSONResponse(payload), nil
}

// PublishMetric implements POST /metrics/{id}/publish (admin).
func (s *Server) PublishMetric(ctx context.Context, request PublishMetricRequestObject) (PublishMetricResponseObject, error) {
	published, err := s.svc.Metrics.Publish(ctx, actorSafe(ctx), request.Id.String(), opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[metrics.Metric, Metric](published)
	if err != nil {
		return nil, fail(err)
	}
	return PublishMetric200JSONResponse(payload), nil
}

// DeleteMetric implements DELETE /metrics/{id} (admin).
func (s *Server) DeleteMetric(ctx context.Context, request DeleteMetricRequestObject) (DeleteMetricResponseObject, error) {
	if err := s.svc.Metrics.Delete(ctx, actorSafe(ctx), request.Id.String(), opFromCtx(ctx).meta); err != nil {
		return nil, fail(err)
	}
	return DeleteMetric204Response{}, nil
}
