// Package migrations embeds the goose SQL migration files so the API binary
// can apply them at startup with an advisory lock (single-instance rule is not
// assumed: goose's provider takes the lock for us).
package migrations

import (
	"embed"
	"io/fs"
)

//go:embed *.sql
var files embed.FS

// FS returns the embedded migrations as a readable filesystem rooted at the
// migration directory.
func FS() (fs.FS, error) {
	return fs.Sub(files, ".")
}
