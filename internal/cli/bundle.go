package cli

import (
	"bytes"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// BundleTaskfile is the one file a bundle must carry at its root: the taskfile
// it exists to publish. Its presence is what makes a registry directory a
// bundle.
const BundleTaskfile = "Taskfile.yaml"

// The two directories a bundle's tree is read from. Everything else at its
// root - `README.md`, which is the description, and anything souk does not
// know - is not installed: position in the bundle is the only thing that
// decides a file's regime, and there is no third one.
const (
	bundleScripts   = "scripts"
	bundleResources = "resources"
)

// bundleHasTaskfile reports whether a directory a registry publishes under
// `bundles/` is a bundle: the taskfile at its root is what makes it one, and a
// directory without it is published nowhere and installed nowhere.
func bundleHasTaskfile(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, BundleTaskfile))
	return err == nil && st.Mode().IsRegular()
}

// installedTaskfile is the managed taskfile's path under `.souk/bundles`.
func installedTaskfile(name string) string {
	return "includes/Taskfile." + name + ".yaml"
}

// installedScripts is the managed scripts directory under `.souk/bundles`: one
// per bundle, so two bundles never write the same path.
func installedScripts(name string) string { return bundleScripts + "/" + name }

// upstreamManaged is materialiseBundle's managed mapping read backwards: a
// tree rooted at `.souk/bundles` becomes the bundle's own layout, `Taskfile.yaml`
// and `scripts/` at its root, which is what a contribution to the registry needs.
// Paths outside the two managed locations do not belong to the bundle and are
// dropped.
func upstreamManaged(t tree, name string) tree {
	var out tree
	for _, f := range t {
		switch {
		case f.path == installedTaskfile(name):
			f.path = BundleTaskfile
		case strings.HasPrefix(f.path, installedScripts(name)+"/"):
			f.path = bundleScripts + strings.TrimPrefix(f.path, installedScripts(name))
		default:
			continue
		}
		out = append(out, f)
	}
	out.sort()
	return out
}

// seededResources is where a bundle's seed zone sits inside its materialised
// tree. It is not a destination: the destination is `<resources_dir>/<name>`,
// and the prefix is what tells the two regimes apart while the tree travels
// through the cache and the plan.
func seededResources(name string) string { return bundleResources + "/" + name }

// materialiseBundle turns the tree read from the registry into the tree souk
// installs: every path already relative to `.souk/bundles`, except the seeded
// ones, which carry the `resources/<name>/` prefix bundleZones splits back off.
// A file's position decides its regime - `Taskfile.yaml` and `scripts/` are
// managed, `resources/` is seeded - and everything else, the `README.md` first
// of all, is installed nowhere.
func materialiseBundle(src tree, res Resource) (tree, error) {
	var t tree
	for _, f := range src {
		if err := safeBundlePath(f.path, res); err != nil {
			return nil, err
		}
		switch {
		case f.path == BundleTaskfile:
			f.path = installedTaskfile(res.Name)
		case strings.HasPrefix(f.path, bundleScripts+"/"):
			f.path = installedScripts(res.Name) + strings.TrimPrefix(f.path, bundleScripts)
		case strings.HasPrefix(f.path, bundleResources+"/"):
			f.path = seededResources(res.Name) + strings.TrimPrefix(f.path, bundleResources)
		default:
			continue
		}
		t = append(t, f)
	}
	if !slices.ContainsFunc(t, func(f treeFile) bool { return f.path == installedTaskfile(res.Name) }) {
		return nil, errf(ExitConfig, "bundle-without-taskfile",
			"bundle %q has no %s at its root: a bundle is one taskfile, plus the scripts it calls and the resources it seeds",
			res.Name, BundleTaskfile)
	}
	t.sort()
	return t, nil
}

// safeBundlePath refuses a path that would write outside the zone it belongs
// to. readTree yields root-relative paths and refuses symlinks outright, so
// this is the belt to those braces: nothing souk copies escapes the two zones.
func safeBundlePath(p string, res Resource) error {
	clean := filepath.ToSlash(filepath.Clean(p))
	if strings.HasPrefix(p, "/") || clean != p || clean == ".." || strings.HasPrefix(clean, "../") {
		return errf(ExitConfig, "unsafe-path",
			"bundle %q carries the path %s, which does not stay inside the bundle", res.Name, p)
	}
	return nil
}

// bundleZones splits a materialised bundle tree into its two regimes, each path
// relative to the directory it is written under: the managed tree under
// `.souk/bundles`, the seeded one under `<resources_dir>/<name>`.
func bundleZones(t tree, name string) (managed, seed tree) {
	pre := seededResources(name) + "/"
	for _, f := range t {
		if strings.HasPrefix(f.path, pre) {
			f.path = strings.TrimPrefix(f.path, pre)
			seed = append(seed, f)
			continue
		}
		managed = append(managed, f)
	}
	return managed, seed
}

// readBundleManaged reads the installed managed zone of a bundle, rooted at
// `.souk/bundles`, in the shape materialiseBundle produces: what the lock's
// digest is compared against. Nothing under the resources directory is ever
// read - the project owns it, and souk does not report on it.
func readBundleManaged(bundles, name string) (tree, error) {
	taskfile, err := readTree(filepath.Join(bundles, filepath.FromSlash(installedTaskfile(name))))
	if err != nil {
		return nil, err
	}
	if len(taskfile) != 1 {
		return nil, errf(ExitConfig, "unreadable-resource", "%s is not a file", installedTaskfile(name))
	}
	t := tree{{path: installedTaskfile(name), exec: taskfile[0].exec, data: taskfile[0].data}}
	scripts, err := readTree(filepath.Join(bundles, filepath.FromSlash(installedScripts(name))))
	if err == nil {
		for _, f := range scripts {
			t = append(t, treeFile{path: installedScripts(name) + "/" + f.path, exec: f.exec, data: f.data})
		}
	}
	t.sort()
	return t, nil
}

// driftNotes names the managed files that are not what the bundle publishes:
// what `--check` prints on top of the row, because the row names the bundle
// while the fix is a file. Nothing from the seed zone can reach it - the caller
// passes the managed zone alone, which is all souk ever compares.
func driftNotes(cur, want tree) []string {
	have := map[string]treeFile{}
	for _, f := range cur {
		have[f.path] = f
	}
	var out []string
	for _, f := range want {
		g, ok := have[f.path]
		delete(have, f.path)
		switch {
		case !ok:
			out = append(out, "  "+path.Join(BundlesDir, f.path)+" is missing")
		case !bytes.Equal(g.data, f.data) || g.exec != f.exec:
			out = append(out, "  "+path.Join(BundlesDir, f.path)+" differs from what "+LockName+" pins")
		}
	}
	for _, f := range cur {
		if _, ok := have[f.path]; ok {
			out = append(out, "  "+path.Join(BundlesDir, f.path)+" is not part of the bundle any more")
		}
	}
	return out
}

// bundleWrites is the plan for one bundle: the managed zone under
// `.souk/bundles`, rewritten and cleaned of what the bundle no longer
// publishes, and the seed zone under `<resources_dir>/<name>`, where a file is
// written only when it is missing and nothing is ever deleted. An aligned
// managed zone is left alone - its digest says it is byte for byte the tree
// that would be written - while the seed zone is always planned, because no
// digest covers it.
func (d *Descriptor) bundleWrites(res Resource, t tree, aligned bool) []pending {
	managed, seed := bundleZones(t, res.Name)
	bundles := filepath.Join(d.Root, filepath.FromSlash(BundlesDir))
	var out []pending
	if !aligned {
		out = append(out, pending{
			dest:  bundles,
			tree:  managed,
			prune: filepath.Join(bundles, filepath.FromSlash(installedScripts(res.Name))),
		})
	}
	if len(seed) > 0 {
		out = append(out, pending{
			dest: filepath.Join(d.Root, filepath.FromSlash(d.ResourcesDir), res.Name),
			tree: seed,
			seed: true,
		})
	}
	return out
}

// bundleDests is where a bundle's managed zone lives: the installed taskfile
// and the scripts directory. Nothing under `<resources_dir>/` is in the list -
// removing a bundle takes back what souk owns and leaves the rest.
func bundleDests(root, name string) (dest string, also []string) {
	bundles := filepath.Join(root, filepath.FromSlash(BundlesDir))
	return filepath.Join(bundles, filepath.FromSlash(installedTaskfile(name))),
		[]string{filepath.Join(bundles, filepath.FromSlash(installedScripts(name)))}
}
