package http

import (
	"context"
	"net/http"

	"github.com/lumenbi/backend/internal/domain/lineage"
)

// GetLineageGraph implements GET /lineage/{kind}/{id} (catalog readers).
func (s *Server) GetLineageGraph(ctx context.Context, request GetLineageGraphRequestObject) (GetLineageGraphResponseObject, error) {
	if s.svc.Lineage == nil {
		return nil, &httpError{status: http.StatusNotFound, code: "not_found", message: "lineage is not available"}
	}
	graph, err := s.svc.Lineage.Graph(ctx, actorSafe(ctx), string(request.Kind), request.Id.String())
	if err != nil {
		return nil, fail(err)
	}
	payload, err := jsonRoundtrip[*lineage.Graph, LineageGraph](graph)
	if err != nil {
		return nil, fail(err)
	}
	return GetLineageGraph200JSONResponse(payload), nil
}
