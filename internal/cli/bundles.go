package cli

import (
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// The bundle commands, in symmetry with `skills`, `rules` and `presets`:
// `ls` reads, `add` and `rm` write the descriptor and end with the implicit
// sync every mutation ends with, and `update` re-resolves the source a bundle
// belongs to. There is no `info` - that is its own ticket - so the verb list is
// what `subs` declares and nothing else answers.

var bundleAddFlags = []flag{
	{"--source", "<alias|url|path>", "the registry to take it from; a bundle needs one"}, refFlag,
	{"--as", "<name>", "install it under another name"},
	includeFlag,
	noSyncFlag,
}

var bundleSubcommands = []subcommand{
	{"ls", "list the declared bundles, or with -a what the registries publish", "", lsFlags},
	{"add", "declare one or more bundles and sync", "<name>...", bundleAddFlags},
	{"rm", "drop declared bundles and sync", "<name>...", []flag{noSyncFlag}},
	{"update", "re-resolve the source a bundle comes from, then sync", "[<name>...]", nil},
}

func runBundles(g Globals, args []string, r *Reporter) error {
	if len(args) == 0 {
		// Unreachable from Run, which answers a group with no subcommand with
		// its help: a guard, so no other caller can index args[0].
		return errf(ExitConfig, "no-subcommand", "bundles needs a subcommand")
	}
	sub, rest := args[0], args[1:]
	r.SetCommand("bundles " + sub)
	switch sub {
	case "ls":
		return bundlesLs(g, rest, r)
	case "add":
		return runAdd(g, TypeBundle, "bundles", rest, r)
	case "rm":
		return runRm(g, TypeBundle, "bundles", rest, r)
	case "update":
		return runUpdate(g, TypeBundle, rest, r)
	default:
		return errf(ExitConfig, "unknown-subcommand", "unknown bundles subcommand %q", sub)
	}
}

// bundleRow is one line of `souk bundles ls`: what the project declares, where
// it comes from and what the bundle says it is for.
type bundleRow struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description,omitempty"`
}

type bundleLsData struct {
	Bundles []bundleRow `json:"bundles"`
}

func bundlesLs(g Globals, args []string, r *Reporter) error {
	d, err := lsProject(g, TypeBundle, "bundles", args, r)
	if d == nil {
		return err
	}
	resources, err := d.Resources()
	if err != nil {
		return err
	}
	dc := newDiscoverer(g, d)
	defer dc.close()
	rows := make([]bundleRow, 0, len(d.Bundles))
	for _, res := range resources {
		if res.Type != TypeBundle {
			continue
		}
		rows = append(rows, bundleRow{
			Name:        res.Name,
			Source:      res.Source.String(),
			Description: bundleDescription(dc, res),
		})
	}
	r.SetData(bundleLsData{Bundles: rows})
	if len(rows) == 0 {
		r.Printf("No bundles declared in %s.", DescriptorName)
		return nil
	}
	table := make([][]string, 0, len(rows))
	for _, row := range rows {
		table = append(table, []string{row.Name, row.Source, listedDescription(row.Description)})
	}
	r.Table([]string{"NAME", "SOURCE", "DESCRIPTION"}, table)
	return nil
}

// bundleDescription reads what a declared bundle says about itself, from the
// registry it comes from. A source that cannot be read is not a reason to
// refuse a listing of the descriptor, so it costs the description and nothing
// more.
func bundleDescription(dc *discoverer, res Resource) string {
	reg, err := dc.registry(res.Source, res.Ref)
	if err != nil {
		return ""
	}
	return reg.description(TypeBundle, res.Path)
}

// planBundles turns one `bundles add` into the entries it writes. A bundle is
// named, never globbed: the name is the entry's `name`, and the flags only say
// where it comes from and what it installs as.
func planBundles(d *Descriptor, o opts) ([]Entry, error) {
	if o.all {
		return nil, errf(ExitConfig, "invalid-flag",
			"bundles add does not take --all: a bundle is declared by name")
	}
	if len(o.args) == 0 {
		return nil, errf(ExitConfig, "missing-argument", "add needs the name of a bundle")
	}
	if len(o.args) > 1 && (o.as != "" || len(o.include) > 0) {
		return nil, errf(ExitConfig, "invalid-invocation",
			"--include and --as describe one bundle: pass one name at a time")
	}
	if len(o.include) > 1 {
		return nil, errf(ExitConfig, "invalid-include",
			"a bundle is one tree, so include holds exactly one registry-root-relative path")
	}
	if o.source == "" {
		return nil, errf(ExitConfig, "missing-source",
			"a bundle names its registry:\n"+
				"         -> souk bundles add %s --source %s",
			strings.Join(o.args, " "), d.shortFormAlias())
	}
	out := make([]Entry, 0, len(o.args))
	for _, name := range o.args {
		out = append(out, Entry{Type: TypeBundle, Name: name,
			Source: o.source, Ref: o.ref, Include: o.include, As: o.as})
	}
	return out, nil
}

// keptResources is what `bundles rm` says about the zone it did not touch.
// Removing a bundle takes back the taskfile and the scripts, which souk owns,
// and leaves `<resources_dir>/<name>/` where it is: those files are the
// project's, were meant to be edited, and souk never deletes them. Saying so
// is the whole point - otherwise the only way to find out is to go and look.
func keptResources(d *Descriptor, name string, r *Reporter) {
	rel := path.Join(d.ResourcesDir, name)
	files := seededFiles(filepath.Join(d.Root, filepath.FromSlash(rel)))
	if len(files) == 0 {
		return
	}
	r.Diag(Diagnostic{Level: LevelInfo, Code: "resources-kept", Resource: name,
		Message: rel + "/ was left in place: " + plural(len(files), "file") +
			" the project owns (" + strings.Join(files, ", ") + ")"})
}

// seededFiles lists what sits under a bundle's seed directory, root-relative
// and in order. It is a listing for a message and nothing more, so an
// unreadable corner is a gap in it rather than a failure, and a symlink counts
// as the entry it is.
func seededFiles(dir string) []string {
	var out []string
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	slices.Sort(out)
	return out
}
