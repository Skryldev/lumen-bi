// Package savedview holds the saved-view entity (V2 §10.10): a named,
// re-runnable QuerySpec with personal or workspace visibility. Validation
// and authorization live with the service and the shared content rules —
// this package carries the invariants of the record itself.
package savedview

import (
	"errors"
	"strings"
	"time"
)

// Visibility mirrors the shared content visibility levels.
type Visibility string

// Supported visibility levels.
const (
	VisPrivate   Visibility = "private"
	VisWorkspace Visibility = "workspace"
)

// ValidVisibility reports whether the level is supported.
func ValidVisibility(v Visibility) bool {
	return v == VisPrivate || v == VisWorkspace
}

// Errors returned by Validate.
var (
	ErrEmptyName      = errors.New("a saved view needs a name")
	ErrNameTooLong    = errors.New("the saved view name is too long (200 characters at most)")
	ErrBadVisibility  = errors.New("unknown visibility")
	ErrEmptySpec      = errors.New("a saved view needs a query spec")
	ErrDataSourceMiss = errors.New("a saved view needs a data source")
)

// SavedView is one stored view. Spec holds the canonical JSON of a
// validated QuerySpec; Version starts at 1 and is bumped by every content
// update, so a client can detect concurrent edits the way dashboard
// layouts do.
type SavedView struct {
	ID           string
	OwnerID      string
	Name         string
	DataSourceID string
	Spec         []byte
	Visibility   Visibility
	Version      int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Validate checks the record's own invariants. Spec validation against the
// published layer happens in the service, through the planning gate.
func (v SavedView) Validate() error {
	if strings.TrimSpace(v.Name) == "" {
		return ErrEmptyName
	}
	if len(v.Name) > 200 {
		return ErrNameTooLong
	}
	if !ValidVisibility(v.Visibility) {
		return ErrBadVisibility
	}
	if len(v.Spec) == 0 {
		return ErrEmptySpec
	}
	if v.DataSourceID == "" {
		return ErrDataSourceMiss
	}
	return nil
}
