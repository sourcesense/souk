package cli

import (
	"os"
	"path/filepath"
)

// Version is what `generated_by` records in the lockfile. Release builds
// override it with
// -ldflags "-X github.com/sourcesense/souk/v2/internal/cli.Version=1.2.0".
var Version = "dev"

// DescriptorName is the file whose presence marks the project root.
const DescriptorName = "souk.yaml"

// SchemaURL is the published JSON Schema of the descriptor, referenced by the
// yaml-language-server comment `init` writes as the first line. It points at
// the raw file on the main branch of the public GitHub repository, so the
// URL is stable and needs no credentials.
const SchemaURL = "https://raw.githubusercontent.com/sourcesense/souk/main/souk.schema.json"

// FindRoot returns the nearest ancestor of start (start included) containing
// souk.yaml, like git with .git.
func FindRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", errf(ExitConfig, "root-not-found", "cannot resolve %s: %v", start, err)
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	for {
		if st, err := os.Stat(filepath.Join(dir, DescriptorName)); err == nil && !st.IsDir() {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", errf(ExitConfig, "root-not-found",
		"no %s found in %s or any parent directory; run `souk init` to create one",
		DescriptorName, start)
}

// startDir is the directory a command starts looking from: -C when given, cwd otherwise.
func startDir(g Globals) (string, error) {
	if g.Dir != "" {
		dir, err := filepath.Abs(g.Dir)
		if err != nil {
			return "", errf(ExitConfig, "invalid-directory", "cannot resolve %s: %v", g.Dir, err)
		}
		return dir, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", errf(ExitConfig, "cwd-unavailable", "cannot determine the current directory: %v", err)
	}
	return wd, nil
}
