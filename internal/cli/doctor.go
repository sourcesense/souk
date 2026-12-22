package cli

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// maxDescription and maxManifestLines are the two artefact limits doctor warns
// about: a description Claude Code truncates, and a manifest it loads badly.
const (
	maxDescription   = 1024
	maxManifestLines = 500
)

// userHome is os.UserHomeDir, replaceable so the shadowing check is testable.
// It is the only place souk looks inside ~/.claude/, and it only reads.
var userHome = os.UserHomeDir

// doctorRun is one invocation: the project it judges, and the tally that
// decides the exit code.
type doctorRun struct {
	r           *Reporter
	d           *Descriptor
	lock        *Lock
	res         []Resource
	unmanageAll bool // --unmanage-orphans: declare every orphan unmanaged without asking
	errs        int
	warns       int
	regs        map[string]*registry // path registries scanned once, nil when unreadable
	revs        map[string]string    // (source, ref) -> resolved upstream, "" when unreachable
	// cache is read, never written: it is what lets the bundle drift check
	// name a file for a git registry without reaching for the network.
	cache cache
}

func runDoctor(g Globals, args []string, r *Reporter) error {
	fix, unmanageAll := false, false
	for _, a := range args {
		switch a {
		case "--fix":
			fix = true
		case "--unmanage-orphans": // touches the orphans alone, unless --fix is given too
			unmanageAll = true
		default:
			return errf(ExitConfig, "unexpected-argument", "doctor does not accept %s", a)
		}
	}
	dir, err := startDir(g)
	if err != nil {
		return err
	}
	root, err := FindRoot(dir)
	if err != nil {
		return err
	}
	lock, err := LoadLock(root)
	if err != nil {
		return err
	}
	d, short, err := doctorDescriptor(root, lock, fix, r)
	if err != nil {
		return err
	}
	// Resources are resolved without a registry: a glob entry comes from the
	// names the lock wrote down, and one the lock does not cover is skipped.
	res, err := d.ResourcesFromLock(lock)
	if err != nil {
		return err
	}
	dc := &doctorRun{r: r, d: d, lock: lock, res: res, unmanageAll: unmanageAll,
		regs: map[string]*registry{}, revs: map[string]string{}, cache: newCache(g)}
	for _, msg := range short {
		dc.diag(LevelError, "short-form-entry", "", "%s", msg)
	}
	// --fix and --unmanage-orphans run first, so every check that follows
	// judges the fixed project.
	if fix {
		if err := dc.fix(); err != nil {
			return err
		}
	}
	if err := dc.unmanageOrphans(fix && interactive(g)); err != nil {
		return err
	}
	dc.coherence()
	dc.artefacts()
	dc.bundleChecks()
	dc.integration()
	r.Printf("%s, %s", plural(dc.errs, "error"), plural(dc.warns, "warning"))
	if dc.errs > 0 {
		return errf(ExitOutOfSync, "doctor-errors", "%s to fix", plural(dc.errs, "error"))
	}
	return nil
}

// doctorDescriptor loads the descriptor the way every reader does, except for
// its short-form entries: each is rewritten onto `default` - a skill, plugin
// or rule as `source:` plus `include:`, a bundle by gaining `source:` - so the
// checks judge the long form. With fix the
// rewrite is written and nothing is reported; without it the rewrite stays in
// memory and each entry comes back as the message that reports it.
func doctorDescriptor(root string, lock *Lock, fix bool, r *Reporter) (*Descriptor, []string, error) {
	ed, err := openEditor(root)
	if err != nil {
		return nil, nil, err
	}
	d, err := parseDescriptor(ed.orig, root)
	if err != nil {
		return nil, nil, err
	}
	var short []Entry
	for _, e := range d.entries() {
		if e.Short {
			short = append(short, e)
		}
	}
	if len(short) == 0 || d.shortFormAlias() != DefaultAlias {
		// with no `default` there is nothing to rewrite onto: the reader's
		// refusal, placeholder alias and all, is the report
		d, err := LoadDescriptor(root)
		return d, nil, err
	}
	// bottom-up, so a splice never moves the line of an entry still to rewrite
	slices.SortFunc(short, func(a, b Entry) int { return b.Line - a.Line })
	var msgs []string
	for _, e := range short {
		long, end, p := Entry{Type: e.Type, Source: DefaultAlias}, e.Line, ""
		if e.Type == TypeBundle {
			// a bundle keeps every key it has and gains the source
			long = e
			long.Source = DefaultAlias
			end = endLine(ed.item("bundles", e.Line))
		} else {
			p = shortFormPath(d, lock, e)
			long.Include = []string{p}
		}
		msgs = append(msgs, shortFormError(e, DefaultAlias, p).Error())
		lines, err := entryLines(long)
		if err != nil {
			return nil, nil, err
		}
		ed.splice(e.Line, end, indentAll(lines, indentOf(ed.lines[e.Line-1])))
	}
	slices.Reverse(msgs)
	if fix {
		d, err := ed.save(root)
		if err == nil {
			r.Printf("rewrote %s in the long form", plural(len(short), "short-form entry"))
		}
		return d, nil, err
	}
	d, err = ParseDescriptor(ed.bytes(), root)
	return d, msgs, err
}

// shortFormPath is the registry path a short-form entry resolved to: the one
// the lock recorded, else where a path registry keeps the name, else the
// convention's path.
func shortFormPath(d *Descriptor, lock *Lock, e Entry) string {
	src, err := d.source(DefaultAlias, e.Line)
	if err != nil {
		return registryPath(e.Type, e.Name)
	}
	for _, le := range lock.list(e.Type) {
		if le.Source == lockSource(src) && le.Name == e.Name {
			return le.Path
		}
	}
	if !src.IsPath() {
		return registryPath(e.Type, e.Name)
	}
	reg, err := scanRegistry(filepath.Join(d.Root, filepath.FromSlash(src.Dir)), src.String())
	if err != nil {
		return registryPath(e.Type, e.Name)
	}
	switch e.Type {
	case TypePlugin:
		if p, err := reg.pluginPath(e.Name); err == nil {
			return p
		}
	case TypeSkill:
		if ms := reg.match(TypeSkill, e.Name); len(ms) == 1 {
			return ms[0]
		}
	}
	return registryPath(e.Type, e.Name)
}

func (dc *doctorRun) diag(level, code, resource, format string, args ...any) {
	dc.r.Diag(Diagnostic{Level: level, Code: code, Resource: resource,
		Message: fmt.Sprintf(format, args...)})
	switch level {
	case LevelError:
		dc.errs++
	case LevelWarning:
		dc.warns++
	}
}

// ---------------------------------------------------------------- coherence

// orphans are the resources under the managed destinations that neither the
// descriptor nor the lock accounts for.
func (dc *doctorRun) orphans() []managed { return projectOrphans(dc.d, dc.lock, dc.res) }

// projectOrphans are the resources under the managed destinations that neither
// the resources nor the lock, when there is one, account for.
func projectOrphans(d *Descriptor, lock *Lock, resources []Resource) []managed {
	known := lockDests(d, lock)
	for _, res := range resources {
		for _, dest := range d.dests(res) {
			known[dest] = true
		}
	}
	return orphans(d, known)
}

// unmanageOrphans declares orphans unmanaged: with --unmanage-orphans it
// declares them all without asking; under --fix on a terminal it asks about
// each one. Anywhere else it declares none, and coherence reports them.
func (dc *doctorRun) unmanageOrphans(ask bool) error {
	if !dc.unmanageAll && !ask {
		return nil
	}
	var refs []string
	for _, o := range dc.orphans() {
		if dc.unmanageAll || confirm(dc.r, fmt.Sprintf("%s %q is not declared in %s. Declare it unmanaged?", o.typ, o.name, DescriptorName)) {
			refs = append(refs, registryPath(o.typ, o.name))
		}
	}
	if len(refs) == 0 {
		return nil
	}
	ed, err := openEditor(dc.d.Root)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if err := ed.appendItem("unmanaged", []string{"- " + ref}); err != nil {
			return err
		}
	}
	// written as is and recorded on dc.d, which may hold the in-memory long
	// form of short-form entries that --unmanage-orphans alone leaves on disk
	if err := writeFileAtomic(filepath.Join(dc.d.Root, DescriptorName), ed.bytes(), 0o644); err != nil {
		return err
	}
	dc.d.Unmanaged = append(dc.d.Unmanaged, refs...)
	for _, ref := range refs {
		dc.r.Printf("declared %s unmanaged", ref)
	}
	return nil
}

func (dc *doctorRun) coherence() {
	for _, o := range dc.orphans() {
		dir := path.Dir(rel(dc.d.Root, o.dest))
		dc.diag(LevelWarning, "orphan-resource", o.name,
			"%s %q is under %s but not declared in %s\n"+
				"         -> declare it as the project's own, and souk leaves it alone:\n"+
				"              unmanaged:\n"+
				"                - %s\n"+
				"         -> souk sync --prune          (delete it)",
			o.typ, o.name, dir, DescriptorName, registryPath(o.typ, o.name))
	}

	for _, res := range dc.res {
		if res.Type == TypeBundle {
			dc.bundleState(res)
			continue
		}
		if line := dc.d.skipped(res); line != "" {
			dc.diag(LevelInfo, "skipped-resource", res.Name, "%s", line)
		}
		missing, drifted := dc.d.copyStates(res, dc.lock)
		switch {
		case len(missing) > 0:
			dc.diag(LevelError, "resource-missing", res.Name,
				"%s %q is declared in %s but missing from %s; run `souk sync`",
				res.Type, res.Name, DescriptorName, strings.Join(missing, ", "))
		case len(drifted) > 0:
			keep := "souk contribute           (keep the change: push it to the registry as a branch)"
			if !dc.d.activeIn(res, drifted) {
				keep = fmt.Sprintf("souk harness use <name>   (%s is not the copy written for %s: contribute from a harness it is written for)",
					strings.Join(drifted, ", "), dc.d.Harness.name)
			}
			dc.diag(LevelWarning, "digest-drifted", res.Name,
				"%s %q differs from the digest %s records: the next sync overwrites it, with a visible diff in git\n"+
					"         -> souk sync --restore       (restore it now)\n"+
					"         -> %s\n"+
					"         -> or drop the entry and declare `unmanaged: [%s]`",
				res.Type, res.Name, LockName, keep, registryPath(res.Type, res.Name))
		}
	}

	exclude, prefix := excludeFile(dc.d.Root)
	for _, c := range leftoverCopies(dc.d, dc.lock, dc.res, excludedEntries(exclude, prefix)) {
		p := rel(dc.d.Root, c.dest)
		if c.drifted {
			dc.diag(LevelWarning, "leftover-copy", c.res.Name,
				"%s %q is still at %s, which this machine no longer writes, and differs from the digest %s records: sync leaves it in place\n"+
					"         -> delete it by hand once the change is kept elsewhere",
				c.res.Type, c.res.Name, p, LockName)
			continue
		}
		dc.diag(LevelWarning, "leftover-copy", c.res.Name,
			"%s %q is still at %s, which this machine no longer writes; run `souk sync` to delete it",
			c.res.Type, c.res.Name, p)
	}

	dc.unmanagedState()
	dc.registryContents()
	dc.shadowing()
	dc.lockState()
}

// unmanagedState checks the `unmanaged:` list against the filesystem. It is a
// warning and not the error a missing managed resource gets, because there is
// no source to restore it from: no command fixes this, only an editor does -
// either the directory comes back, or the line goes.
func (dc *doctorRun) unmanagedState() {
	for _, ref := range dc.d.Unmanaged {
		typ, name := unmanagedType(ref)
		if dc.d.unmanagedState(typ, name) != StateMissing {
			continue
		}
		var at []string
		for _, dir := range dc.d.dirs(typ) {
			at = append(at, path.Join(dir, name))
		}
		dc.diag(LevelWarning, "unmanaged-missing", name,
			"%s %q is declared unmanaged in %s but there is nothing at %s\n"+
				"         -> restore the directory, or drop the line: souk cannot install it",
			typ, name, DescriptorName, strings.Join(at, ", "))
	}
}

// registryContents checks every declared resource against the path registry it
// comes from: a local registry is right there, so a resource it no longer
// carries is an error rather than a guess.
func (dc *doctorRun) registryContents() {
	for _, res := range dc.res {
		if !res.Source.IsPath() {
			continue
		}
		reg := dc.registry(res.Source)
		if reg == nil {
			continue // reported once, as an unreachable registry
		}
		if !reg.has(res.Type, res.Path) {
			dc.diag(LevelError, "resource-not-in-registry", res.Name,
				"registry %s no longer contains the %s %s declared in %s",
				reg.name, res.Type, res.Path, DescriptorName)
		}
	}
}

// shadowing is the only place souk looks inside the user's home, read-only: a
// harness loads the user and the project resources together, so two homonyms
// behave in a way that depends on the machine and is invisible from the
// project. The home directories are those the machine's harness reads. An
// absent or unreadable home is skipped in silence.
func (dc *doctorRun) shadowing() {
	home, err := userHome()
	if err != nil || home == "" {
		return
	}
	for _, res := range dc.res {
		var found []string
		for _, dir := range dc.d.Harness.loads(res.Type, true) {
			p := filepath.Join(home, filepath.FromSlash(dir), res.Name)
			if _, err := os.Stat(p); err == nil {
				found = append(found, p)
			}
		}
		if len(found) == 0 {
			continue
		}
		dc.diag(LevelWarning, "shadowed-resource", res.Name,
			"%s %q is installed at user level too\n"+
				"           project: %s\n"+
				"           user:    %s\n"+
				"         -> rename the project one with `as`; souk does not touch the user's home",
			res.Type, res.Name, dc.d.relDests(res), strings.Join(found, ", "))
	}
}

// lockState judges the lock itself: present, committed, and coherent with the
// descriptor entry by entry.
func (dc *doctorRun) lockState() {
	deferred := dc.d.Deferred(dc.lock)
	if deferred > 0 {
		dc.diag(LevelInfo, "deferred-entries", "",
			"%s. %s is not compared with %s until then: run `souk sync --check`",
			deferredMessage(deferred), LockName, DescriptorName)
	}
	if dc.lock == nil {
		dc.diag(LevelWarning, "lock-missing", "",
			"%s does not exist; run `souk sync` and commit it", LockName)
		return
	}
	if inGitRepo(dc.d.Root) {
		if out, err := git(dc.d.Root, "status", "--porcelain", "--", LockName); err == nil && out != "" {
			dc.diag(LevelWarning, "lock-uncommitted", "",
				"%s is not committed: a fresh worktree would not know what to materialise", LockName)
		}
	}
	if deferred > 0 {
		return
	}
	for _, line := range lockIncoherence(dc.d, dc.lock, dc.res) {
		dc.diag(LevelError, "lock-out-of-date", "",
			"%s does not match %s: %s; run `souk sync`", LockName, DescriptorName, line)
	}
}

// lockIncoherence compares the lock with the descriptor on everything the
// descriptor alone determines: the destinations, and the source and registry
// path of every entry. `resolved` and `digest` are left out - they describe the
// registry and the tree, which have their own checks.
func lockIncoherence(d *Descriptor, lock *Lock, res []Resource) []string {
	var out []string
	want := map[string][]LockEntry{}
	for _, r := range res {
		want[r.Type] = append(want[r.Type], LockEntry{Name: r.Name, Source: lockSource(r.Source), Path: r.Path})
	}
	for _, typ := range []string{TypeSkill, TypePlugin, TypeRule} {
		got := lock.list(typ)
		// entryDiff compares by name on source, resolved and path; the lock
		// entries are stripped of what the descriptor does not determine.
		bare := make([]LockEntry, 0, len(got))
		for _, e := range got {
			bare = append(bare, LockEntry{Name: e.Name, Source: e.Source, Path: e.Path})
		}
		out = append(out, entryDiff(typ, bare, want[typ])...)
	}
	return out
}

// ---------------------------------------------------------------- artefacts

func (dc *doctorRun) artefacts() {
	dc.caseCollisions()
	for _, res := range dc.res {
		dc.registrySymlinks(res)
		for _, dest := range dc.d.dests(res) {
			dc.artefact(res, dest)
		}
	}
	dc.loadedTwice()
}

// artefact checks the copy of a resource at one of its destinations.
func (dc *doctorRun) artefact(res Resource, dest string) {
	if _, err := os.Lstat(dest); err != nil {
		return // already an error: the resource is missing
	}
	dc.unsafePaths(res, dest)
	if res.Type == TypeRule {
		dc.rule(res, dest)
		return
	}
	if res.Type == TypeBundle {
		// A bundle publishes a Taskfile, not a manifest, so there is no
		// frontmatter to judge. Its managed zone is two paths - the
		// taskfile `dest` already named, and the scripts directory beside
		// it - and nothing under `<resources_dir>/` is walked: the project
		// owns that, and souk does not report on it.
		_, also := bundleDests(dc.d.Root, res.Name)
		for _, p := range also {
			dc.unsafePaths(res, p)
		}
		return
	}
	if res.Type == TypePlugin {
		dc.plugin(res, dest)
		return
	}
	dc.skill(res, dest)
}

// pluginRoot is how a plugin's hooks and MCP servers name a file of their own.
var pluginRoot = regexp.MustCompile(`\$\{CLAUDE_PLUGIN_ROOT\}/([^\s"'\\]+)`)

// plugin checks what a plugin needs to run. A dependency not installed beside
// it keeps Claude Code from loading the plugin at all. A path under
// ${CLAUDE_PLUGIN_ROOT} that its hooks or MCP servers name and the installed
// tree does not carry is a hook or a server that fails when Claude Code starts
// it - most likely a script kept outside the set souk installs.
func (dc *doctorRun) plugin(res Resource, dest string) {
	m, _ := readManifest(dest)
	for _, dep := range m.dependencies() {
		if !hasPluginManifest(filepath.Join(filepath.Dir(dest), dep)) {
			dc.diag(LevelError, "plugin-dependency-missing", res.Name,
				"plugin %q depends on plugin %q, which is not installed, so Claude Code does not load it\n"+
					"         -> souk plugins add %s",
				res.Name, dep, dep)
		}
	}
	for _, f := range []string{"hooks/hooks.json", ".mcp.json"} {
		b, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(f)))
		if err != nil {
			continue
		}
		var missing []string
		for _, m := range pluginRoot.FindAllSubmatch(b, -1) {
			p := path.Clean(string(m[1]))
			if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(p))); err != nil && !slices.Contains(missing, p) {
				missing = append(missing, p)
			}
		}
		for _, p := range missing {
			dc.diag(LevelWarning, "plugin-path-missing", res.Name,
				"plugin %q: %s names ${CLAUDE_PLUGIN_ROOT}/%s, which is not installed\n"+
					"         -> keep the file under scripts/ or bin/ in the registry, or name it with a ./ path in plugin.json",
				res.Name, f, p)
		}
	}
}

// loadedTwice warns about a skill installed both alone and inside a plugin
// that loads it: Claude Code loads it twice, once under each name. The
// plugin's skills are the SKILL.md files of its installed tree, which keeps
// the registry's relative paths.
func (dc *doctorRun) loadedTwice() {
	for _, pl := range dc.res {
		if pl.Type != TypePlugin {
			continue
		}
		t, err := readResource(dc.d, pl)
		if err != nil {
			continue
		}
		for _, f := range t {
			if path.Base(f.path) != SkillManifest {
				continue
			}
			p := path.Join(pl.Path, path.Dir(f.path))
			for _, sk := range dc.res {
				if sk.Type == TypeSkill && sk.Source.Ident() == pl.Source.Ident() && sk.Path == p {
					dc.diag(LevelWarning, "skill-loaded-twice", sk.Name,
						"skill %q is installed alone and inside plugin %q, so Claude Code loads it twice\n"+
							"         -> souk skills rm %s       (keep it through the plugin)",
						sk.Name, pl.Name, sk.Name)
				}
			}
		}
	}
}

// caseCollisions catches two resources of one type whose names differ only by
// case: they collide on APFS and NTFS, where only one of the two survives.
func (dc *doctorRun) caseCollisions() {
	for _, typ := range []string{TypeSkill, TypeRule} {
		seen := map[string]string{}
		for _, m := range destinations(dc.d, typ) {
			// a collision is within one directory: the same name in two is a copy
			k := filepath.Dir(m.dest) + "\x00" + strings.ToLower(m.name)
			if prev, dup := seen[k]; dup {
				dc.diag(LevelError, "case-collision", m.name,
					"%ss %q and %q differ only by case and collide on a case-insensitive filesystem",
					typ, prev, m.name)
				continue
			}
			seen[k] = m.name
		}
	}
}

// registrySymlinks judges what a path registry ships, which the check on the
// managed copy cannot see: a symlink upstream is refused at read time, so it
// never reaches the destination to be found there.
func (dc *doctorRun) registrySymlinks(res Resource) {
	if !res.Source.IsPath() {
		return
	}
	reg := dc.registry(res.Source)
	if reg == nil || !reg.has(res.Type, res.Path) {
		return
	}
	_, err := materialise(filepath.Join(reg.root, filepath.FromSlash(res.Path)), res)
	if e, ok := err.(*Error); ok && e.DiagCode == "unsafe-path" {
		dc.diag(LevelError, "unsafe-path", res.Name, "%s", e.Message)
	}
}

// unsafePaths rejects what may not live in a materialised resource: a symlink,
// whatever it points at, and therefore any absolute path a tree could carry.
// It also catches two files of one resource differing only by case.
func (dc *doctorRun) unsafePaths(res Resource, dest string) {
	seen := map[string]string{}
	filepath.WalkDir(dest, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		r := rel(dc.d.Root, p)
		if e.Type()&fs.ModeSymlink != 0 {
			target, _ := os.Readlink(p)
			dc.diag(LevelError, "unsafe-path", res.Name,
				"%s %q carries the symlink %s -> %s, which a materialised resource may not hold",
				res.Type, res.Name, r, target)
			return nil
		}
		if e.IsDir() {
			return nil
		}
		k := strings.ToLower(p)
		if prev, dup := seen[k]; dup {
			dc.diag(LevelError, "case-collision", res.Name,
				"%s %q carries %s and %s, which differ only by case",
				res.Type, res.Name, rel(dc.d.Root, prev), r)
		}
		seen[k] = p
		return nil
	})
}

// frontmatterDoc is the subset of a frontmatter doctor judges. The pointers say
// whether a key is there at all, which is the difference between an error and a
// warning.
type frontmatterDoc struct {
	Name        *string   `yaml:"name"`
	Description *string   `yaml:"description"`
	Paths       yaml.Node `yaml:"paths"`
}

// parseFrontmatter reads the leading `---` block; ok is false when there is none.
func parseFrontmatter(b []byte) (frontmatterDoc, bool) {
	start, stop, ok := frontmatter(b)
	if !ok {
		return frontmatterDoc{}, false
	}
	var fm frontmatterDoc
	if err := yaml.Unmarshal(b[start:stop], &fm); err != nil {
		return frontmatterDoc{}, false
	}
	return fm, true
}

func (dc *doctorRun) skill(res Resource, dest string) {
	manifest := filepath.Join(dest, SkillManifest)
	b, err := os.ReadFile(manifest)
	if err != nil {
		dc.diag(LevelError, "skill-without-manifest", res.Name,
			"skill %q has no %s: Claude Code does not load it", res.Name, SkillManifest)
		return
	}
	if n := bytes.Count(b, []byte("\n")) + 1; n > maxManifestLines {
		dc.diag(LevelWarning, "manifest-too-long", res.Name,
			"skill %q: %s is %d lines, over the %d that load reliably; move the detail into attached files",
			res.Name, SkillManifest, n, maxManifestLines)
	}
	fm, ok := parseFrontmatter(b)
	if !ok || fm.Name == nil || fm.Description == nil {
		dc.diag(LevelError, "incomplete-frontmatter", res.Name,
			"skill %q: %s needs a frontmatter with both `name` and `description`", res.Name, SkillManifest)
		return
	}
	if *fm.Name != res.Name {
		dc.diag(LevelError, "name-mismatch", res.Name,
			"skill %q: %s declares name %q, which is not the directory name: Claude Code loads it under the name it declares",
			res.Name, SkillManifest, *fm.Name)
	}
	dc.description(res, *fm.Description)
}

func (dc *doctorRun) description(res Resource, desc string) {
	switch {
	case strings.TrimSpace(desc) == "":
		dc.diag(LevelWarning, "empty-description", res.Name,
			"%s %q has an empty `description`: nothing tells Claude Code when to load it", res.Type, res.Name)
	case len(desc) > maxDescription:
		dc.diag(LevelWarning, "long-description", res.Name,
			"%s %q has a %d character `description`, over the %d that fit", res.Type, res.Name, len(desc), maxDescription)
	}
}

func (dc *doctorRun) rule(res Resource, dest string) {
	// A rule is a tree, and Claude Code reads that tree recursively: every
	// `.md` in it is a rule file, so every one of them is judged.
	filepath.WalkDir(dest, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		if fm, ok := parseFrontmatter(b); ok && !fm.Paths.IsZero() {
			if err := fm.Paths.Decode(&[]string{}); err != nil {
				dc.diag(LevelError, "invalid-paths", res.Name,
					"rule %q: `paths` in %s must be a list of strings, or Claude Code silently does not load it",
					res.Name, rel(dc.d.Root, p))
			}
		}
		return nil
	})
	// The description lives in the README at the rule's root, which is registry
	// metadata materialisation leaves behind: it is judged where it lives, in
	// the local registry the rule comes from.
	if !res.Source.IsPath() {
		return
	}
	reg := dc.registry(res.Source)
	if reg == nil || !reg.has(res.Type, res.Path) {
		return
	}
	src, err := os.ReadFile(filepath.Join(reg.root, filepath.FromSlash(res.Path), RuleManifest))
	if err != nil {
		dc.diag(LevelWarning, "rule-without-description", res.Name,
			"rule %q in registry %s has no %s, so `souk rules ls -a` cannot describe it",
			res.Name, reg.name, RuleManifest)
		return
	}
	fm, ok := parseFrontmatter(src)
	if !ok || fm.Description == nil || strings.TrimSpace(*fm.Description) == "" {
		dc.diag(LevelWarning, "rule-without-description", res.Name,
			"rule %q in registry %s has no frontmatter `description` in its %s, so `souk rules ls -a` cannot describe it",
			res.Name, reg.name, RuleManifest)
		return
	}
	dc.description(res, *fm.Description)
}

// ------------------------------------------------------------------ bundles

// bundleChecks are the bundle checks that judge the project as a whole rather
// than one resource at a time: what the registry publishes, the marked block in
// the project's own taskfile, and the task names two installed bundles both
// define. A project that declares no bundle has none of it.
//
// Nothing here reads `<resources_dir>/`. The seed zone belongs to the project
// from the moment it lands, and no diagnostic may name a file under it.
func (dc *doctorRun) bundleChecks() {
	bundles := bundlesOf(dc.res)
	if len(bundles) == 0 {
		return
	}
	dc.bundleTaskfiles(bundles)
	dc.blockState()
	dc.taskCollisions(bundles)
}

// bundleTaskfiles is check 1: what makes a registry directory a bundle is the
// taskfile at its root, so a declared bundle without one is an error. Only a
// path registry is judged - reading a git one costs a clone, which is the same
// line registryContents draws. That a declared bundle is published at all is
// registryContents' check, here as everywhere else.
func (dc *doctorRun) bundleTaskfiles(bundles []Resource) {
	for _, res := range bundles {
		if !res.Source.IsPath() {
			continue
		}
		reg := dc.registry(res.Source)
		if reg == nil || !reg.has(res.Type, res.Path) {
			continue // reported as unreachable, or as no longer published
		}
		if bundleHasTaskfile(filepath.Join(reg.root, filepath.FromSlash(res.Path))) {
			continue
		}
		dc.diag(LevelError, "bundle-without-taskfile", res.Name,
			"bundle %q in registry %s has no %s at its root: a bundle is one taskfile, plus the scripts it calls and the resources it seeds",
			res.Name, reg.name, BundleTaskfile)
	}
}

// bundleState is check 3, for one bundle: the managed zone under `.souk/bundles`
// against the digest the lock records. The seed zone is in no digest and is not
// read, so an edited resource can never reach this.
func (dc *doctorRun) bundleState(res Resource) {
	switch dc.d.state(res, dc.lock) {
	case StateMissing:
		dc.diag(LevelError, "resource-missing", res.Name,
			"bundle %q is declared in %s but %s is missing; run `souk sync`",
			res.Name, DescriptorName, dc.d.relDests(res))
	case StateDrifted:
		dc.diag(LevelWarning, "digest-drifted", res.Name,
			"bundle %q: the managed zone under %s is not what %s pins: the next sync overwrites it\n%s"+
				"         -> souk sync --restore       (restore it now)\n"+
				"         -> souk contribute           (keep the change: push it to the registry as a branch)",
			res.Name, BundlesDir, LockName, dc.bundleDriftNotes(res))
	}
}

// bundleDriftNotes names the managed files that diverged, because the fix is a
// file while the diagnostic names a bundle. It needs what the bundle publishes,
// which souk reads without the network or not at all: from the path registry
// the entry names, or from the content cache at the revision the lock pins.
// With neither, the digest alone says the zone diverged and no file is named.
func (dc *doctorRun) bundleDriftNotes(res Resource) string {
	cur, err := readResource(dc.d, res)
	if err != nil {
		return ""
	}
	want, ok := dc.bundlePublishes(res)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, note := range driftNotes(cur, want) {
		fmt.Fprintf(&b, "         %s\n", strings.TrimSpace(note))
	}
	return b.String()
}

// bundlePublishes is the managed zone the bundle should carry, read offline.
func (dc *doctorRun) bundlePublishes(res Resource) (tree, bool) {
	src := ""
	if res.Source.IsPath() {
		if reg := dc.registry(res.Source); reg != nil && reg.has(res.Type, res.Path) {
			src = filepath.Join(reg.root, filepath.FromSlash(res.Path))
		}
	} else if e, ok := dc.lock.entry(res.Type, res.Name); ok && e.Resolved != "" {
		if p, hit := dc.cache.content(res.Source, e.Resolved, res.Path); hit {
			src = p
		}
	}
	if src == "" {
		return nil, false
	}
	t, err := materialise(src, res)
	if err != nil {
		return nil, false // already reported: an unsafe path, or no taskfile
	}
	managed, _ := bundleZones(t, res.Name)
	return managed, true
}

// blockState is check 4: the marked block has to be in the project's taskfile
// and point at the aggregator. A block that is missing, or that no longer says
// what souk writes, is a warning rather than an error - `sync` repairs it
// mechanically, and the same code decides here and there what it should say.
func (dc *doctorRun) blockState() {
	_, action, err := blockPlan(dc.d.Root, true)
	if err != nil || action == ActionUnchanged {
		return
	}
	dc.diag(LevelWarning, "taskfile-block", "",
		"the souk block in %s does not include %s, so none of the bundles' tasks reach `task`\n"+
			"         -> souk sync                 (write the block)",
		ProjectTaskfile, path.Join(BundlesDir, AggregatorName))
}

// taskCollisions is check 5. Task refuses to run *anything* when two included
// taskfiles define one name, and the message it prints names the include rather
// than the bundles - so souk reads the `tasks:` keys of the installed taskfiles
// and says which two bundles collided over which task. That is real work, which
// is why it lives here and not in `sync`.
func (dc *doctorRun) taskCollisions(bundles []Resource) {
	owner := map[string]string{}
	for _, res := range bundles {
		for _, task := range publishedTasks(dc.d.Root, res) {
			prev, dup := owner[task]
			if !dup {
				owner[task] = res.Name
				continue
			}
			dc.diag(LevelError, "task-collision", res.Name,
				"bundles %q and %q both define the task %q, and Task then refuses to run anything at all\n"+
					"         -> keep one of the two, in %s:\n"+
					"              - name: %s\n"+
					"                excludes: [%s]",
				prev, res.Name, task, DescriptorName, res.Name, task)
		}
	}
}

// publishedTasks are the task names an installed bundle brings to the project:
// the `tasks:` keys of its managed taskfile, in the order the file writes them,
// less the ones the entry's `excludes` drops from the aggregator's include. An
// unreadable or task-less taskfile publishes nothing: it is missing or drifted,
// which is check 3's to report.
func publishedTasks(root string, res Resource) []string {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(BundlesDir),
		filepath.FromSlash(installedTaskfile(res.Name))))
	if err != nil {
		return nil
	}
	var doc struct {
		Tasks yaml.Node `yaml:"tasks"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil || doc.Tasks.Kind != yaml.MappingNode {
		return nil
	}
	var out []string
	for i := 0; i+1 < len(doc.Tasks.Content); i += 2 {
		if name := doc.Tasks.Content[i].Value; !slices.Contains(res.Excludes, name) {
			out = append(out, name)
		}
	}
	return out
}

// -------------------------------------------------------------- integration

func (dc *doctorRun) integration() {
	dc.reachability()
	if !inGitRepo(dc.d.Root) {
		return
	}
	for _, f := range dc.fixable() {
		dc.diag(f.Level, f.Code, f.Resource, "%s", f.Message)
	}
	if execs := dc.executables(); len(execs) > 0 && gitConfig(dc.d.Root, "core.filemode") == "false" {
		dc.diag(LevelWarning, "filemode-off", "",
			"core.filemode=false while the managed tree carries executable files, so their digest diverges at every checkout\n"+
				"         -> git update-index --chmod=+x %s", strings.Join(execs, "\n            git update-index --chmod=+x "))
	}
}

// reachability asks every declared source whether it is still there: a path
// registry is a directory to stat, a git one a ref to resolve.
func (dc *doctorRun) reachability() {
	for _, src := range dc.sources() {
		if src.IsPath() {
			if dc.registry(src) == nil {
				dc.diag(LevelWarning, "registry-unreachable", "",
					"registry %s is not a readable directory", src.String())
			}
			continue
		}
		if dc.resolved(src, "") == "" {
			dc.diag(LevelWarning, "registry-unreachable", "",
				"registry %s cannot be reached", src.String())
		}
	}
}

// executables lists the managed files carrying the execute bit, project
// relative: what the core.filemode warning has to name.
func (dc *doctorRun) executables() []string {
	var out []string
	for _, res := range dc.res {
		for _, dest := range dc.d.dests(res) {
			t, err := readAt(dc.d, res, dest)
			if err != nil {
				continue
			}
			for _, f := range t {
				if f.exec {
					out = append(out, rel(dc.d.Root, filepath.Join(dc.d.treeRoot(res, dest), filepath.FromSlash(f.path))))
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// -------------------------------------------------------------------- --fix

// fixable are the integration checks that have a mechanical fix, computed in
// one place: the report emits them and --fix acts on exactly what they raise,
// so a check and its fix can never disagree. It assumes a git repository.
func (dc *doctorRun) fixable() []Diagnostic {
	var out []Diagnostic
	for _, res := range dc.uncommittedInIndex() {
		paths := dc.tracked(res)
		what := "is not committed"
		if res.Commit {
			what = "is committed only for commit_harnesses"
		}
		out = append(out, Diagnostic{Level: LevelWarning, Code: "uncommitted-resource-tracked", Resource: res.Name,
			Message: fmt.Sprintf("%s %q %s but git tracks %s, so the next commit still carries it\n"+
				"         -> git rm -r --cached %s\n"+
				"         -> souk doctor --fix          (runs it, the files stay on disk)",
				res.Type, res.Name, what, strings.Join(paths, ", "), strings.Join(paths, " "))})
	}
	listed := gitignoreBlock(dc.d.Root)
	for _, res := range dc.res {
		if !res.Commit {
			continue
		}
		var hit []string
		for _, p := range committedPatterns(dc.d, res) {
			if listed[p] {
				hit = append(hit, p)
			}
		}
		if len(hit) > 0 {
			out = append(out, Diagnostic{Level: LevelWarning, Code: "committed-resource-ignored", Resource: res.Name,
				Message: fmt.Sprintf("%s %q is committed but the souk block in %s ignores %s, so git never sees it\n"+
					"         -> souk doctor --fix          (rewrites the block)", res.Type, res.Name, GitignoreName, strings.Join(hit, ", "))})
		}
	}
	if convertsNewlines(dc.d.Root) && !hasTextAttribute(dc.d.Root, managedDirs(dc.d)) {
		out = append(out, Diagnostic{Level: LevelWarning, Code: "gitattributes-missing-text",
			Message: fmt.Sprintf("git may convert the newlines of the managed tree, which makes every digest diverge\n"+
				"         -> souk doctor --fix          (adds %s to .gitattributes)",
				strings.Join(textPatterns(dc.d), " and "))})
	}
	return out
}

// fix is the mechanical half of the integration checks, and nothing else: it
// untracks the resources kept out of git, rewrites the souk block in
// .gitignore, and puts the `-text` patterns into .gitattributes, each only when
// the run raised the check it answers. None of them deletes a file from disk,
// so it needs no --force.
func (dc *doctorRun) fix() error {
	if !inGitRepo(dc.d.Root) {
		return nil
	}
	rewrote := false // one rewrite answers every committed-resource-ignored
	for _, f := range dc.fixable() {
		var err error
		switch f.Code {
		case "gitattributes-missing-text":
			err = dc.addTextAttribute()
		case "committed-resource-ignored":
			if rewrote {
				continue
			}
			if err = syncGitignore(dc.d.Root, ignored(dc.d, dc.res)); err == nil {
				rewrote = true
				dc.r.Printf("rewrote the souk block in %s", GitignoreName)
			}
		case "uncommitted-resource-tracked":
			err = dc.untrack(f.Resource)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// uncommittedInIndex are the resources git still has in its index at a path
// they are kept out of git at.
func (dc *doctorRun) uncommittedInIndex() []Resource {
	var out []Resource
	for _, res := range dc.res {
		if dc.tracked(res) != nil {
			out = append(out, res)
		}
	}
	return out
}

// untrack takes one resource out of the index, leaving its files on disk.
func (dc *doctorRun) untrack(name string) error {
	for _, res := range dc.uncommittedInIndex() {
		if res.Name != name {
			continue
		}
		for _, dest := range dc.tracked(res) {
			if _, err := git(dc.d.Root, "rm", "-r", "--cached", "--quiet", "--", dest); err != nil {
				return errf(ExitConfig, "git-failed", "cannot untrack %s: %v", dest, err)
			}
			dc.r.Printf("untracked %s", dest)
		}
	}
	return nil
}

// tracked are the paths of a resource kept out of git that git has in its
// index, project relative: every directory souk can write it into, except
// those covering commit_harnesses when it is committed.
func (dc *doctorRun) tracked(res Resource) []string {
	var out []string
	for _, dir := range dc.d.everyDir(res.Type) {
		if res.Commit && slices.Contains(typeDirs(res.Type, dc.d.CommitHarnesses), dir) {
			continue
		}
		p := path.Join(dir, res.Name)
		if files, err := git(dc.d.Root, "ls-files", "--", p); err == nil && files != "" {
			out = append(out, p)
		}
	}
	return out
}

// addTextAttribute appends the missing `-text` patterns to .gitattributes,
// leaving every other line where it is.
func (dc *doctorRun) addTextAttribute() error {
	path := filepath.Join(dc.d.Root, ".gitattributes")
	b, _ := os.ReadFile(path)
	body := string(b)
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	var added []string
	for _, p := range textPatterns(dc.d) {
		if hasTextAttribute(dc.d.Root, []string{strings.TrimSuffix(p, "/** -text")}) {
			continue
		}
		body += p + "\n"
		added = append(added, p)
	}
	if err := writeFileAtomic(path, []byte(body), 0o644); err != nil {
		return err
	}
	dc.r.Printf("added %s to .gitattributes", strings.Join(added, " and "))
	return nil
}

// textPatterns are the `-text` lines the project needs: one per directory souk
// writes on this machine, with `.claude/skills` and `.claude/rules` collapsed
// to `.claude/** -text` when both are among them.
func textPatterns(d *Descriptor) []string {
	dirs := managedDirs(d)
	pair := slices.Contains(dirs, DefaultSkillsDir) && slices.Contains(dirs, DefaultRulesDir)
	var out []string
	for _, dir := range dirs {
		switch {
		case pair && dir == DefaultSkillsDir:
			out = append(out, ".claude/** -text")
		case pair && dir == DefaultRulesDir:
		default:
			out = append(out, dir+"/** -text")
		}
	}
	return out
}

// hasTextAttribute asks git itself whether the managed destinations are already
// covered: whatever pattern spells it, what matters is the resulting attribute.
func hasTextAttribute(root string, dirs []string) bool {
	if !inGitRepo(root) {
		return false
	}
	for _, dir := range dirs {
		out, err := git(root, "check-attr", "text", "--", filepath.ToSlash(filepath.Join(dir, "probe")))
		if err != nil || !strings.HasSuffix(out, ": unset") {
			return false
		}
	}
	return true
}

// ------------------------------------------------------------------ helpers

// managedDirs are the distinct directories skills and rules are materialised
// into, project relative and slash separated.
func managedDirs(d *Descriptor) []string {
	var out []string
	for _, dir := range append(d.dirs(TypeSkill), d.dirs(TypeRule)...) {
		if !slices.Contains(out, dir) {
			out = append(out, dir)
		}
	}
	return out
}

// relDests are a resource's destinations, project relative, as one message
// fragment.
func (d *Descriptor) relDests(res Resource) string {
	var out []string
	for _, dest := range d.dests(res) {
		out = append(out, rel(d.Root, dest))
	}
	return strings.Join(out, ", ")
}

// sources are the distinct sources the descriptor declares, in a stable order:
// what the entries use, then every configured alias, so an alias no entry names
// is still contacted.
func (dc *doctorRun) sources() []Source {
	var out []Source
	seen := map[string]bool{}
	add := func(s Source) {
		if !seen[s.Ident()] {
			seen[s.Ident()] = true
			out = append(out, s)
		}
	}
	for _, res := range dc.res {
		add(res.Source)
	}
	for _, alias := range slices.Sorted(maps.Keys(dc.d.Registries)) {
		if src, err := dc.d.source(alias, 0); err == nil {
			add(src)
		}
	}
	return out
}

// registry scans a path registry once per invocation; nil means unreadable.
func (dc *doctorRun) registry(src Source) *registry {
	if reg, ok := dc.regs[src.Ident()]; ok {
		return reg
	}
	reg, err := scanRegistry(filepath.Join(dc.d.Root, filepath.FromSlash(src.Dir)), src.String())
	if err != nil {
		reg = nil
	}
	dc.regs[src.Ident()] = reg
	return reg
}

// resolved asks a git source what its ref points at now, once per (source, ref);
// an empty answer means the remote could not be reached.
func (dc *doctorRun) resolved(src Source, ref string) string {
	ref = gitRef(src, ref)
	key := srcKey(src, ref)
	if rev, ok := dc.revs[key]; ok {
		return rev
	}
	rev, err := resolveRef(src.Fetch, ref)
	if err != nil {
		rev = ""
	}
	dc.revs[key] = rev
	return rev
}

func rel(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

func inGitRepo(root string) bool {
	_, err := git(root, "rev-parse", "--git-dir")
	return err == nil
}

func gitConfig(root, key string) string {
	out, err := git(root, "config", "--get", key)
	if err != nil {
		return ""
	}
	return out
}

// convertsNewlines reports whether git is configured to rewrite line endings on
// checkout, which is what makes the missing `-text` attribute a problem.
func convertsNewlines(root string) bool {
	c := gitConfig(root, "core.autocrlf")
	return c == "true" || c == "input" || gitConfig(root, "core.eol") == "crlf"
}
