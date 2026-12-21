package http

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/lumenbi/backend/internal/app"
	"github.com/lumenbi/backend/internal/domain/authz"
)

// Actor is the authenticated principal bound to a request context.
type Actor struct {
	ID   string
	Role authz.Role
}

type actorCtxKey struct{}

// WithActor stores the actor in the request context.
func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, actorCtxKey{}, a)
}

// ActorFromCtx returns the request actor; ok=false when unauthenticated.
func ActorFromCtx(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(actorCtxKey{}).(Actor)
	return a, ok
}

// opContext carries transport facts (request metadata, refresh cookie, and a
// cookie write-back slot) from the strict middleware into handlers, because
// strict request objects do not expose the raw request.
type opContext struct {
	meta          app.RequestMeta
	refreshCookie string
	// setRefreshCookie, when non-nil, is applied to the response after the
	// handler returns. Empty string clears the cookie.
	setRefreshCookie *string
}

type opCtxKey struct{}

// rawBodyKey holds the request's JSON body as received, for handlers that
// must parse a document strictly (unknown fields rejected, not dropped).
type rawBodyKey struct{}

func withRawBody(ctx context.Context, raw []byte) context.Context {
	return context.WithValue(ctx, rawBodyKey{}, raw)
}

// rawBody returns the captured JSON body of the request, if any.
func rawBody(ctx context.Context) ([]byte, bool) {
	raw, ok := ctx.Value(rawBodyKey{}).([]byte)
	return raw, ok && len(raw) > 0
}

// rawField returns one top-level member of the captured body, verbatim.
func rawField(ctx context.Context, name string) (json.RawMessage, bool) {
	raw, ok := rawBody(ctx)
	if !ok {
		return nil, false
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, false
	}
	field, ok := body[name]
	return field, ok
}

func withOpCtx(ctx context.Context, op *opContext) context.Context {
	return context.WithValue(ctx, opCtxKey{}, op)
}

func opFromCtx(ctx context.Context) *opContext {
	op, ok := ctx.Value(opCtxKey{}).(*opContext)
	if !ok {
		return &opContext{}
	}
	return op
}

// actorFrom returns the authenticated actor; fails when auth middleware did
// not run for this operation.
func actorFrom(ctx context.Context) (Actor, error) {
	a, ok := ActorFromCtx(ctx)
	if !ok {
		return Actor{}, errors.New("missing actor context")
	}
	return a, nil
}

type actorEmailKey struct{}

// actorEmailFromCtx returns the denormalized actor email when the middleware
// could enrich it; audit events always carry actor_id regardless.
func actorEmailFromCtx(ctx context.Context) string {
	if email, ok := ctx.Value(actorEmailKey{}).(string); ok {
		return email
	}
	return ""
}
