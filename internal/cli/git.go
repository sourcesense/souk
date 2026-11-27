package cli

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// DefaultRef is the ref an entry that declares none points at: the remote HEAD.
// It is written out in full so that a `sources` entry is always identified by a
// concrete (url, ref) pair.
const DefaultRef = "HEAD"

// gitRef is the ref a source is tracked on: empty for a path source, which is
// committed with the project and has neither a ref nor a resolved revision.
// The entry's own ref wins, then the channel the registry alias declared, and
// the remote HEAD is what is left when neither says anything.
func gitRef(s Source, ref string) string {
	if s.IsPath() {
		return ""
	}
	if ref != "" {
		return ref
	}
	if s.Ref != "" {
		return s.Ref
	}
	return DefaultRef
}

// resolveRef turns a ref into the commit sha `sync` materialises from. A ref
// that is already a sha resolves to itself; everything else asks the remote,
// and a remote that cannot be reached is exit 3. Diagnostics name the canonical
// url, so a token embedded in the declared one never reaches an output stream.
func resolveRef(url, ref string) (string, error) {
	if isSHA(ref) {
		return ref, nil
	}
	out, err := git("", "ls-remote", "--quiet", url, ref)
	if err != nil {
		return "", errf(ExitNetwork, "ref-unresolved",
			"cannot resolve %s of %s: %v", ref, CanonicalGit(url), err)
	}
	sha := ""
	for _, line := range strings.Split(out, "\n") {
		s, name, ok := strings.Cut(line, "\t")
		if !ok || !isSHA(s) {
			continue
		}
		// An annotated tag also reports the commit it points at, as `<tag>^{}`;
		// that is the commit to pin, so it wins over the tag object itself.
		if sha == "" || strings.HasSuffix(name, "^{}") {
			sha = s
		}
	}
	if sha == "" {
		return "", errf(ExitNetwork, "ref-unresolved", "%s has no ref %s", CanonicalGit(url), ref)
	}
	return sha, nil
}

// cloneAt reads the repo at one immutable revision into a fresh temp directory,
// and returns it with the function that deletes it. It is a shallow clone of
// the ref, plus a fetch of `resolved` when the ref has since moved past it.
func cloneAt(url, ref, resolved string) (string, func(), error) {
	dir, rm, err := cloneRef(url, ref)
	if err != nil {
		return "", nil, err
	}
	head, err := git(dir, "rev-parse", "HEAD")
	if err == nil && head == resolved {
		return dir, rm, nil
	}
	if err := fetchRevision(dir, resolved); err != nil {
		rm()
		return "", nil, errf(ExitNetwork, "fetch-failed",
			"cannot read %s of %s: %v", resolved[:min(7, len(resolved))], CanonicalGit(url), err)
	}
	return dir, rm, nil
}

// cloneRef is a shallow clone of whatever a ref points at now, with no pin: it
// is what discovery reads, since a listing has no expected revision and nothing
// to verify it against.
func cloneRef(url, ref string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "souk-clone-")
	if err != nil {
		return "", nil, errf(ExitConfig, "clone-failed", "cannot create a temp directory: %v", err)
	}
	rm := func() { os.RemoveAll(dir) }
	args := []string{"clone", "--quiet", "--depth", "1", "--no-tags"}
	if ref != DefaultRef && !isSHA(ref) {
		args = append(args, "--branch", ref)
	}
	if _, err := git("", append(args, url, dir)...); err != nil {
		rm()
		return "", nil, errf(ExitNetwork, "clone-failed", "cannot clone %s: %v", CanonicalGit(url), err)
	}
	return dir, rm, nil
}

// fetchRevision brings one revision into a shallow clone. A server that refuses
// to serve a sha directly leaves deepening the clone as the only way to reach a
// pin the ref has moved past.
func fetchRevision(dir, resolved string) error {
	if _, err := git(dir, "fetch", "--quiet", "--depth", "1", "origin", resolved); err != nil {
		if _, err := git(dir, "fetch", "--quiet", "--unshallow", "origin"); err != nil {
			return err
		}
	}
	_, err := git(dir, "checkout", "--quiet", "--detach", resolved)
	return err
}

// lfsPull brings the Git LFS objects under one registry path into a clone. No
// clone smudges LFS content (see git), so a resource carrying LFS files holds
// their pointers until this runs; a path with no LFS file costs no network
// and needs no git-lfs.
func lfsPull(dir, path string) error {
	if out, err := git(dir, "ls-files", "--", ":(attr:filter=lfs)"+path); err != nil || out == "" {
		return nil
	}
	args := []string{"lfs", "pull"}
	if path != "." {
		args = append(args, "--include", path+"/**")
	}
	_, err := git(dir, args...)
	return err
}

// isSHA reports whether a ref is already a full commit sha, which needs no
// resolution: 40 hex digits today, 64 under sha256 object format.
func isSHA(ref string) bool {
	if len(ref) != 40 && len(ref) != 64 {
		return false
	}
	_, err := hex.DecodeString(ref)
	return err == nil
}

// git runs one git command, with every interactive prompt disabled: a missing
// credential must fail as a network error, never hang a sync. LFS content is
// never smudged: a registry may track large files far from any resource, and
// lfsPull fetches only those a materialised resource carries.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=true", "GCM_INTERACTIVE=never", "GIT_LFS_SKIP_SMUDGE=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", gitFailure(msg))
	}
	return strings.TrimSpace(string(out)), nil
}

// gitFailure reduces git's stderr to what says the command failed. git states
// that on a `fatal:` or `error:` line and then keeps going for a sentence or
// two, so everything from that line on is kept, joined into one line; what
// comes before it is the progress git writes on its way there. With no such
// line, the last line is the closest thing to a reason.
func gitFailure(msg string) string {
	lines := strings.Split(strings.TrimSpace(msg), "\n")
	for i, line := range lines {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "fatal:") || strings.HasPrefix(t, "error:") {
			return strings.Join(strings.Fields(strings.Join(lines[i:], " ")), " ")
		}
	}
	return strings.TrimSpace(lines[len(lines)-1])
}
