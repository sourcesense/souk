package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var harnessSubcommands = []subcommand{
	{"ls", "list the harnesses, the directories souk writes for each, and what this machine's skips", "", nil},
	{"use", "switch this machine to a harness, in .souk/local.yaml; does not sync", "<name>", nil},
}

func runHarness(g Globals, args []string, r *Reporter) error {
	if len(args) == 0 {
		return errf(ExitConfig, "no-subcommand", "harness needs a subcommand") // see typeCommand
	}
	sub, rest := args[0], args[1:]
	r.SetCommand("harness " + sub)
	if sub != "ls" && sub != "use" {
		return errf(ExitConfig, "unknown-subcommand", "unknown harness subcommand %q", sub)
	}
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	if sub == "ls" {
		if len(rest) > 0 {
			return errf(ExitConfig, "unexpected-argument", "harness ls takes no arguments, got %s", rest[0])
		}
		return harnessLs(d, r)
	}
	if len(rest) != 1 {
		return errf(ExitConfig, "invalid-invocation", "harness use needs exactly one harness name")
	}
	if err := useHarness(d, rest[0]); err != nil {
		return err
	}
	r.SetData(struct {
		Harness string `json:"harness"`
	}{rest[0]})
	r.Printf("Harness: %s. Run souk sync to apply.", rest[0])
	return nil
}

// useHarness writes the machine's harness in `.souk/local.yaml`; back on
// claude, the default, the file is deleted. A custom harness lives only in that
// file, so switching away from one is refused rather than losing it.
func useHarness(d *Descriptor, name string) error {
	if name == d.Harness.name {
		return nil
	}
	if _, ok := lookupHarness(name); !ok {
		return errf(ExitConfig, "unknown-harness", "unknown harness %q; valid names are %s",
			name, strings.Join(harnessNames(), ", "))
	}
	if _, table := lookupHarness(d.Harness.name); !table {
		return errf(ExitConfig, "custom-harness", "%s defines the custom harness %q, which switching to %s would delete: edit the file by hand",
			LocalName, d.Harness.name, name)
	}
	path := filepath.Join(d.Root, filepath.FromSlash(LocalName))
	if name == defaultHarness().name {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return errf(ExitConfig, "local-unwritable", "cannot remove %s: %v", LocalName, err)
		}
		return nil
	}
	if err := writeFileAtomic(path, []byte("harness: "+name+"\n"), 0o644); err != nil {
		return errf(ExitConfig, "local-unwritable", "cannot write %s: %v", LocalName, err)
	}
	return nil
}

// harnessLs prints every harness of the table, and the machine's custom one,
// with the directories souk writes for it. The machine's is marked, and
// followed by the resources it skips and why.
func harnessLs(d *Descriptor, r *Reporter) error {
	lock, err := LoadLock(d.Root)
	if err != nil {
		return err
	}
	resources, err := d.ResourcesOf(lock)
	if err != nil {
		return err
	}
	type skipped struct {
		Type   string `json:"type"`
		Name   string `json:"name"`
		Reason string `json:"reason"`
	}
	type row struct {
		Name    string    `json:"name"`
		Active  bool      `json:"active"`
		Dirs    []string  `json:"dirs"`
		Skipped []skipped `json:"skipped"`
	}
	all := slices.Clone(harnessTable)
	if _, table := lookupHarness(d.Harness.name); !table {
		all = append(all, d.Harness)
	}
	var rows []row
	for _, h := range all {
		hr := row{Name: h.name, Active: h.name == d.Harness.name, Dirs: []string{}, Skipped: []skipped{}}
		for _, typ := range []string{TypeSkill, TypePlugin, TypeRule} {
			for _, dir := range typeDirs(typ, []harness{h}) {
				if !slices.Contains(hr.Dirs, dir) {
					hr.Dirs = append(hr.Dirs, dir)
				}
			}
		}
		if hr.Active {
			for _, res := range resources {
				if why := skipReason(res.Type, h); why != "" {
					hr.Skipped = append(hr.Skipped, skipped{res.Type, res.Name, why})
				}
			}
		}
		rows = append(rows, hr)
	}
	r.SetData(struct {
		Harnesses []row `json:"harnesses"`
	}{rows})
	for _, hr := range rows {
		mark := " "
		if hr.Active {
			mark = "*"
		}
		r.Printf("%s %s: %s", mark, hr.Name, strings.Join(hr.Dirs, ", "))
		for _, s := range hr.Skipped {
			r.Printf("    skipped %s %s: %s", s.Type, s.Name, s.Reason)
		}
	}
	return nil
}
