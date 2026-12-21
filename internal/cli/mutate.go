package cli

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// The descriptor mutation commands: `add`, `rm` and `registry` are the only
// writers of souk.yaml, as `sync` is the only writer of the managed
// destinations. Each of them edits the descriptor through the comment-aware
// editor and, for add/rm, ends with an implicit sync.

// mutateData is the --json payload of a mutation: what the descriptor gained or
// lost, and whether the implicit sync ran.
type mutateData struct {
	Entries []string `json:"entries"`
	Synced  bool     `json:"synced"`
}

// typeCommand is the per-type subcommand set: the two writers, the two read
// commands of discovery, and `update`, which re-resolves the source a name
// belongs to.
func typeCommand(typ, section string) func(Globals, []string, *Reporter) error {
	return func(g Globals, args []string, r *Reporter) error {
		if len(args) == 0 {
			// Unreachable from Run, which answers a group with no subcommand
			// with its help: a guard, so no other caller can index args[0].
			return errf(ExitConfig, "no-subcommand", "%ss needs a subcommand", typ)
		}
		sub, rest := args[0], args[1:]
		r.SetCommand(section + " " + sub)
		if typ == TypePlugin && !slices.Contains([]string{"add", "rm", "ls"}, sub) {
			return errf(ExitConfig, "unknown-subcommand", "unknown %s subcommand %q", section, sub)
		}
		switch sub {
		case "add":
			return runAdd(g, typ, section, rest, r)
		case "rm":
			return runRm(g, typ, section, rest, r)
		case "ls":
			return runLs(g, typ, section, rest, r)
		case "info":
			return runInfo(g, typ, section, rest, r)
		case "update":
			return runUpdate(g, typ, rest, r)
		default:
			return errf(ExitConfig, "unknown-subcommand", "unknown %s subcommand %q", section, sub)
		}
	}
}

// opts are the flags add and rm share plus the ones only add has.
type opts struct {
	source  string
	ref     string
	as      string
	include []string
	all     bool
	noSync  bool
	args    []string
}

// namesNothing reports whether an add names no resource, no source and no
// selection: on a terminal, it opens the browser to pick from.
func (o opts) namesNothing() bool {
	return len(o.args) == 0 && o.source == "" && len(o.include) == 0 && o.as == "" && o.ref == "" && !o.all
}

func parseOpts(cmd string, args []string, add bool) (opts, error) {
	var o opts
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, inline, hasInline := strings.Cut(a, "=")
		value := func() (string, error) {
			if hasInline {
				return inline, nil
			}
			if i+1 >= len(args) {
				return "", errf(ExitConfig, "invalid-flag", "flag %s needs a value", name)
			}
			i++
			return args[i], nil
		}
		var err error
		switch {
		case name == "--no-sync":
			o.noSync = true
		case add && name == "--all":
			o.all = true
		case add && name == "--source":
			o.source, err = value()
		case add && name == "--ref":
			o.ref, err = value()
		case add && name == "--as":
			o.as, err = value()
		case add && name == "--include":
			var v string
			if v, err = value(); err == nil {
				o.include = append(o.include, v)
			}
		case strings.HasPrefix(a, "-"):
			err = errf(ExitConfig, "invalid-flag", "%s does not accept %s", cmd, a)
		default:
			o.args = append(o.args, a)
		}
		if err != nil {
			return o, err
		}
	}
	return o, nil
}

func runAdd(g Globals, typ, section string, args []string, r *Reporter) error {
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	o, err := parseOpts(section+" add", args, true)
	if err != nil {
		return err
	}
	entries, err := plan(g, d, typ, o, r)
	if err != nil {
		return err
	}
	if typ == TypePlugin {
		if entries, err = withDependencies(g, d, entries, r); err != nil {
			return err
		}
	}
	e, err := openEditor(d.Root)
	if err != nil {
		return err
	}
	var written []string
	for _, entry := range entries {
		if declared(d, typ, entry) {
			r.Printf("%s %s is already declared in %s", typ, describe(entry), DescriptorName)
			continue
		}
		if err := checkSource(d, entry.Source); err != nil {
			return err
		}
		lines, err := entryLines(entry)
		if err != nil {
			return err
		}
		if err := e.appendItem(section, lines); err != nil {
			return err
		}
		// A plugin names itself; everything else is named by its type.
		line := typ + " " + describe(entry)
		if entry.Plugin != "" {
			line = describe(entry)
		}
		written = append(written, line)
	}
	if len(written) == 0 {
		r.SetData(mutateData{})
		return nil
	}
	nd, err := e.save(d.Root)
	if err != nil {
		return withAsHint(err)
	}
	for _, w := range written {
		r.Printf("added %s to %s", w, DescriptorName)
	}
	// An include that selects nothing is a property of the entry (SPEC section
	// 3), not of the materialisation, so --no-sync - "do not touch the tree" -
	// does not get to skip it. With a sync to follow it is that sync that
	// raises it, message and rollback alike.
	if o.noSync {
		if err := emptySelection(nd, d, typ); err != nil {
			restoreDescriptor(r, d.Root, e.orig, "the entry selects nothing")
			return err
		}
	}
	return finishAdd(g, r, d.Root, e.orig, written, o.noSync)
}

// emptySelection checks the entries the add has just written the way the
// implicit sync would: a literal include must exist in the registry, a glob
// must match something in it. Only a path registry is read - answering for a
// git source means resolving a ref and cloning it, which is what --no-sync
// asked not to happen - so an entry on a source that is not readable offline
// keeps the behaviour it had, and the next sync is what refuses it.
func emptySelection(d, prev *Descriptor, typ string) error {
	for _, e := range d.section(typ) {
		if declared(prev, typ, e) {
			continue
		}
		include := e.Include
		if len(include) == 0 {
			continue
		}
		src, err := d.source(e.Source, e.Line)
		if err != nil || !src.IsPath() {
			continue
		}
		reg, err := scanRegistry(filepath.Join(d.Root, filepath.FromSlash(src.Dir)), src.String())
		if err != nil {
			continue
		}
		for _, pat := range include {
			switch {
			case isGlob(pat):
				if len(reg.match(e.Type, pat)) == 0 {
					return emptyInclude(e, pat, reg)
				}
			case !reg.has(e.Type, pat):
				return notInRegistry(e.Type, pat, reg)
			}
		}
	}
	return nil
}

// checkSource resolves what an entry names before anything is written. A
// refusal the sync raises afterwards cites the spliced entry, and the rollback
// then takes that line away again; raised here, with no entry to cite, an
// alias is blamed at its own `registries:` key - a line the reader can open
// and the site of the mistake - and a source typed on the command line, which
// is written nowhere, stays uncited. An entry the descriptor already carries
// is untouched by this: it keeps citing its own line.
func checkSource(d *Descriptor, source string) error {
	if source == "" {
		return nil // a bare name, which plan refuses
	}
	_, err := d.source(source, 0)
	return err
}

// plan turns one invocation into the entries it writes, always in the long
// form: a name needs a source, and the tool builds its path from the registry
// convention.
func plan(g Globals, d *Descriptor, typ string, o opts, r *Reporter) ([]Entry, error) {
	if o.namesNothing() && interactive(g) {
		return pickEverywhere(g, d, typ, r)
	}
	if typ == TypeBundle {
		return planBundles(d, o)
	}
	if o.all && len(o.include) > 0 {
		return nil, errf(ExitConfig, "conflicting-flags", "--all selects everything: it does not take --include")
	}
	tokens := o.args
	if len(tokens) == 0 {
		if o.source == "" {
			return nil, errf(ExitConfig, "missing-argument", "add needs a name or a url")
		}
		tokens = []string{""} // --source carries the source, the flags the selection
	}
	if len(tokens) > 1 && (o.all || len(o.include) > 0 || o.as != "") {
		return nil, errf(ExitConfig, "invalid-invocation",
			"--include, --all and --as describe one selection: pass one argument at a time")
	}
	if o.as != "" && (o.all || len(o.include) > 1) {
		return nil, errf(ExitConfig, "invalid-as",
			"--as names a single resource, and this invocation selects more than one")
	}
	var out []Entry
	for _, tok := range tokens {
		source, name := o.source, ""
		switch {
		case tok == "":
		case isSourceToken(d, tok, o):
			if o.source != "" {
				return nil, errf(ExitConfig, "conflicting-flags",
					"the source is given twice: as %s and as --source %s", tok, o.source)
			}
			source = tok
		default:
			name = tok
		}
		if name != "" && (o.all || len(o.include) > 0) {
			return nil, errf(ExitConfig, "invalid-invocation",
				"%q already names the resource; --include and --all select on a url", name)
		}
		if name == "" && !o.all && len(o.include) == 0 {
			// Nothing selects a resource, so the source itself is the selection:
			// discovery offers what it holds, and answers for the invocation.
			picked, err := selectFrom(g, d, typ, source, o.ref, r)
			if err != nil {
				return nil, err
			}
			if len(picked) == 0 {
				continue
			}
			if o.as != "" && len(picked) > 1 {
				return nil, errf(ExitConfig, "invalid-as",
					"--as names a single resource, and %d were selected", len(picked))
			}
			out = append(out, Entry{Type: typ, Source: source, Ref: o.ref, Include: picked, As: o.as})
			continue
		}
		if name != "" && source == "" {
			return nil, errf(ExitConfig, "missing-source",
				"%q names no registry; name the one it comes from:\n"+
					"         -> souk %ss add %s --source %s",
				name, typ, name, d.shortFormAlias())
		}
		if name != "" && typ == TypeSkill {
			e, err := skillByName(g, d, source, o.ref, name, o.as == "", r)
			if err != nil {
				return nil, err
			}
			e.As = o.as
			out = append(out, e)
			continue
		}
		include := o.include
		switch {
		case name != "" && typ == TypePlugin:
			p, err := pluginPath(g, d, source, o.ref, name, r)
			if err != nil {
				return nil, err
			}
			include = []string{p}
		case name != "":
			include = []string{registryPath(typ, name)} // a rule's path is fixed by the convention
		case o.all:
			paths, err := allInclude(g, d, typ, source, o.ref, r)
			if err != nil {
				return nil, err
			}
			include = paths
		}
		out = append(out, Entry{Type: typ, Source: source, Ref: o.ref, Include: include, As: o.as})
	}
	return out, nil
}

// skillByName turns a skill name on a source into the entry that selects it.
// A skill is found wherever it sits in the registry, and a plugin's name, when
// plugins may be taken, expands into the skill paths the plugin loads, so the
// entry says what it selects and a skill added upstream does not enter the
// project on the next sync. Plugin names and skill names share one namespace,
// so a name that is both is an error: a silent precedence would install
// something other than what was typed. A registry unreadable here gets the
// convention's path, and the sync that follows reports it.
func skillByName(g Globals, d *Descriptor, source, ref, name string, plugins bool, r *Reporter) (Entry, error) {
	e := Entry{Type: TypeSkill, Source: source, Ref: ref, Include: []string{registryPath(TypeSkill, name)}}
	src, err := d.source(source, 0)
	if err != nil {
		return e, nil
	}
	reg, done, err := openRegistry(g, d, r, src, ref)
	if err != nil {
		return e, nil
	}
	defer done()
	skills := reg.match(TypeSkill, name)
	if paths, ok := reg.plugin(name); ok && plugins {
		if len(skills) > 0 {
			return Entry{}, errf(ExitConfig, "ambiguous-name",
				"registry %s publishes both a plugin and a skill called %q\n"+
					"         -> souk skills add --source %s --include %s   (the plugin's skills)\n"+
					"         -> souk skills add --source %s --include %s   (the skill)",
				reg.name, name, source, strings.Join(paths, ","), source, registryPath(TypeSkill, name))
		}
		return Entry{Type: TypeSkill, Source: source, Ref: ref, Include: paths, Plugin: name}, nil
	}
	if len(skills) == 0 {
		// names are matched without regard to case, as the no-op check does
		skills = slices.DeleteFunc(slices.Clone(reg.paths[TypeSkill]), func(p string) bool {
			return !strings.EqualFold(path.Base(p), name)
		})
	}
	switch len(skills) {
	case 0:
		return Entry{}, notInRegistry(TypeSkill, registryPath(TypeSkill, name), reg)
	case 1:
		e.Include = skills
	}
	return e, nil
}

// withDependencies adds to the entries of a `plugins add` the plugins they
// depend on, transitively, each as an entry of its own on the same source and
// ref: Claude Code does not load a plugin whose dependency is missing, and an
// explicit entry keeps the descriptor saying everything that is installed. A
// dependency the registry does not publish refuses the whole add.
func withDependencies(g Globals, d *Descriptor, entries []Entry, r *Reporter) ([]Entry, error) {
	var out []Entry
	seen := map[string]bool{}
	queue := slices.Clone(entries)
	for len(queue) > 0 {
		e := queue[0]
		queue = queue[1:]
		src, err := d.source(e.Source, 0)
		if err != nil {
			return nil, err
		}
		reg, done, err := openRegistry(g, d, r, src, e.Ref)
		if err != nil {
			return nil, err
		}
		ms, err := reg.selection(e)
		if err != nil {
			done()
			return nil, err
		}
		if !slices.ContainsFunc(ms, func(m match) bool { return !seen[m.name] }) {
			done()
			continue // every plugin it selects is already added
		}
		out = append(out, e)
		for _, m := range ms {
			seen[m.name] = true
			pl, _ := reg.pluginAt(m.path)
			for _, dep := range pl.deps {
				p, err := reg.pluginPath(dep)
				if err != nil {
					done()
					return nil, errf(ExitConfig, "missing-dependency",
						"plugin %q depends on plugin %q, which registry %s does not publish", pl.name, dep, reg.name)
				}
				queue = append(queue, Entry{Type: TypePlugin, Source: e.Source, Ref: e.Ref, Include: []string{p}})
			}
		}
		done()
	}
	return out, nil
}

// pluginPath is where a registry publishes the plugin of that name: a plugin
// is named by its plugin.json, so only the registry can turn the name into the
// path a long-form entry records.
func pluginPath(g Globals, d *Descriptor, source, ref, name string, r *Reporter) (string, error) {
	src, err := d.source(source, 0)
	if err != nil {
		return "", err
	}
	reg, done, err := openRegistry(g, d, r, src, ref)
	if err != nil {
		return "", err
	}
	defer done()
	return reg.pluginPath(name)
}

// isSourceToken reports whether a positional argument names a source rather
// than a resource: a path, a url, or a declared alias standing in for one.
func isSourceToken(d *Descriptor, tok string, o opts) bool {
	if _, ok := d.Registries[tok]; ok && (o.all || len(o.include) > 0) {
		return true
	}
	return isPathSource(tok) || strings.ContainsAny(tok, "/:")
}

// allInclude is what `--all` writes: the convention glob of the type on a
// registry that exposes its directory - a subscription that follows upstream -
// and elsewhere the literal paths the picker would have listed, since there is
// no convention directory a glob could follow.
func allInclude(g Globals, d *Descriptor, typ, source, ref string, r *Reporter) ([]string, error) {
	src, err := d.source(source, 0)
	if err != nil {
		return nil, err
	}
	reg, done, err := openRegistry(g, d, r, src, ref)
	if err != nil {
		return nil, err
	}
	defer done()
	if reg.dirs[typ] {
		return []string{registryDirs[typ] + "/*"}, nil
	}
	return exposed(reg, typ, r)
}

// openRegistry scans a source outside a sync: same clone, same caches, no plan.
func openRegistry(g Globals, d *Descriptor, r *Reporter, src Source, ref string) (*registry, func(), error) {
	s, done, err := newSyncer(g, d, r)
	if err != nil {
		return nil, nil, err
	}
	reg, err := s.registry(src, ref)
	if err != nil {
		done()
		return nil, nil, err
	}
	return reg, done, nil
}

// declared reports whether the descriptor already declares what this entry
// would add, so that adding the same thing twice is a no-op instead of a name
// collision. The question is decided on what the two entries resolve to - the
// same source, ref, path and name - and not on how they are spelled, so two
// entries naming the very same registry resource, through an alias or through
// the path the alias stands for, are one declaration. A glob entry is resolved
// offline too, so a subscription that already selects the resource answers for
// it. The entry is declared when every resource it selects is already
// selected; an entry that resolves to nothing - a source that cannot be read
// offline, or an invalid entry - falls back to comparing the shape.
func declared(d *Descriptor, typ string, e Entry) bool {
	exp := offlineExpander(d)
	want := resolvedKeys(d, e, exp)
	have := map[string]bool{}
	for _, x := range d.section(typ) {
		if sameShape(x, e) {
			return true
		}
		for _, k := range resolvedKeys(d, x, exp) {
			have[k] = true
		}
	}
	if len(want) == 0 {
		return false
	}
	for _, k := range want {
		if !have[k] {
			return false
		}
	}
	return true
}

// resolvedKeys is one comparable string per resource an entry selects: its
// name, source, ref and path. Name and path are folded because the collision
// rule folds them - two destinations differing only by case are one file - and
// the source is not. An entry that resolves to nothing has no keys.
func resolvedKeys(d *Descriptor, e Entry, exp expander) []string {
	rs, err := d.resolve(e, exp)
	if err != nil {
		return nil
	}
	keys := make([]string, 0, len(rs))
	for _, r := range rs {
		keys = append(keys, fmt.Sprintf("%s\x00%s\x00%s\x00%s",
			strings.ToLower(r.Name), r.Source.Ident(), r.Ref, strings.ToLower(r.Path)))
	}
	return keys
}

// offlineExpander resolves a glob entry the way the read commands do, without
// touching the network: from the lock when the last sync covered the entry,
// and otherwise from a path registry read off the disk. A source that cannot
// be read offline stays deferred, as it was before the read.
func offlineExpander(d *Descriptor) expander {
	lock, err := LoadLock(d.Root)
	if err != nil {
		lock = nil
	}
	return func(e Entry, src Source) ([]match, error) {
		if ms := lockPaths(lock, e, src); len(ms) > 0 {
			return ms, nil
		}
		if !src.IsPath() {
			return nil, nil
		}
		reg, err := scanRegistry(filepath.Join(d.Root, filepath.FromSlash(src.Dir)), src.String())
		if err != nil {
			return nil, nil
		}
		ms, err := reg.selection(e)
		if err != nil {
			return nil, nil
		}
		return ms, nil
	}
}

// sameShape reports whether two entries are written the same way, which is the
// answer for the entries resolution cannot decide.
func sameShape(x, e Entry) bool {
	return x.Name == e.Name && x.Source == e.Source && x.Ref == e.Ref && x.As == e.As &&
		slices.Equal(x.Include, e.Include)
}

func describe(e Entry) string {
	if e.Type == TypeBundle {
		return installedName(e)
	}
	if e.As != "" {
		return e.As
	}
	if e.Plugin != "" {
		return fmt.Sprintf("plugin %s (%s)", e.Plugin, plural(len(e.Include), "skill"))
	}
	return e.Source + " " + strings.Join(e.Include, " ")
}

// withAsHint turns the collision the new descriptor triggers into the advice
// that resolves it.
func withAsHint(err error) error {
	if e, ok := err.(*Error); ok && e.DiagCode == "name-collision" {
		e.Message += "; repeat the add with `--as <name>`"
	}
	return err
}

func runRm(g Globals, typ, section string, args []string, r *Reporter) error {
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	o, err := parseOpts(section+" rm", args, false)
	if err != nil {
		return err
	}
	if len(o.args) == 0 {
		return errf(ExitConfig, "missing-argument", "rm needs the name of a declared %s", typ)
	}
	if typ == TypePlugin {
		if err := stillRequired(d, o.args); err != nil {
			return err
		}
	}
	for _, name := range o.args {
		if d, err = remove(d, typ, section, name); err != nil {
			return err
		}
	}
	for _, name := range o.args {
		r.Printf("removed %s %s from %s", typ, name, DescriptorName)
	}
	err = finish(g, r, o.args, o.noSync)
	// The seed zone survives the sync that has just taken the managed files
	// back, so the removal is only fully reported once that sync has run.
	if err == nil && typ == TypeBundle && !o.noSync {
		for _, name := range o.args {
			keptResources(d, name, r)
		}
	}
	return err
}

// stillRequired refuses to remove a plugin another installed plugin depends
// on, unless that one goes in the same command: Claude Code would stop loading
// it. The dependencies are read from the installed tree.
func stillRequired(d *Descriptor, names []string) error {
	named := func(n string) bool {
		return slices.ContainsFunc(names, func(x string) bool { return strings.EqualFold(x, n) })
	}
	exp := offlineExpander(d)
	for _, e := range d.Plugins {
		rs, err := d.resolve(e, exp)
		if err != nil {
			continue
		}
		for _, res := range rs {
			if named(res.Name) {
				continue
			}
			for _, dest := range d.dests(res) {
				m, _ := readManifest(dest)
				for _, dep := range m.dependencies() {
					if named(dep) {
						return errf(ExitConfig, "plugin-required",
							"plugin %q is required by plugin %q, which stays installed\n"+
								"         -> souk plugins rm %s %s   (remove both)",
							dep, res.Name, res.Name, dep)
					}
				}
			}
		}
	}
	return nil
}

// remove deletes one resource from the descriptor: the whole entry when it is
// the only thing that entry declares, and only its path when the entry declares
// more. It reloads the descriptor so the next name works on fresh line numbers.
func remove(d *Descriptor, typ, section, name string) (*Descriptor, error) {
	e, err := openEditor(d.Root)
	if err != nil {
		return nil, err
	}
	// A plugin's name is in its plugin.json, so the entry declaring it is
	// found through what the lock and a path registry know of it.
	var exp expander
	if typ == TypePlugin {
		exp = offlineExpander(d)
	}
	deferred := 0
	for _, entry := range d.section(typ) {
		res, err := d.resolve(entry, exp)
		if err != nil {
			return nil, err
		}
		if len(res) == 0 {
			deferred++ // a glob entry: what it declares needs the registry
			continue
		}
		idx := slices.IndexFunc(res, func(r Resource) bool { return strings.EqualFold(r.Name, name) })
		if idx < 0 {
			continue
		}
		item := e.item(section, entry.Line)
		if item == nil {
			return nil, errf(ExitConfig, "invalid-descriptor",
				"%s:%d: cannot locate the %s entry to remove", DescriptorName, entry.Line, typ)
		}
		if len(res) == 1 {
			e.removeItem(section, item)
		} else if err := e.removeInclude(item, res[idx].Path); err != nil {
			return nil, err
		}
		return e.save(d.Root)
	}
	if deferred > 0 {
		return nil, errf(ExitConfig, "unknown-resource",
			"no %s named %q is declared literally in %s; %d entries select with a glob, so remove or narrow one of those by hand",
			typ, name, DescriptorName, deferred)
	}
	return nil, errf(ExitConfig, "unknown-resource",
		"no %s named %q is declared in %s", typ, name, DescriptorName)
}

// section is the entry list of a resource type.
func (d *Descriptor) section(typ string) []Entry {
	switch typ {
	case TypeRule:
		return d.Rules
	case TypeBundle:
		return d.Bundles
	case TypePlugin:
		return d.Plugins
	}
	return d.Skills
}

// finishAdd is finish for the commands that grow the descriptor. A sync that
// fails leaves an entry every later command re-resolves, so the bytes the
// descriptor had before the write go back on disk; the exit code the sync
// raised - 2, 3 or 4 alike - is the one the command still reports.
func finishAdd(g Globals, r *Reporter, root string, before []byte, entries []string, noSync bool) error {
	err := finish(g, r, entries, noSync)
	if err != nil {
		restoreDescriptor(r, root, before, "the sync failed")
	}
	return err
}

// restoreDescriptor puts back the bytes of souk.yaml verbatim, comments and
// formatting included.
func restoreDescriptor(r *Reporter, root string, before []byte, why string) {
	if err := writeFileAtomic(filepath.Join(root, DescriptorName), before, 0o644); err != nil {
		r.Diag(Diagnostic{Level: LevelWarning, Code: "restore-failed",
			Message: fmt.Sprintf("cannot restore %s: %v", DescriptorName, err)})
		return
	}
	r.Diag(Diagnostic{Level: LevelInfo, Code: "descriptor-restored",
		Message: fmt.Sprintf("%s: %s was restored to what it was before the command", why, DescriptorName)})
}

// finish is the implicit sync every add and rm ends with, unless --no-sync.
func finish(g Globals, r *Reporter, entries []string, noSync bool) error {
	if noSync {
		r.Printf("The tree was not touched: --no-sync. Run `souk sync`.")
		r.SetData(mutateData{Entries: entries})
		return nil
	}
	if err := runSync(g, nil, r); err != nil {
		return err
	}
	r.SetData(mutateData{Entries: entries, Synced: true})
	return nil
}

func loadProject(g Globals) (*Descriptor, error) {
	dir, err := startDir(g)
	if err != nil {
		return nil, err
	}
	root, err := FindRoot(dir)
	if err != nil {
		return nil, err
	}
	return LoadDescriptor(root)
}

// registryData is the --json payload of `registry ls`.
type registryData struct {
	Registries []registryRow `json:"registries"`
}

type registryRow struct {
	Alias  string `json:"alias"`
	Source string `json:"source"`
	// Ref is the channel the alias declares, empty when it declares none: the
	// column is there so `registry ls` says which registries are not on HEAD.
	Ref string `json:"ref,omitempty"`
}

// runRegistry manages the aliases. There is no `set-default`: `default` is a
// reserved alias inside `registries`, written by init and changed by editing
// souk.yaml.
func runRegistry(g Globals, args []string, r *Reporter) error {
	if len(args) == 0 {
		return errf(ExitConfig, "no-subcommand", "registry needs a subcommand") // see typeCommand
	}
	sub, rest := args[0], args[1:]
	r.SetCommand("registry " + sub)
	// The verb is judged before the project is looked for, as in every other
	// group: a subcommand that does not exist is not a reason to go hunting for
	// a descriptor, and the diagnostic must be the same outside a project.
	if !slices.Contains([]string{"ls", "add", "rm"}, sub) {
		return errf(ExitConfig, "unknown-subcommand", "unknown registry subcommand %q", sub)
	}
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	switch sub {
	case "ls":
		if len(rest) > 0 {
			return errf(ExitConfig, "unexpected-argument", "registry ls takes no arguments, got %s", rest[0])
		}
		rows := make([]registryRow, 0, len(d.Registries))
		for alias, reg := range d.Registries {
			rows = append(rows, registryRow{alias, reg.Source, reg.Ref})
		}
		slices.SortFunc(rows, func(a, b registryRow) int { return strings.Compare(a.Alias, b.Alias) })
		r.SetData(registryData{Registries: rows})
		if len(rows) == 0 {
			r.Printf("No registries declared in %s.", DescriptorName)
			return nil
		}
		table := make([][]string, 0, len(rows))
		for _, row := range rows {
			table = append(table, []string{row.Alias, row.Source, row.Ref})
		}
		r.Table([]string{"ALIAS", "SOURCE", "REF"}, table)
		return nil
	case "add":
		return registryAdd(d, rest, r)
	case "rm":
		return registryRm(d, rest, r)
	}
	return nil // unreachable: the verb was judged above
}

// registryRefFlag pulls `--ref` out of `registry add`'s arguments. It is the
// one flag the subcommand takes, so it is read here rather than in a flag set
// the other two subcommands would have to share.
func registryRefFlag(args []string) ([]string, string, error) {
	var rest []string
	ref := ""
	for i := 0; i < len(args); i++ {
		name, val, inline := strings.Cut(args[i], "=")
		if name != "--ref" {
			rest = append(rest, args[i])
			continue
		}
		if !inline {
			if i+1 >= len(args) {
				return nil, "", errf(ExitConfig, "invalid-invocation", "--ref needs a branch, tag or sha")
			}
			i++
			val = args[i]
		}
		if strings.TrimSpace(val) == "" {
			return nil, "", errf(ExitConfig, "invalid-invocation", "--ref needs a branch, tag or sha")
		}
		ref = val
	}
	return rest, ref, nil
}

// registryText is an alias's target as a diagnostic spells it: the source, and
// the channel when there is one.
func registryText(reg Registry) string {
	if reg.Ref == "" {
		return reg.Source
	}
	return reg.Source + " @ " + reg.Ref
}

// registryNode is the value written under the alias: a bare scalar while the
// alias has no channel, so a descriptor that declares none reads exactly as it
// did before bundles' channels existed.
func registryNode(reg Registry) *yaml.Node {
	if reg.Ref == "" {
		return scalar(reg.Source)
	}
	return mapNode("source", scalar(reg.Source), "ref", scalar(reg.Ref))
}

func registryAdd(d *Descriptor, args []string, r *Reporter) error {
	rest, ref, err := registryRefFlag(args)
	if err != nil {
		return err
	}
	if len(rest) != 2 {
		return errf(ExitConfig, "invalid-invocation", "registry add takes an alias and a source")
	}
	alias, source := rest[0], rest[1]
	if !resourceName.MatchString(alias) {
		return errf(ExitConfig, "invalid-name", "%q is not a valid registry alias", alias)
	}
	if ref != "" && isPathSource(source) {
		return errf(ExitConfig, "ref-on-path-source",
			"source %q is a path registry and has no ref", source)
	}
	want := Registry{Source: source, Ref: ref}
	// Two aliases with the same url are legal: the collision rule is about
	// resource names, never urls. The same alias twice is the only no-op, and
	// the channel is part of what "the same" means: re-pointing an alias at
	// another ref is a different registry to every entry that names it.
	if cur, ok := d.Registries[alias]; ok {
		if cur.Source == want.Source && cur.Ref == want.Ref {
			r.Printf("registry %s already points at %s", alias, registryText(want))
			return nil
		}
		return errf(ExitConfig, "alias-in-use",
			"registry %s already points at %s; remove it first or edit %s",
			alias, registryText(cur), DescriptorName)
	}
	e, err := openEditor(d.Root)
	if err != nil {
		return err
	}
	if err := e.setKey("registries", alias, registryNode(want)); err != nil {
		return err
	}
	if _, err := e.save(d.Root); err != nil {
		return err
	}
	r.SetData(mutateData{Entries: []string{alias}})
	r.Printf("added registry %s -> %s", alias, registryText(want))
	return nil
}

func registryRm(d *Descriptor, args []string, r *Reporter) error {
	if len(args) != 1 {
		return errf(ExitConfig, "invalid-invocation", "registry rm takes one alias")
	}
	alias := args[0]
	if _, ok := d.Registries[alias]; !ok {
		return errf(ExitConfig, "unknown-alias", "no registry alias %q is declared in %s", alias, DescriptorName)
	}
	if used := usedBy(d, alias); used != "" {
		return errf(ExitConfig, "alias-in-use",
			"registry %s is still the source of %s; remove those entries first", alias, used)
	}
	e, err := openEditor(d.Root)
	if err != nil {
		return err
	}
	if !e.removeKey("registries", alias) {
		return errf(ExitConfig, "unknown-alias", "no registry alias %q is declared in %s", alias, DescriptorName)
	}
	if _, err := e.save(d.Root); err != nil {
		return err
	}
	r.SetData(mutateData{Entries: []string{alias}})
	r.Printf("removed registry %s", alias)
	return nil
}

// usedBy names what would lose its source if an alias went away.
func usedBy(d *Descriptor, alias string) string {
	var out []string
	for _, e := range d.entries() {
		if e.Source == alias {
			out = append(out, fmt.Sprintf("%s:%d", DescriptorName, e.Line))
		}
	}
	return strings.Join(out, ", ")
}
