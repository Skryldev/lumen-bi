package http

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/querying"
)

// ---- share management handlers -------------------------------------------------

// ListShareLinks implements GET /dashboards/{id}/share.
func (s *Server) ListShareLinks(ctx context.Context, request ListShareLinksRequestObject) (ListShareLinksResponseObject, error) {
	links, err := s.svc.Shares.List(ctx, actorSafe(ctx), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	items := make([]ShareLink, 0, len(links))
	for _, l := range links {
		items = append(items, ShareLink{
			Id:          openapiUUID(l.ID),
			DashboardId: openapiUUID(l.DashboardID),
			ExpiresAt:   l.ExpiresAt,
			RevokedAt:   l.RevokedAt,
			CreatedAt:   l.CreatedAt,
		})
	}
	return ListShareLinks200JSONResponse(ShareLinkList{Items: items}), nil
}

// CreateShareLink implements POST /dashboards/{id}/share.
func (s *Server) CreateShareLink(ctx context.Context, request CreateShareLinkRequestObject) (CreateShareLinkResponseObject, error) {
	in := app.CreateInput{DashboardID: request.Id.String()}
	if request.Body.ExpiresInHours != nil && *request.Body.ExpiresInHours > 0 {
		in.ExpiresIn = hours(*request.Body.ExpiresInHours)
	}
	raw, link, err := s.svc.Shares.Create(ctx, actorSafe(ctx), in, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	var expiresAt *time.Time
	if link.ExpiresAt != nil {
		t := link.ExpiresAt.UTC()
		expiresAt = &t
	}
	return CreateShareLink201JSONResponse(ShareLinkCreated{
		Id:        openapiUUID(link.ID),
		Token:     raw,
		UrlPath:   "/public/" + raw,
		ExpiresAt: expiresAt,
	}), nil
}

// RevokeShareLink implements DELETE /share/{link_id}.
func (s *Server) RevokeShareLink(ctx context.Context, request RevokeShareLinkRequestObject) (RevokeShareLinkResponseObject, error) {
	if err := s.svc.Shares.Revoke(ctx, actorSafe(ctx), request.LinkId.String(), opFromCtx(ctx).meta); err != nil {
		return nil, fail(err)
	}
	return RevokeShareLink204Response{}, nil
}

// ---- public boundary handlers ----------------------------------------------------

// GetPublicDashboard implements GET /public/dashboards/{token}.
func (s *Server) GetPublicDashboard(ctx context.Context, request GetPublicDashboardRequestObject) (GetPublicDashboardResponseObject, error) {
	full, err := s.svc.Shares.DashboardForToken(ctx, request.Token, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	// Enrich chart cards with their viz type + spec for the public renderer.
	cards := make([]PublicCard, 0, len(full.Cards))
	for _, c := range full.Cards {
		var vizType, querySpec *string
		if c.Kind == "chart" && c.ChartID != "" {
			if chartWithSpec, gerr := s.svc.Charts.GetByIDForShare(ctx, c.ChartID); gerr == nil {
				vt := string(chartWithSpec.Chart.VizType)
				vizType = &vt
				if spec := string(chartWithSpec.QuerySpec); spec != "" && spec != "null" {
					querySpec = &spec
				}
			}
		}
		var chartID *string
		if c.ChartID != "" {
			v := c.ChartID
			chartID = &v
		}
		text := c.Text
		kind := PublicCardKind(c.Kind)
		position := c.Position
		overrides := c.Overrides
		var querySpecMap *map[string]any
		if querySpec != nil {
			var m map[string]any
			if json.Unmarshal([]byte(*querySpec), &m) == nil {
				querySpecMap = &m
			}
		}
		cards = append(cards, PublicCard{
			Id:        openapiUUID(c.ID),
			ChartId:   chartID,
			Kind:      kind,
			Position:  &position,
			Overrides: &overrides,
			Text:      &text,
			VizType:   vizType,
			QuerySpec: querySpecMap,
		})
	}
	var layoutAny []any
	_ = json.Unmarshal(full.Layout, &layoutAny)
	var filtersAny []any
	_ = json.Unmarshal(full.Filters, &filtersAny)
	var settingsAny map[string]any
	_ = json.Unmarshal(full.Settings, &settingsAny)
	if layoutAny == nil {
		layoutAny = []any{}
	}
	if filtersAny == nil {
		filtersAny = []any{}
	}
	if settingsAny == nil {
		settingsAny = map[string]any{}
	}
	return GetPublicDashboard200JSONResponse(PublicDashboard{
		Id:       openapiUUID(full.Dashboard.ID),
		Name:     full.Dashboard.Name,
		Layout:   layoutAny,
		Filters:  filtersAny,
		Settings: settingsAny,
		Cards:    cards,
	}), nil
}

// RunPublicCardQuery implements POST /public/query. The spec comes from the
// dashboard's own stored card — the caller cannot inject a spec.
func (s *Server) RunPublicCardQuery(ctx context.Context, request RunPublicCardQueryRequestObject) (RunPublicCardQueryResponseObject, error) {
	full, err := s.svc.Shares.DashboardForToken(ctx, request.Body.Token, opFromCtx(ctx).meta)
	if err != nil {
		return nil, fail(err)
	}
	// Find the card and its chart within THIS dashboard only.
	var card *struct {
		ChartID string
	}
	for _, c := range full.Cards {
		if c.ID == request.Body.CardId.String() && c.Kind == "chart" && c.ChartID != "" {
			chartID := c.ChartID
			card = &struct{ ChartID string }{ChartID: chartID}
			break
		}
	}
	if card == nil {
		return nil, &httpError{status: http.StatusNotFound, code: "not_found", message: "card not found in this dashboard"}
	}
	chartWithSpec, gerr := s.svc.Charts.GetByIDForShare(ctx, card.ChartID)
	if gerr != nil {
		return nil, fail(gerr)
	}
	// The stored spec is parsed strictly: it must be exactly what the
	// planner accepts, nothing more.
	spec, err := querying.ParseQuerySpec(chartWithSpec.QuerySpec)
	if err != nil {
		return nil, fail(err)
	}
	// Public card query: dashboard-level filter overrides merge onto stored filters.
	if request.Body.FilterOverrides != nil {
		if err := applyPublicOverrides(&spec, *request.Body.FilterOverrides); err != nil {
			return nil, fail(err)
		}
	}

	// The link exposes what its owner may see: the owner's policies apply.
	result, runErr := s.svc.Query.RunShared(ctx, full.Dashboard.OwnerID, full.ShareLinkID, chartWithSpec.Chart.DataSourceID, spec, opFromCtx(ctx).meta)
	if runErr != nil {
		var exec *app.ExecutionError
		switch {
		case querying.IsPlanError(runErr):
			return nil, fail(runErr)
		case errors.As(runErr, &exec):
			msg := exec.Message
			return RunPublicCardQuery200JSONResponse(QueryRunResponse{
				Ok: false, Columns: []QueryColumn{}, Rows: [][]any{}, Error: &msg,
			}), nil
		default:
			return nil, fail(runErr)
		}
	}
	payload, perr := jsonRoundtrip[*app.QueryResult, QueryRunResponse](result)
	if perr != nil {
		return nil, fail(perr)
	}
	payload.Ok = true
	return RunPublicCardQuery200JSONResponse(payload), nil
}

// applyPublicOverrides merges dashboard-global filter values onto a stored
// spec. An override replaces the value of the filter on the same field, or
// adds one; it can narrow a query but never remove a filter. A list value
// filters with IN, anything else with equality.
func applyPublicOverrides(spec *querying.Spec, overrides map[string]any) error {
	fields := make([]string, 0, len(overrides))
	for field := range overrides {
		fields = append(fields, field)
	}
	sort.Strings(fields) // the spec is normalized later; keep this stable anyway
	for _, field := range fields {
		value := overrides[field]
		if !querying.ValidFieldRef(field) {
			return &querying.PlanError{Code: querying.CodeInvalidSpec, Message: fmt.Sprintf("filter override %q is not a valid field reference", field)}
		}
		op := querying.OpEq
		if list, ok := value.([]any); ok {
			op = querying.OpIn
			if len(list) == 0 {
				return &querying.PlanError{Code: querying.CodeInvalidSpec, Message: fmt.Sprintf("filter override %q must not be an empty list", field)}
			}
		}
		replaced := false
		for i := range spec.Filters {
			if spec.Filters[i].Field == field {
				spec.Filters[i].Op, spec.Filters[i].Value = op, value
				replaced = true
			}
		}
		if !replaced {
			spec.Filters = append(spec.Filters, querying.FilterSpec{Field: field, Op: op, Value: value})
		}
	}
	return nil
}

// ---- CSV export -----------------------------------------------------------------

// ExportCsv implements POST /exports/csv (streaming text/csv).
func (s *Server) ExportCsv(ctx context.Context, request ExportCsvRequestObject) (ExportCsvResponseObject, error) {
	// Export is a distinct capability from running a query: enforce it here
	// rather than relying on the query path's own check (ADR-0013).
	actor, ok := ActorFromCtx(ctx)
	if !ok || !authz.Decide(authz.ResourceExport, authz.ActionRun, authz.Actor{ID: actor.ID, Role: actor.Role}, authz.NotApplicable) {
		return nil, &httpError{status: http.StatusForbidden, code: "forbidden", message: "export capability required"}
	}
	spec, err := specFromRequest(ctx, request.Body.Spec)
	if err != nil {
		return nil, fail(err)
	}
	result, runErr := s.svc.Query.Run(ctx, actorSafe(ctx), request.Body.DataSourceId.String(), spec, opFromCtx(ctx).meta)
	if runErr != nil {
		return nil, fail(runErr) // a rejected spec is a typed 400; anything else a generic error
	}

	var sb strings.Builder
	w := csv.NewWriter(&sb)
	header := make([]string, 0, len(result.Columns))
	for _, col := range result.Columns {
		header = append(header, csvCell(querying.SanitizeCSVCell(col.Name)))
	}
	_ = w.Write(header)
	for _, row := range result.Rows {
		record := make([]string, 0, len(row))
		for _, v := range row {
			record = append(record, csvValue(v))
		}
		if err := w.Write(record); err != nil {
			return nil, fail(err)
		}
	}
	w.Flush()
	body := sb.String()
	return ExportCsv200TextcsvResponse{Body: strings.NewReader(body), ContentLength: int64(len(body))}, nil
}

func hours(n int) time.Duration {
	return time.Duration(n) * time.Hour
}

// csvCell applies RFC 4180 quoting.
func csvCell(v string) string {
	if strings.ContainsAny(v, ",\"\n\r") {
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	}
	return v
}

// csvValue renders one result cell: text values are sanitized against
// spreadsheet formula injection, other types are rendered as-is.
func csvValue(v any) string {
	if text, isString := v.(string); isString {
		return csvCell(querying.SanitizeCSVCell(text))
	}
	return csvCell(scalarToString(v))
}

// scalarToString renders result values for CSV (Latin digits via fmt).
func scalarToString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", t)
	}
}
