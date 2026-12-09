// Package repodir locates the WYRDCOIN repository root. The shell originals
// derived their paths from the script's own location; the Go commands resolve
// the root by walking up from the working directory until they find the
// backend module.
package repodir

import (
	"fmt"
	"os"
	"path/filepath"
)

// Root returns the absolute path of the repository root, identified by the
// backend module file. It walks up from the current working directory.
func Root() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("cannot determine working directory: %w", err)
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "backend", "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not find the repository root (no backend/go.mod from %s upward); run this command inside the repository", wd)
		}
		dir = parent
	}
}
