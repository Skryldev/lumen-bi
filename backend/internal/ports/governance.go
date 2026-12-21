package ports

import (
	"context"

	"github.com/lumenbi/backend/internal/domain/governance"
)

// GovernanceRepo stores the data-access policies of every data source
// (ADR-0010). Policies are admin-authored; nothing in this repository is
// ever written on behalf of a client request other than an administrator's.
type GovernanceRepo interface {
	Create(ctx context.Context, p governance.Policy) (governance.Policy, error)
	Get(ctx context.Context, id string) (governance.Policy, error)
	// List returns every policy of a data source, disabled ones included,
	// in a stable order.
	List(ctx context.Context, dataSourceID string) ([]governance.Policy, error)
	Update(ctx context.Context, id string, patch governance.Patch) (governance.Policy, error)
	Delete(ctx context.Context, id string) error
}
