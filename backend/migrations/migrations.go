// Package migrations embeds the goose SQL migration files so the API binary
// can apply them at startup with an advisory lock (single-instance rule is not
// assumed: goose's provider takes the lock for us).
package migrations

import (
	"embed"
	"io/fs"
	"strconv"
	"strings"
)

//go:embed *.sql
var files embed.FS

// FS returns the embedded migrations as a readable filesystem rooted at the
// migration directory.
func FS() (fs.FS, error) {
	return fs.Sub(files, ".")
}

// LatestVersion reports the highest migration version shipped in this
// binary (00009_governance.sql → 9). The readiness probe compares it with
// the applied version to detect a database the binary outruns.
func LatestVersion() (int64, error) {
	entries, err := fs.Glob(files, "*.sql")
	if err != nil {
		return 0, err
	}
	var latest int64
	for _, name := range entries {
		stem := strings.SplitN(strings.TrimSuffix(name, ".sql"), "_", 2)[0]
		version, err := strconv.ParseInt(stem, 10, 64)
		if err != nil {
			continue
		}
		if version > latest {
			latest = version
		}
	}
	return latest, nil
}
