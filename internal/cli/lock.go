package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// LockName is the generated, committed lockfile: the only memory of what souk
// tracked a moment ago.
const LockName = "souk.lock"

// LockVersion is the only lock `version:` this build understands.
const LockVersion = 1

// Lock is souk.lock. It is a pure function of the descriptor plus the resolved
// revisions: nothing is ever carried over from the previous lock.
type Lock struct {
	Version     int          `yaml:"version"`
	GeneratedBy string       `yaml:"generated_by"`
	SkillsDir   string       `yaml:"skills_dir"`
	RulesDir    string       `yaml:"rules_dir"`
	Sources     []LockSource `yaml:"sources,omitempty"`
	Skills      []LockEntry  `yaml:"skills,omitempty"`
	Plugins     []LockEntry  `yaml:"plugins,omitempty"`
	Rules       []LockEntry  `yaml:"rules,omitempty"`
	Bundles     []LockEntry  `yaml:"bundles,omitempty"`

	// staleScaffolds records that the file on disk still carried the retired
	// `scaffolds:` section. It is never written back: the section is reported
	// as drift and dropped, never honoured.
	staleScaffolds bool `yaml:"-"`
}

// LockSource is one entry of `sources`, identified by (url, ref). A path source
// carries `dir` instead of `url` and has no resolved revision: it is committed
// with the project.
type LockSource struct {
	URL      string `yaml:"url,omitempty"`
	Dir      string `yaml:"dir,omitempty"`
	Ref      string `yaml:"ref,omitempty"`
	Resolved string `yaml:"resolved,omitempty"`
}

// LockEntry is one materialised resource. `name` is the destination name and
// `path` is always the path inside the registry, so a rename shows up only as
// the two diverging.
type LockEntry struct {
	Name     string `yaml:"name"`
	Source   string `yaml:"source"`
	Resolved string `yaml:"resolved,omitempty"`
	Path     string `yaml:"path"`
	Digest   string `yaml:"digest,omitempty"`
}

// managed is one materialised resource of the lock, with the destination it
// occupies: what the next sync compares its own destinations against.
type managed struct {
	name string
	typ  string
	dest string
	// also are the other trees the resource occupies, deleted with dest when
	// it stops being tracked: a bundle's scripts directory, which sits beside
	// its installed taskfile rather than under it.
	also []string
}

// managedResources lists what the lock tracks under root. A nil lock - no lock
// on disk - tracks nothing, which is what makes an absent lock delete nothing.
func (l *Lock) managedResources(root string) []managed {
	if l == nil {
		return nil
	}
	var out []managed
	for _, typ := range []string{TypeSkill, TypePlugin, TypeRule} {
		for _, e := range l.list(typ) {
			for _, dir := range l.dirs(typ) {
				out = append(out, managed{name: e.Name, typ: typ,
					dest: filepath.Join(root, filepath.FromSlash(dir), e.Name)})
			}
		}
	}
	// A bundle occupies two trees, both under `.souk/bundles`, and nothing
	// under the resources directory: what the project owns is never deleted
	// because a line left the descriptor.
	for _, e := range l.Bundles {
		dest, also := bundleDests(root, e.Name)
		out = append(out, managed{name: e.Name, typ: TypeBundle, dest: dest, also: also})
	}
	return out
}

// dirs are the project-relative directories the lock tracks a type under:
// every one souk can write it into for any harness, since the lock is the same
// on every machine.
func (l *Lock) dirs(typ string) []string {
	return atDirs(writableDirs(typ), l.SkillsDir, l.RulesDir)
}

// list is the tracked entries of that type; nil for a lock that is not there.
func (l *Lock) list(typ string) []LockEntry {
	switch {
	case l == nil:
		return nil
	case typ == TypeRule:
		return l.Rules
	case typ == TypeBundle:
		return l.Bundles
	case typ == TypePlugin:
		return l.Plugins
	}
	return l.Skills
}

// entry finds the tracked resource of that type and destination name.
func (l *Lock) entry(typ, name string) (LockEntry, bool) {
	for _, e := range l.list(typ) {
		if e.Name == name {
			return e, true
		}
	}
	return LockEntry{}, false
}

// lockPaths are the registry resources the lock records for an entry: the
// tracked resources of that type, from that source, whose path the include
// selects. Empty means the lock does not cover the entry - it predates it, or
// no sync has run yet.
func lockPaths(l *Lock, e Entry, src Source) []match {
	var out []match
	for _, le := range l.list(e.Type) {
		if le.Source != lockSource(src) {
			continue
		}
		if slices.ContainsFunc(e.Include, func(pat string) bool { return matchPath(pat, le.Path) }) {
			out = append(out, match{path: le.Path, name: le.Name})
		}
	}
	return out
}

// resolved is the revision the lock pins for a git source on that ref, empty
// when the lock does not know it.
func (l *Lock) resolved(url, ref string) string {
	if l == nil {
		return ""
	}
	for _, s := range l.Sources {
		if s.URL == url && s.Ref == ref {
			return s.Resolved
		}
	}
	return ""
}

// LoadLock reads the lock as it is on disk, before a sync touches anything: the
// only memory of what souk tracked a moment ago. A missing lock is (nil, nil).
func LoadLock(root string) (*Lock, error) {
	b, err := os.ReadFile(filepath.Join(root, LockName))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errf(ExitConfig, "lock-unreadable", "cannot read %s: %v", LockName, err)
	}
	var l Lock
	if err := yaml.Unmarshal(b, &l); err != nil {
		return nil, errf(ExitConfig, "lock-unreadable", "%s is not valid YAML: %v", LockName, err)
	}
	// A retired section is not a field of Lock any more, so it has to be looked
	// for on its own: unmarshalling would otherwise drop it in silence.
	var retired struct {
		Scaffolds []LockEntry `yaml:"scaffolds"`
	}
	if err := yaml.Unmarshal(b, &retired); err == nil {
		l.staleScaffolds = len(retired.Scaffolds) > 0
	}
	if l.Version != LockVersion {
		return nil, errf(ExitConfig, "unsupported-lock-version",
			"%s declares version %d, which this build does not understand: update souk",
			LockName, l.Version)
	}
	// A lock written before the destinations were recorded still describes the
	// defaults it was written with.
	if l.SkillsDir == "" {
		l.SkillsDir = DefaultSkillsDir
	}
	if l.RulesDir == "" {
		l.RulesDir = DefaultRulesDir
	}
	return &l, nil
}

// lockDir is how a path source names itself in the lock: a form that reads back
// as a path source rather than as a git URL.
func lockDir(dir string) string {
	if strings.HasPrefix(dir, "../") {
		return dir
	}
	return "./" + strings.TrimPrefix(dir, "./")
}

// lockSource is the `source` a lock entry carries for s.
func lockSource(s Source) string {
	if s.IsPath() {
		return lockDir(s.Dir)
	}
	return s.Git
}

// addSource records the source an entry came from, keyed by (url|dir, ref). The
// url is the canonical form, so credentials never reach the lock.
func (l *Lock) addSource(s Source, ref, resolved string) {
	e := LockSource{Ref: gitRef(s, ref)}
	if s.IsPath() {
		e.Dir = lockDir(s.Dir)
	} else {
		e.URL, e.Resolved = s.Git, resolved
	}
	if !slices.Contains(l.Sources, e) {
		l.Sources = append(l.Sources, e)
	}
}

// sortEntries puts every list in a deterministic order, so an unchanged
// descriptor produces the same bytes whatever order the entries were declared in.
func (l *Lock) sortEntries() {
	slices.SortFunc(l.Sources, func(a, b LockSource) int {
		return strings.Compare(a.URL+a.Dir+"\x00"+a.Ref, b.URL+b.Dir+"\x00"+b.Ref)
	})
	byName := func(a, b LockEntry) int { return strings.Compare(a.Name, b.Name) }
	slices.SortFunc(l.Skills, byName)
	slices.SortFunc(l.Plugins, byName)
	slices.SortFunc(l.Rules, byName)
	slices.SortFunc(l.Bundles, byName)
}

// lockDiff describes how the lock computed from the descriptor differs from the
// one on disk: the difference --check and --frozen report instead of writing.
// Digests are left out: they describe the tree, which is judged on its own.
func lockDiff(prev, next *Lock) []string {
	if prev == nil {
		return []string{LockName + " is missing"}
	}
	var out []string
	if prev.staleScaffolds {
		out = append(out, LockName+" carries a scaffolds section, which souk no longer tracks: run `souk sync`")
	}
	if prev.SkillsDir != next.SkillsDir {
		out = append(out, "skills_dir "+prev.SkillsDir+" -> "+next.SkillsDir)
	}
	if prev.RulesDir != next.RulesDir {
		out = append(out, "rules_dir "+prev.RulesDir+" -> "+next.RulesDir)
	}
	out = append(out, entryDiff(TypeSkill, prev.Skills, next.Skills)...)
	out = append(out, entryDiff(TypePlugin, prev.Plugins, next.Plugins)...)
	out = append(out, entryDiff(TypeRule, prev.Rules, next.Rules)...)
	out = append(out, entryDiff(TypeBundle, prev.Bundles, next.Bundles)...)
	return out
}

// entryDiff compares one list of the lock by destination name.
func entryDiff(typ string, prev, next []LockEntry) []string {
	was := map[string]LockEntry{}
	for _, e := range prev {
		was[e.Name] = e
	}
	var out []string
	for _, e := range next {
		old, ok := was[e.Name]
		delete(was, e.Name)
		if !ok {
			out = append(out, "+ "+typ+" "+e.Name)
			continue
		}
		for _, f := range [][3]string{
			{"source", old.Source, e.Source},
			{"resolved", old.Resolved, e.Resolved},
			{"path", old.Path, e.Path},
		} {
			if f[1] != f[2] {
				out = append(out, "~ "+typ+" "+e.Name+": "+f[0]+" "+f[1]+" -> "+f[2])
			}
		}
	}
	for _, e := range prev {
		if _, ok := was[e.Name]; ok {
			out = append(out, "- "+typ+" "+e.Name)
		}
	}
	return out
}

// marshal is the lock's file content.
func (l *Lock) marshal() ([]byte, error) {
	b, err := yaml.Marshal(l)
	if err != nil {
		return nil, errf(ExitConfig, "lock-unwritable", "cannot serialise %s: %v", LockName, err)
	}
	return b, nil
}

// Differs reports whether the lock is not, byte for byte, the one on disk.
func (l *Lock) Differs(root string) (bool, error) {
	b, err := l.marshal()
	if err != nil {
		return false, err
	}
	old, err := os.ReadFile(filepath.Join(root, LockName))
	return err != nil || string(old) != string(b), nil
}

// Write serialises the lock and replaces the file only when the bytes differ,
// so an aligned project is left untouched. It is the last thing a sync does.
func (l *Lock) Write(root string) (bool, error) {
	differs, err := l.Differs(root)
	if err != nil || !differs {
		return false, err
	}
	b, err := l.marshal()
	if err != nil {
		return false, err
	}
	if err := writeFileAtomic(filepath.Join(root, LockName), b, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// lockDests is the set of managed destinations the given locks occupy: what
// tells an orphan from a resource the tool tracks.
func lockDests(root string, locks ...*Lock) map[string]bool {
	known := map[string]bool{}
	for _, l := range locks {
		for _, m := range l.managedResources(root) {
			known[m.dest] = true
		}
	}
	return known
}
