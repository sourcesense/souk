package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DiscoveryTTL bounds how long the unverifiable half of the cache is trusted.
const DiscoveryTTL = 15 * time.Minute

// cache is `$XDG_CACHE_HOME/souk`: outside the project, deletable at any
// moment, never authoritative. It has two halves with two trust regimes.
//
//   - the content half holds materialised resources keyed by an immutable
//     revision, so it has no TTL. It is verifiable, because the lock already
//     carries the digest of what it should yield, and `sync` re-checks every
//     read against it
//   - the discovery half holds what read-only commands cloned to list a
//     registry. Nothing has an expected digest for it, so it is unverifiable
//     and carries a TTL, and no command that writes may read it: at worst a
//     corruption there produces a wrong listing
//
// A zero cache is one that is not there: that is what `--no-cache` installs, so
// every command then behaves as if the cache did not exist.
type cache struct{ root string }

func newCache(g Globals) cache {
	if g.NoCache {
		return cache{}
	}
	root := os.Getenv("XDG_CACHE_HOME")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return cache{} // no home, no cache: an optimisation, never a failure
		}
		root = filepath.Join(home, ".cache")
	}
	return cache{root: filepath.Join(root, "souk")}
}

// content is the cached copy of one resource, keyed by (canonical source,
// resolved, path). The key carries a revision that cannot change, so no entry
// can ever go stale.
func (c cache) content(src Source, resolved, path string) (string, bool) {
	return c.lookup(c.entry("content", src.Ident(), resolved, path), 0)
}

func (c cache) putContent(src Source, resolved, path, from string) {
	c.put(c.entry("content", src.Ident(), resolved, path), from)
}

// dropContent forgets an entry whose digest did not match the lock. A corrupt
// cache costs a clone, not a wrong tree under the managed destinations.
func (c cache) dropContent(src Source, resolved, path string) {
	os.RemoveAll(c.entry("content", src.Ident(), resolved, path))
}

// discovery is the tree a read-only command cloned to list a registry, keyed by
// (canonical source, ref) and only as fresh as ttl allows.
func (c cache) discovery(src Source, ref string, ttl time.Duration) (string, bool) {
	return c.lookup(c.entry("discovery", src.Ident(), ref), ttl)
}

func (c cache) putDiscovery(src Source, ref, from string) {
	c.put(c.entry("discovery", src.Ident(), ref), from)
}

// entry is the directory one cache key occupies. The key is hashed rather than
// spelled out, so that a source, a revision and a path with any separators in
// them cannot collide or escape the cache root.
func (c cache) entry(half string, parts ...string) string {
	if c.root == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return filepath.Join(c.root, half, hex.EncodeToString(sum[:]))
}

// lookup returns the payload of an entry: the copy it holds, under `data`, so
// that a resource which is a single file is stored as one. A zero ttl never
// expires.
func (c cache) lookup(entry string, ttl time.Duration) (string, bool) {
	if entry == "" {
		return "", false
	}
	data := filepath.Join(entry, "data")
	st, err := os.Stat(data)
	if err != nil {
		return "", false
	}
	if ttl != 0 && time.Since(st.ModTime()) > ttl {
		return "", false
	}
	return data, true
}

// put copies from into the entry through a temp directory and a rename, so an
// interrupted fetch never leaves a partial entry behind. Every failure is
// silent: the cache is an optimisation, and not having it is always correct.
func (c cache) put(entry, from string) {
	if entry == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(entry), 0o755); err != nil {
		return
	}
	tmp, err := os.MkdirTemp(filepath.Dir(entry), ".souk-*")
	if err != nil {
		return
	}
	defer os.RemoveAll(tmp)
	if copyInto(filepath.Join(tmp, "data"), from) != nil {
		return
	}
	os.RemoveAll(entry)
	os.Rename(tmp, entry)
}

// copyInto copies a resource - a directory or a single file - to dest.
func copyInto(dest, from string) error {
	st, err := os.Stat(from)
	if err != nil {
		return err
	}
	if !st.IsDir() {
		b, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, b, st.Mode().Perm())
	}
	return os.CopyFS(dest, os.DirFS(from))
}
