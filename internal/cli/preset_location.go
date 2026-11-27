package cli

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// A preset by location is a preset file read from where it sits rather than
// looked up in the configured registries (SPEC section 5): a path in any git
// repository, or a raw file behind an https URL.

// gitLocation splits `<git-url>//<path>@<ref>`. The `//` that separates the
// path is the first one after the url's own scheme; the ref is HEAD when no
// `@<ref>` follows the path.
func gitLocation(s string) (repo, file, ref string, ok bool) {
	start := 0
	if i := strings.Index(s, "://"); i >= 0 {
		start = i + 3
	}
	i := strings.Index(s[start:], "//")
	if i < 0 {
		return "", "", "", false
	}
	repo, file, ref = s[:start+i], s[start+i+2:], DefaultRef
	if j := strings.LastIndex(file, "@"); j >= 0 {
		file, ref = file[:j], file[j+1:]
	}
	return repo, file, ref, repo != "" && file != "" && ref != ""
}

// isPresetLocation reports whether a preset reference is a location rather
// than a name.
func isPresetLocation(s string) bool {
	_, _, _, git := gitLocation(s)
	return git || strings.HasPrefix(s, "https://")
}

// gitPreset reads a preset at a git location through the clone souk uses for
// registries, so the credentials git already has for the repository apply.
func gitPreset(repo, file, ref string) (*Preset, error) {
	fetch := gitURL(repo)
	sha, err := resolveRef(fetch, ref)
	if err != nil {
		return nil, err
	}
	dir, rm, err := cloneAt(fetch, ref, sha)
	if err != nil {
		return nil, err
	}
	defer rm()
	name := redactURL(repo) + "//" + file
	clean := path.Clean(file)
	if clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return nil, errf(ExitConfig, "invalid-location", "%s: the path leaves the repository", name)
	}
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(clean)))
	if err != nil {
		return nil, errf(ExitConfig, "unknown-preset", "%s has no file %s at %s", CanonicalGit(repo), file, ref)
	}
	p, err := parsePreset(name, name, b)
	if err != nil {
		return nil, err
	}
	p.Sha = sha
	return p, nil
}

// redactURL drops the password or token a url may carry, so the provenance
// comment written into the descriptor never holds a credential.
func redactURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.User == nil {
		return s
	}
	if _, has := u.User.Password(); !has && u.Scheme != "https" && u.Scheme != "http" {
		return s
	}
	u.User = nil
	return u.String()
}

// presetHTTP fetches a preset behind an https URL.
var presetHTTP = &http.Client{Timeout: 30 * time.Second}

// httpsPreset reads the raw preset file an https URL serves.
func httpsPreset(loc string) (*Preset, error) {
	name := redactURL(loc)
	resp, err := presetHTTP.Get(loc)
	if err != nil {
		return nil, errf(ExitNetwork, "fetch-failed", "cannot fetch the preset %s: %v", name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, errf(ExitConfig, "unknown-preset", "no preset at %s: %s", name, resp.Status)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errf(ExitNetwork, "fetch-failed", "cannot fetch the preset %s: %s", name, resp.Status)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, errf(ExitNetwork, "fetch-failed", "cannot fetch the preset %s: %v", name, err)
	}
	return parsePreset(name, name, b)
}
