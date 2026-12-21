package http

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5/middleware"
)

// ErrorEnvelope is the one and only error shape used by every non-2xx
// response. It is deliberately hand-written (not generated): Phase 0's spec
// has no endpoint-level error responses yet, so oapi-codegen emits no Error
// schema; names are distinct from generated types so both can coexist once
// endpoints declare them — the wire format is identical.
type ErrorEnvelope struct {
	Code      string           `json:"code"`
	Message   string           `json:"message"`
	Details   []ErrorDetailDTO `json:"details"`
	RequestID string           `json:"request_id"`
}

// ErrorDetailDTO is one machine-readable entry of the details array.
type ErrorDetailDTO struct {
	Loc []string `json:"loc,omitempty"`
	Msg string   `json:"msg"`
	// Type is one of "string", "integer" or "list".
	Type string `json:"type,omitempty"`
	// Value is the structured fact itself, when there is one.
	Value any `json:"value,omitempty"`
}

// writeError emits the error envelope. Internal details never leak; pass a
// safe, translatable message.
func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, details ...ErrorDetailDTO) {
	env := ErrorEnvelope{
		Code:      code,
		Message:   message,
		Details:   details,
		RequestID: middleware.GetReqID(r.Context()),
	}
	if env.Details == nil {
		env.Details = []ErrorDetailDTO{}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(env)
}
