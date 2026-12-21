package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

var harnessesSubcommands = []subcommand{
	{"ls", "list this machine's harnesses, the directories souk writes for each and what each skips", "", nil},
	{"add", "add harnesses to .souk/local.yaml; does not sync", "<name>...", nil},
	{"rm", "remove harnesses from .souk/local.yaml; does not sync", "<name>...", nil},
}

func runHarnesses(g Globals, args []string, r *Reporter) error {
	if len(args) == 0 {
		return errf(ExitConfig, "no-subcommand", "harnesses needs a subcommand") // see typeCommand
	}
	sub, rest := args[0], args[1:]
	r.SetCommand("harnesses " + sub)
	if !slices.Contains([]string{"ls", "add", "rm"}, sub) {
		return errf(ExitConfig, "unknown-subcommand", "unknown harnesses subcommand %q", sub)
	}
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	if sub == "ls" {
		if len(rest) > 0 {
			return errf(ExitConfig, "unexpected-argument", "harnesses ls takes no arguments, got %s", rest[0])
		}
		return harnessesLs(d, r)
	}
	if len(rest) == 0 {
		return errf(ExitConfig, "invalid-invocation", "harnesses %s needs at least one harness name", sub)
	}
	for _, name := range rest {
		if _, ok := lookupHarness(name); !ok {
			return errf(ExitConfig, "unknown-harness", "unknown harness %q; valid names are %s",
				name, strings.Join(harnessNames(), ", "))
		}
	}
	names, err := editLocal(d.Root, sub == "add", rest)
	if err != nil {
		return err
	}
	r.SetData(struct {
		Harnesses []string `json:"harnesses"`
	}{names})
	r.Printf("Harnesses: %s. Run souk sync to apply.", strings.Join(names, ", "))
	return nil
}

// editLocal adds or removes names in `.souk/local.yaml`, keeping every other
// entry as written. The file is created when missing and deleted when the list
// is back to `[claude]`. It returns the resulting names.
func editLocal(root string, add bool, names []string) ([]string, error) {
	path := filepath.Join(root, filepath.FromSlash(LocalName))
	var doc yaml.Node
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, errf(ExitConfig, "local-unreadable", "cannot read %s: %v", LocalName, err)
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return nil, errf(ExitConfig, "invalid-yaml", "%s is not valid YAML: %v", LocalName, err)
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	top := doc.Content[0]
	var seq *yaml.Node
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value == "harnesses" {
			seq = top.Content[i+1]
		}
	}
	if seq == nil {
		seq = &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		top.Content = append(top.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "harnesses"}, seq)
	}
	// An empty list is the default one: what is added goes beside claude.
	if len(seq.Content) == 0 {
		seq.Content = []*yaml.Node{{Kind: yaml.ScalarNode, Value: "claude"}}
	}
	scalar := func(n *yaml.Node, name string) bool { return n.Kind == yaml.ScalarNode && n.Value == name }
	for _, name := range names {
		has := slices.ContainsFunc(seq.Content, func(n *yaml.Node) bool { return scalar(n, name) })
		switch {
		case add && !has:
			seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: name})
		case !add:
			seq.Content = slices.DeleteFunc(seq.Content, func(n *yaml.Node) bool { return scalar(n, name) })
		}
	}
	var out []string
	for _, n := range seq.Content {
		name := n.Value
		// A custom harness is a mapping: it goes by its name.
		for i := 0; n.Kind == yaml.MappingNode && i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == "name" {
				name = n.Content[i+1].Value
			}
		}
		out = append(out, name)
	}
	if len(out) == 0 || slices.Equal(out, []string{"claude"}) && len(top.Content) == 2 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return nil, errf(ExitConfig, "local-unwritable", "cannot remove %s: %v", LocalName, err)
		}
		return []string{"claude"}, nil
	}
	data, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(path, data, 0o644); err != nil {
		return nil, errf(ExitConfig, "local-unwritable", "cannot write %s: %v", LocalName, err)
	}
	return out, nil
}

// harnessesLs prints each harness of the machine with the directories souk
// writes for it, then the resources it skips and why.
func harnessesLs(d *Descriptor, r *Reporter) error {
	lock, err := LoadLock(d.Root)
	if err != nil {
		return err
	}
	res, err := d.ResourcesOf(lock)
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
		Dirs    []string  `json:"dirs"`
		Skipped []skipped `json:"skipped"`
	}
	var rows []row
	for _, h := range d.Harnesses {
		hr := row{Name: h.name, Dirs: []string{}, Skipped: []skipped{}}
		for _, typ := range []string{TypeSkill, TypePlugin, TypeRule} {
			var reads []string
			switch typ {
			case TypeSkill:
				reads = h.skills
			case TypePlugin:
				if h.plugins {
					reads = []string{DefaultSkillsDir}
				}
			case TypeRule:
				reads = []string{h.rules}
			}
			var dirs []string
			for _, dir := range typeDirs(typ, d.Harnesses) {
				if slices.Contains(reads, dir) {
					dirs = append(dirs, dir)
				}
			}
			for _, dir := range dirs {
				if !slices.Contains(hr.Dirs, dir) {
					hr.Dirs = append(hr.Dirs, dir)
				}
			}
		}
		for _, res := range res {
			if why := skipReason(res.Type, h); why != "" {
				hr.Skipped = append(hr.Skipped, skipped{res.Type, res.Name, why})
			}
		}
		rows = append(rows, hr)
	}
	r.SetData(struct {
		Harnesses []row `json:"harnesses"`
	}{rows})
	for _, hr := range rows {
		r.Printf("%s: %s", hr.Name, strings.Join(hr.Dirs, ", "))
		for _, s := range hr.Skipped {
			r.Printf("  skipped %s %s: %s", s.Type, s.Name, s.Reason)
		}
	}
	return nil
}
