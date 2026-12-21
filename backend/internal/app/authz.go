package app

import (
	"fmt"

	"github.com/lumenbi/backend/internal/domain/authz"
	"github.com/lumenbi/backend/internal/domain/user"
)

// authActor converts a service actor into the authz principal.
func authActor(actor user.SafeUser) authz.Actor {
	return authz.Actor{ID: actor.ID, Role: actor.Role}
}

// requireDecide returns the standard forbidden error, with a user-facing
// reason, when the resource-level policy denies the action.
func requireDecide(resource authz.Resource, action authz.Action, actor user.SafeUser, ownership authz.Ownership, reason string) error {
	if !authz.Decide(resource, action, authActor(actor), ownership) {
		return fmt.Errorf("%w: %s", ErrForbidden, reason)
	}
	return nil
}
