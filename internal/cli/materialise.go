package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SkillManifest is the file every skill carries, and the only one whose
// frontmatter materialisation rewrites.
const SkillManifest = "SKILL.md"

// RuleManifest is the file at a rule's root that carries its description for
// the registry listings. It is registry metadata, and is not materialised.
const RuleManifest = "README.md"

// treeFile is one regular file of a materialised tree: what ends up in the
// managed destination, not what sits in the registry.
type treeFile struct {
	path string // root-relative, always with `/`
	exec bool   // user execute bit
	data []byte
}

// tree is a materialised resource: its regular files, sorted by path byte order.
type tree []treeFile

func (t tree) sort() {
	slices.SortFunc(t, func(a, b treeFile) int { return strings.Compare(a.path, b.path) })
}

// digest is the canonical hash of the materialised tree (SPEC section 6):
// sha256 over `<mode> <path>\n<len>\n<content>` per file, in path byte order.
// Content enters byte for byte: no newline and no Unicode normalisation.
func (t tree) digest() string {
	h := sha256.New()
	for _, f := range t {
		mode := "100644"
		if f.exec {
			mode = "100755"
		}
		fmt.Fprintf(h, "%s %s\n%d\n", mode, f.path, len(f.data))
		h.Write(f.data)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// symlinkError is a symlink found where a resource's content should be. It
// carries the path and the target but not the resource: the caller names that,
// so the message reads the same wherever the tree was read from.
type symlinkError struct{ path, target string }

func (e *symlinkError) Error() string {
	return fmt.Sprintf("%s is a symlink -> %s", e.path, e.target)
}

func symlinkAt(p, name string) error {
	target, _ := os.Readlink(p)
	return &symlinkError{path: name, target: target}
}

// readTree collects the regular files under root. Directories do not appear -
// an empty one is not representable - and a symlink is refused outright: a
// materialised resource may not hold one, whatever it points at (SPEC section 8).
func readTree(root string) (tree, error) {
	var t tree
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			name := filepath.ToSlash(rel)
			if name == "." { // the resource directory itself is the link
				name = filepath.Base(root)
			}
			return symlinkAt(p, name)
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		t = append(t, treeFile{path: filepath.ToSlash(rel), exec: isExec(info.Mode()), data: data})
		return nil
	})
	if err != nil {
		return nil, err
	}
	t.sort()
	return t, nil
}

func isExec(m fs.FileMode) bool { return m&0o100 != 0 }

// readPlugin reads the part of a plugin Claude Code loads - pluginSet - with
// the relative paths of the source, so a plugin at a registry's root brings
// none of the rest of the repo. A path the set names that is not there is
// skipped: every component is optional.
func readPlugin(root string) (tree, error) {
	if isSymlink(root) {
		return nil, symlinkAt(root, filepath.Base(root))
	}
	var t tree
	for _, p := range pluginSet(root) {
		full := filepath.Join(root, filepath.FromSlash(p))
		if _, err := os.Lstat(full); err != nil {
			continue
		}
		if isSymlink(full) {
			return nil, symlinkAt(full, p)
		}
		sub, err := readTree(full)
		var s *symlinkError
		if errors.As(err, &s) {
			return nil, &symlinkError{path: p + "/" + s.path, target: s.target}
		}
		if err != nil {
			return nil, err
		}
		for _, f := range sub {
			if f.path != "." {
				f.path = p + "/" + f.path
			} else {
				f.path = p
			}
			t = append(t, f)
		}
	}
	t.sort()
	return slices.CompactFunc(t, func(a, b treeFile) bool { return a.path == b.path }), nil
}

// materialise turns the resource at src - a filesystem path, wherever it was
// read from - into the tree that belongs in the managed destination: a rule
// drops the `README.md` at its root, a skill renamed by `as` has the `name:`
// line of its manifest rewritten, everything else is byte for byte. A manifest
// whose name disagrees with its own directory is left alone for `doctor` to
// report.
func materialise(src string, res Resource) (tree, error) {
	if res.Type == TypePlugin {
		t, err := readPlugin(src)
		if err != nil {
			return nil, readError(res, err)
		}
		return t, nil
	}
	t, err := readTree(src)
	if err != nil {
		return nil, readError(res, err)
	}
	if res.Type == TypeBundle {
		// A bundle is copied, never rendered, and what is copied where is
		// decided by position alone.
		return materialiseBundle(t, res)
	}
	if res.Type == TypeRule {
		// The README carries the rule's description for the registry listings.
		// Claude Code loads every `.md` without a `paths:` key unconditionally,
		// so installing it would turn that description into a project-wide
		// instruction. Only the one at the root: a README deeper in the tree is
		// content its author put there.
		return slices.DeleteFunc(t, func(f treeFile) bool { return f.path == RuleManifest }), nil
	}
	for i := range t {
		if res.As && t[i].path == SkillManifest {
			t[i].data = renameSkill(t[i].data, res.Name)
		}
	}
	return t, nil
}

// readError turns a failed read into the error the resource deserves: a
// symlink is the SPEC error that names the resource and the path inside it,
// anything else is simply unreadable.
func readError(res Resource, err error) error {
	var s *symlinkError
	if errors.As(err, &s) {
		return errf(ExitConfig, "unsafe-path",
			"%s %q carries the symlink %s -> %s, which a materialised resource may not hold",
			res.Type, res.Name, s.path, s.target)
	}
	return errf(ExitConfig, "unreadable-resource", "cannot read %s %s: %v", res.Type, res.Path, err)
}

// frontmatter returns the offsets of a leading `---` block: the start of its
// first key line and the start of its closing delimiter line. ok is false when
// the file has no frontmatter, which leaves it untouched.
func frontmatter(b []byte) (start, stop int, ok bool) {
	start = lineEnd(b, 0)
	if strings.TrimRight(string(b[:start]), "\r\n") != "---" {
		return 0, 0, false
	}
	for i := start; i < len(b); {
		e := lineEnd(b, i)
		if strings.TrimRight(string(b[i:e]), "\r\n") == "---" {
			return start, i, true
		}
		i = e
	}
	return 0, 0, false // unterminated: not frontmatter
}

// lineEnd is the index just past the newline ending the line at i, or len(b).
func lineEnd(b []byte, i int) int {
	if n := bytes.IndexByte(b[i:], '\n'); n >= 0 {
		return i + n + 1
	}
	return len(b)
}

// renameSkill rewrites the frontmatter `name:` line of a skill manifest,
// leaving every other byte of the file unchanged.
func renameSkill(b []byte, name string) []byte {
	start, stop, ok := frontmatter(b)
	if !ok {
		return b
	}
	for i := start; i < stop; {
		e := lineEnd(b, i)
		if key(b[i:e]) != "name" {
			i = e
			continue
		}
		if strings.TrimSpace(string(b[i:e])[len("name:"):]) == name {
			return b
		}
		eol := string(b[i:e])[len(strings.TrimRight(string(b[i:e]), "\r\n")):]
		return append(append(b[:i:i], "name: "+name+eol...), b[e:]...)
	}
	return b
}

// key is the top-level YAML key a frontmatter line declares, empty for a
// continuation, a comment or anything else.
func key(line []byte) string {
	s := string(line)
	if isIndented(line) {
		return ""
	}
	k, _, found := strings.Cut(s, ":")
	if !found {
		return ""
	}
	return k
}

func isIndented(line []byte) bool {
	return len(line) > 0 && (line[0] == ' ' || line[0] == '\t')
}
