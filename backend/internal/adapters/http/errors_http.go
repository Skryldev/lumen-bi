package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/querying"
	"github.com/lumenbi/backend/internal/ports"
)

// appErrorToStatus maps service errors onto HTTP status + stable codes.
func appErrorToStatus(err error) (int, string, string) {
	switch {
	case errors.Is(err, app.ErrUnauthorized):
		return http.StatusUnauthorized, "unauthorized", "invalid credentials or session"
	case errors.Is(err, app.ErrForbidden):
		return http.StatusForbidden, "forbidden", "not permitted"
	case errors.Is(err, app.ErrConflict):
		return http.StatusConflict, "conflict", "request conflicts with current state"
	case errors.Is(err, app.ErrRateLimited):
		return http.StatusTooManyRequests, "rate_limited", "too many attempts; slow down"
	case errors.Is(err, app.ErrValidation):
		return http.StatusBadRequest, "validation_failed", err.Error()
	case errors.Is(err, ports.ErrNotFound):
		return http.StatusNotFound, "not_found", "resource not found"
	default:
		return http.StatusInternalServerError, "internal_error", "internal server error"
	}
}

// httpError carries an API error through the strict handler's error path so
// the ResponseErrorHandlerFunc can emit the correct envelope.
type httpError struct {
	status  int
	code    string
	message string
	details []ErrorDetailDTO
	// cause is the service error behind an internal one. It is logged, never
	// sent.
	cause error
}

func (e *httpError) Error() string { return e.message }

// fail converts any service error into an httpError.
//
// A planning failure keeps its own code: the client branches on it (the
// error of an ambiguous join path carries the candidates, an exceeded budget
// carries the figure). FORBIDDEN and RESTRICTED_FIELD are authorization
// decisions, not malformed requests, and are 403. POLICY_BROKEN is a
// misconfiguration the requester cannot fix, and is a 500. Every other
// planning code is a 400.
func fail(err error) error {
	var pe *querying.PlanError
	if errors.As(err, &pe) {
		status, code := http.StatusBadRequest, string(pe.Code)
		cause := error(nil)
		switch pe.Code {
		case querying.CodeForbidden:
			status, code = http.StatusForbidden, "forbidden"
		case querying.CodeRestrictedField:
			status = http.StatusForbidden
		case querying.CodePolicyBroken:
			// A stored policy that cannot be applied is a fault on the
			// administrator's side, not the requester's. The client is told
			// what to do; what is wrong is logged, with the request id.
			status = http.StatusInternalServerError
			cause = fmt.Errorf("policy cannot be applied: %s (%v)", pe.Message, pe.Details)
		}
		return &httpError{status: status, code: code, message: pe.Message, details: planDetails(pe), cause: cause}
	}
	// A settings problem names the offending value; keep it a 400.
	if errors.Is(err, app.ErrValidation) {
		return &httpError{status: http.StatusBadRequest, code: "validation_failed", message: err.Error()}
	}
	status, code, message := appErrorToStatus(err)
	httpErr := &httpError{status: status, code: code, message: message}
	if status >= http.StatusInternalServerError {
		httpErr.cause = err
	}
	return httpErr
}

// planDetails maps a planning error's structured details onto the error
// envelope: loc names the fact, msg renders it for humans, value carries it.
func planDetails(pe *querying.PlanError) []ErrorDetailDTO {
	return detailDTOs(pe.Details)
}

func detailDTOs(details []querying.ErrorDetail) []ErrorDetailDTO {
	out := make([]ErrorDetailDTO, 0, len(details))
	for _, d := range details {
		out = append(out, ErrorDetailDTO{Loc: []string{d.Key}, Msg: renderDetail(d.Value), Type: detailType(d.Value), Value: d.Value})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func detailType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case int, int64, float64:
		return "integer"
	case []string, []any:
		return "list"
	}
	return ""
}

// renderDetail is the human-readable form of a detail value.
func renderDetail(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []string:
		return strings.Join(t, "; ")
	case []any:
		parts := make([]string, 0, len(t))
		for _, item := range t {
			parts = append(parts, renderDetail(item))
		}
		return strings.Join(parts, "; ")
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(v)
	}
}

// requestMeta extracts transport metadata for auditing.
func requestMeta(r *http.Request) app.RequestMeta {
	return app.RequestMeta{
		IP:        clientIP(r),
		UserAgent: r.UserAgent(),
		RequestID: middleware.GetReqID(r.Context()),
	}
}

// clientIP trusts only the socket address; proxy-header handling belongs to
// the Caddy layer and is never parsed by the API.
func clientIP(r *http.Request) string {
	return r.RemoteAddr
}

// strictJSON decodes raw into v, rejecting unknown fields, and reports a
// malformed document as INVALID_SPEC.
func strictJSON(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &querying.PlanError{Code: querying.CodeInvalidSpec, Message: "the request contains an unknown or malformed field: " + err.Error()}
	}
	if dec.More() {
		return &querying.PlanError{Code: querying.CodeInvalidSpec, Message: "the request must be a single JSON object"}
	}
	return nil
}
