package cli

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// browseTabs are the browser's tabs, in the order they are drawn: one per
// resource type, then the registries.
var browseTabs = []struct{ name, typ string }{
	{"skills", TypeSkill},
	{"plugins", TypePlugin},
	{"rules", TypeRule},
	{"bundles", TypeBundle},
	{"presets", TypePreset},
	{"registries", ""},
}

// browseItem is one line of what the project has: a name and what is known
// about it, the origin and the state of a resource or the source of an alias.
type browseItem struct {
	name   string
	detail []string
}

// browseTab is one tab of the browser: what the project has of its type, and
// what the configured registries offer of it, as the picker's tree. The
// registries tab has no offers.
type browseTab struct {
	name     string
	typ      string
	project  []browseItem
	offers   *picker
	pickable bool // space and enter select on this tab: the tab `add` opened on
}

// browser is the TUI `souk` opens on a terminal: one tab per resource type and
// one for the registries. It reads, and never writes: on its own every tab is
// read-only, and `add` opens it with its own tab pickable.
type browser struct {
	tabs   []*browseTab
	active int
	height int
	width  int
	quit   bool
}

// newBrowser opens on the tab named, the first one when no tab has that name.
func newBrowser(tabs []*browseTab, open string) *browser {
	b := &browser{tabs: tabs, height: 24, width: 80}
	for i, t := range tabs {
		if t.name == open {
			b.active = i
		}
	}
	return b
}

func (b *browser) tab() *browseTab { return b.tabs[b.active] }

func (b *browser) Init() tea.Cmd { return nil }

func (b *browser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		b.height, b.width = msg.Height, msg.Width
		for _, t := range b.tabs {
			if t.offers != nil {
				t.offers.Update(msg)
			}
		}
		return b, nil
	case tea.KeyMsg:
		// A burst of runes is one key each, as in the picker: `q` and the
		// keys after it must not reach the tree as one word.
		if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Paste {
			var cmds []tea.Cmd
			for _, r := range msg.Runes {
				_, cmd := b.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				cmds = append(cmds, cmd)
			}
			return b, tea.Batch(cmds...)
		}
		t := b.tab()
		if t.offers != nil && t.offers.filtering {
			// esc and ctrl+c end the filter and the browser with it, as they
			// end the picker
			if k := msg.String(); k == "esc" || k == "ctrl+c" {
				b.quit = true
			}
			return b, b.offer(msg)
		}
		switch msg.String() {
		case "ctrl+c", "esc", "q":
			b.quit = true
			if t.offers != nil {
				t.offers.selected = map[string]bool{}
			}
			return b, tea.Quit
		case "tab":
			b.active = (b.active + 1) % len(b.tabs)
			return b, nil
		case "shift+tab":
			b.active = (b.active + len(b.tabs) - 1) % len(b.tabs)
			return b, nil
		case " ", "ctrl+a", "enter":
			if !t.pickable {
				return b, nil
			}
		}
		if t.offers == nil {
			return b, nil
		}
		return b, b.offer(msg)
	}
	return b, nil
}

// offer hands a key to the active tab's tree; a key that ends the tree ends
// the browser.
func (b *browser) offer(msg tea.KeyMsg) tea.Cmd {
	t := b.tab()
	_, cmd := t.offers.Update(msg)
	if t.offers.done {
		b.quit = true
	}
	return cmd
}

func (b *browser) View() string {
	if b.quit || b.tab().offers != nil && b.tab().offers.done {
		return ""
	}
	t := b.tab()
	var s strings.Builder
	var names []string
	for i, tab := range b.tabs {
		if i == b.active {
			names = append(names, pickCursor.Render("["+tab.name+"]"))
		} else {
			names = append(names, pickDim.Render(" "+tab.name+" "))
		}
	}
	s.WriteString(strings.Join(names, " ") + "\n\n")
	used := 4
	s.WriteString(pickGroup.Render("In "+DescriptorName) + "\n")
	if len(t.project) == 0 {
		s.WriteString(pickDim.Render("  no "+t.name+" declared") + "\n")
		used++
	}
	for _, line := range columns(t.project) {
		s.WriteString("  " + line + "\n")
		used++
	}
	if t.offers != nil {
		s.WriteString("\n" + pickGroup.Render("Offered by the registries") + "\n")
		used += 2
		if len(t.offers.roots) == 0 {
			s.WriteString(pickDim.Render("  the configured registries offer no "+t.name) + "\n")
		} else {
			t.offers.readOnly = !t.pickable
			s.WriteString(t.offers.body(max(b.height-used-4, 3)))
		}
	}
	help := "tab/shift+tab switch  ↑/↓ move  ←/→ fold  / filter  q quit"
	if t.pickable {
		help = "tab/shift+tab switch  space pick  ←/→ fold  / filter  ctrl+a all  enter confirm  esc cancel"
	}
	s.WriteString("\n" + pickDim.Render(help))
	return s.String()
}

// columns lines the items up: the name, then each detail in a column of its own.
func columns(items []browseItem) []string {
	var widths []int
	for _, it := range items {
		for i, c := range append([]string{it.name}, it.detail...) {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], len(c))
		}
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		cells := append([]string{it.name}, it.detail...)
		var line strings.Builder
		for i, c := range cells {
			if i == len(cells)-1 {
				line.WriteString(c)
			} else {
				line.WriteString(fmt.Sprintf("%-*s  ", widths[i], c))
			}
		}
		out = append(out, line.String())
	}
	return out
}

// presetComment is the provenance comment `presets apply` writes on what it
// adds to souk.yaml: the only trace a preset leaves in the project.
var presetComment = regexp.MustCompile(`# from preset (\S+)`)

// appliedPresets are the presets souk.yaml says it was expanded from, each once,
// in the order they first appear.
func appliedPresets(root string) []string {
	b, err := os.ReadFile(filepath.Join(root, DescriptorName))
	if err != nil {
		return nil
	}
	var out []string
	for _, m := range presetComment.FindAllStringSubmatch(string(b), -1) {
		if !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// loadBrowser reads what every tab shows: the project from the descriptor and
// the lock, the offers from every configured registry, read once each. It
// writes nothing. A registry that cannot be read is a warning, as in `ls -a`.
func loadBrowser(g Globals, d *Descriptor, r *Reporter) ([]*browseTab, error) {
	lock, err := LoadLock(d.Root)
	if err != nil {
		return nil, err
	}
	rows, err := d.StatusRows(lock)
	if err != nil {
		return nil, err
	}
	presets := appliedPresets(d.Root)
	tabs := make([]*browseTab, 0, len(browseTabs))
	byType := map[string]*browseTab{}
	for _, bt := range browseTabs {
		t := &browseTab{name: bt.name, typ: bt.typ}
		switch bt.typ {
		case "":
			for _, alias := range slices.Sorted(maps.Keys(d.Registries)) {
				reg := d.Registries[alias]
				t.project = append(t.project, browseItem{alias, []string{reg.Source, reg.Ref}})
			}
		case TypePreset:
			for _, p := range presets {
				t.project = append(t.project, browseItem{name: p})
			}
		default:
			for _, row := range rows {
				if row.Type == bt.typ {
					t.project = append(t.project, browseItem{row.Resource, []string{row.Origin, row.State}})
				}
			}
		}
		if bt.typ != "" {
			t.offers = newPicker(bt.name, nil)
			byType[bt.typ] = t
		}
		tabs = append(tabs, t)
	}
	dc := newDiscoverer(g, d)
	defer dc.close()
	for _, alias := range slices.Sorted(maps.Keys(d.Registries)) {
		src, err := d.source(alias, 0)
		if err != nil {
			return nil, err
		}
		reg, err := dc.registry(src, "")
		if err != nil {
			r.Diag(Diagnostic{Level: LevelWarning, Code: "registry-unreadable",
				Message: fmt.Sprintf("registry %s cannot be read: %v", alias, err)})
			continue
		}
		for typ, t := range byType {
			if root := offered(d, typ, alias, reg, presets, r); root != nil {
				t.offers.roots = append(t.offers.roots, root)
			}
		}
	}
	return tabs, nil
}

// offered is the tree of what one registry offers of a type, nil when it offers
// nothing or follows no convention: the same resources `ls -a` lists.
func offered(d *Descriptor, typ, alias string, reg *registry, presets []string, r *Reporter) *pickNode {
	if !reg.conventional() && (typ != TypePlugin || len(reg.plugins) == 0) {
		return nil
	}
	var fs []found
	for _, f := range catalogue(reg, alias, typ) {
		if listable(reg, f, r) {
			fs = append(fs, f)
		}
	}
	if len(fs) == 0 {
		return nil
	}
	switch typ {
	case TypeBundle, TypePreset:
		// Not entries with an include, so not a tree of picks: one row each,
		// marked when the project already has it.
		root := &pickNode{label: alias, desc: reg.name, source: alias, open: true}
		for _, f := range fs {
			installed := slices.Contains(presets, f.Name)
			if typ == TypeBundle {
				installed = slices.ContainsFunc(d.Bundles, func(e Entry) bool { return e.Name == f.Name && e.Source == alias })
			}
			root.children = append(root.children, &pickNode{label: f.Name, desc: f.Description,
				source: alias, path: f.Path, installed: installed})
		}
		return root
	}
	paths := make([]string, 0, len(fs))
	for _, f := range fs {
		paths = append(paths, f.Path)
	}
	return pickTree(d, typ, alias, reg, paths)
}

// tabOf is the name of the tab that shows a type.
func tabOf(typ string) string {
	for _, t := range browseTabs {
		if t.typ == typ {
			return t.name
		}
	}
	return browseTabs[0].name
}

// readBrowser loads the tabs behind a spinner and opens the browser on the tab
// of a type, without drawing it yet.
func readBrowser(g Globals, d *Descriptor, r *Reporter, typ string) (*browser, error) {
	var tabs []*browseTab
	var err error
	withSpinner(r, "reading the registries", func(quiet *Reporter) {
		tabs, err = loadBrowser(g, d, quiet)
	})
	if err != nil {
		return nil, err
	}
	return newBrowser(tabs, tabOf(typ)), nil
}

// show draws the browser on stderr until it is quit.
func (b *browser) show(r *Reporter) error {
	_, err := tea.NewProgram(b, tea.WithInput(promptInput()), tea.WithOutput(r.stderr)).Run()
	return err
}

// browseType is `add` with nothing named on a type no tab picks for yet: the
// browser on that type's tab, read-only.
func browseType(g Globals, d *Descriptor, typ string, r *Reporter) error {
	b, err := readBrowser(g, d, r, typ)
	if err != nil {
		return err
	}
	return b.show(r)
}

// runBrowse is `souk` with no command on a terminal, inside a project.
func runBrowse(g Globals, r *Reporter) error {
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	return browseType(g, d, TypeSkill, r)
}
