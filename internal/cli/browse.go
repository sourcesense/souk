package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"gopkg.in/yaml.v3"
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
	mark   string // the action asked on it, done when the browser closes
}

// browseTab is one tab of the browser: what the project has of its type, and
// what the configured registries offer of it, as the picker's tree. The
// registries tab has no offers.
type browseTab struct {
	name      string
	typ       string
	project   []browseItem
	offers    *picker
	pickable  bool // space and enter select on this tab: the tab `add` opened on
	cursor    int  // the project's row under the cursor, when onProject
	onProject bool
	// The registries tab offers its registries' directories instead: their
	// entries, the row under the cursor, and the directories that are malformed.
	directory []*dirItem
	dirCursor int
	problems  []string
}

// dirItem is one entry of a registry's directory, as the registries tab shows it.
type dirItem struct {
	directoryEntry
	from     string // the alias of the registry whose directory proposes it
	declared string // the alias the project already declares its source under
	mark     string
}

// browseAction is one thing the browser was asked to do: the command that does
// it, run when the browser closes. key is the row it was asked on, so asking
// again takes it back.
type browseAction struct {
	key  string
	argv []string
}

// browser is the TUI `souk` opens on a terminal: one tab per resource type and
// one for the registries. It reads, and never writes: on its own every tab is
// read-only, and `add` opens it with its own tab pickable.
type browser struct {
	tabs    []*browseTab
	active  int
	height  int
	width   int
	quit    bool
	acting  bool // i and d ask for actions: the browser `souk` opens, not `add`'s
	actions []browseAction
	// editing is the directory entry whose alias is being edited, because the
	// one it proposes is taken; alias is the text typed so far.
	editing  *dirItem
	alias    string
	aliasErr string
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
		if b.editing != nil {
			b.editAlias(msg)
			return b, nil
		}
		t := b.tab()
		if t.offers != nil && t.offers.filtering {
			// esc and ctrl+c end the filter and the browser with it, as they
			// end the picker
			if k := msg.String(); k == "esc" || k == "ctrl+c" {
				b.quit = true
				b.actions = nil
			}
			return b, b.offer(msg)
		}
		switch msg.String() {
		case "ctrl+c", "esc", "q":
			b.quit = true
			if t.offers != nil {
				t.offers.selected = map[string]bool{}
			}
			if msg.String() != "q" {
				b.actions = nil // a cancel: nothing is done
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
		if b.acting && b.move(t, msg.String()) {
			return b, nil
		}
		if t.offers == nil {
			return b, nil
		}
		return b, b.offer(msg)
	}
	return b, nil
}

// move handles the keys of the actions and the moves between what the project
// has and what the registries offer: up from the top of the offers goes to the
// project, down from its bottom comes back. It reports whether it took the key.
func (b *browser) move(t *browseTab, key string) bool {
	switch key {
	case "i":
		if !t.onProject && t.typ == "" {
			b.addRegistry(t)
		} else if !t.onProject {
			b.install(t)
		}
		return true
	case "d":
		if t.onProject {
			b.remove(t)
		}
		return true
	}
	if !t.onProject && t.typ == "" {
		switch key {
		case "up", "k":
			if t.dirCursor > 0 {
				t.dirCursor--
			} else if len(t.project) > 0 {
				t.onProject, t.cursor = true, len(t.project)-1
			}
		case "down", "j":
			t.dirCursor = min(t.dirCursor+1, max(len(t.directory)-1, 0))
		}
		return true
	}
	if !t.onProject {
		if (key == "up" || key == "k") && len(t.project) > 0 && (t.offers == nil || t.offers.cursor == 0) {
			t.onProject, t.cursor = true, len(t.project)-1
			return true
		}
		return false
	}
	switch key {
	case "up", "k":
		t.cursor = max(t.cursor-1, 0)
	case "down", "j":
		if t.cursor < len(t.project)-1 {
			t.cursor++
		} else if t.offers != nil {
			t.onProject, t.offers.cursor = false, 0
		} else if len(t.directory) > 0 {
			t.onProject, t.dirCursor = false, 0
		}
	case "/":
		t.onProject = false
		return false
	}
	return true
}

// install asks for the offered resource under the cursor: what `add` writes
// for it, or `presets apply` on the presets tab. Asked again, it is taken back.
func (b *browser) install(t *browseTab) {
	if t.offers == nil {
		return
	}
	rows := t.offers.rows()
	if len(rows) == 0 {
		return
	}
	n := rows[min(t.offers.cursor, len(rows)-1)].node
	if !n.leaf() || n.installed {
		return
	}
	argv := []string{t.name, "add", "--source", n.source, "--include", n.path}
	mark := "will install"
	switch t.typ {
	case TypeBundle:
		argv = []string{t.name, "add", n.label, "--source", n.source}
	case TypePreset:
		argv, mark = []string{t.name, "apply", n.label}, "will apply"
	}
	n.mark = ""
	if b.toggleAction(browseAction{"+" + t.name + "\x00" + n.key(), argv}) {
		n.mark = mark
	}
}

// addRegistry asks for the directory entry under the cursor to be declared, as
// `registry add` does, under the alias it proposes. When the project already
// declares that alias, or an action already asks for it, the alias is edited
// first. Asked again, it is taken back.
func (b *browser) addRegistry(t *browseTab) {
	if len(t.directory) == 0 {
		return
	}
	it := t.directory[t.dirCursor]
	if it.declared != "" {
		return
	}
	if b.queued(it.key()) < 0 && b.aliasTaken(it.Alias) {
		b.editing, b.alias, b.aliasErr = it, it.Alias, ""
		return
	}
	b.toggleRegistry(it, it.Alias)
}

// key is the action a directory entry is asked under, whatever its alias.
func (it *dirItem) key() string { return "+registry\x00" + it.from + "\x00" + it.Alias }

// toggleRegistry asks for a directory entry to be declared under an alias, or
// takes it back when it was already asked.
func (b *browser) toggleRegistry(it *dirItem, alias string) {
	it.mark = ""
	if b.toggleAction(browseAction{it.key(), []string{"registry", "add", alias, it.Source}}) {
		it.mark = "will add"
		if alias != it.Alias {
			it.mark = "will add as " + alias
		}
	}
}

// aliasTaken reports whether the project declares an alias, or an action
// already asks to.
func (b *browser) aliasTaken(alias string) bool {
	for _, t := range b.tabs {
		if t.typ == "" && slices.ContainsFunc(t.project, func(it browseItem) bool { return it.name == alias }) {
			return true
		}
	}
	return slices.ContainsFunc(b.actions, func(a browseAction) bool { return a.argv[0] == "registry" && a.argv[2] == alias })
}

// editAlias takes the keys while an alias is edited: enter asks for the
// registry under it, esc leaves it asking nothing.
func (b *browser) editAlias(msg tea.KeyMsg) {
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		b.editing = nil
	case tea.KeyEnter:
		switch {
		case !resourceName.MatchString(b.alias):
			b.aliasErr = fmt.Sprintf("%q is not a valid registry alias", b.alias)
		case b.aliasTaken(b.alias):
			b.aliasErr = fmt.Sprintf("%s is already declared", b.alias)
		default:
			b.toggleRegistry(b.editing, b.alias)
			b.editing = nil
		}
	case tea.KeyBackspace:
		if r := []rune(b.alias); len(r) > 0 {
			b.alias = string(r[:len(r)-1])
		}
	case tea.KeyRunes, tea.KeySpace:
		b.alias += string(msg.Runes)
	}
}

// remove asks for the project's resource under the cursor to be removed, as
// `rm` does. Asked again, it is taken back.
func (b *browser) remove(t *browseTab) {
	if t.typ == "" || t.typ == TypePreset || len(t.project) == 0 {
		return
	}
	it := &t.project[t.cursor]
	it.mark = ""
	if b.toggleAction(browseAction{"-" + t.name + "\x00" + it.name, []string{t.name, "rm", it.name}}) {
		it.mark = "will remove"
	}
}

// queued is where the action asked under a key is among the actions, -1 when
// none is.
func (b *browser) queued(key string) int {
	return slices.IndexFunc(b.actions, func(x browseAction) bool { return x.key == key })
}

// toggleAction queues the action, or takes it back when it was already queued;
// it reports whether the action is now queued.
func (b *browser) toggleAction(a browseAction) bool {
	if i := b.queued(a.key); i >= 0 {
		b.actions = slices.Delete(b.actions, i, i+1)
		return false
	}
	b.actions = append(b.actions, a)
	return true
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
	for i, line := range columns(t.project) {
		cursor := "  "
		if t.onProject && i == t.cursor {
			cursor = pickCursor.Render("›") + " "
		}
		if m := t.project[i].mark; m != "" {
			line += pickDim.Render("  " + m)
		}
		s.WriteString(cursor + line + "\n")
		used++
	}
	if t.typ == "" {
		s.WriteString(b.directoryView(t))
	}
	if t.offers != nil {
		s.WriteString("\n" + pickGroup.Render("Offered by the registries") + "\n")
		used += 2
		if len(t.offers.roots) == 0 {
			s.WriteString(pickDim.Render("  the configured registries offer no "+t.name) + "\n")
		} else {
			t.offers.readOnly = !t.pickable
			t.offers.blurred = t.onProject
			s.WriteString(t.offers.body(max(b.height-used-4, 3)))
		}
	}
	help := "tab/shift+tab switch  ↑/↓ move  ←/→ fold  / filter  q quit"
	switch {
	case b.editing != nil:
		help = "type the alias  enter add  esc back"
	case b.acting && t.typ == "":
		help = "tab/shift+tab switch  ↑/↓ move  i add  q quit and do it  esc cancel"
	case t.pickable:
		help = "tab/shift+tab switch  space pick  ←/→ fold  / filter  ctrl+a all  enter confirm  esc cancel"
	case b.acting && t.typ == TypePreset:
		help = "tab/shift+tab switch  ↑/↓ move  ←/→ fold  / filter  i apply  q quit and do it  esc cancel"
	case b.acting && t.typ != "":
		help = "tab/shift+tab switch  ↑/↓ move  ←/→ fold  / filter  i install  d remove  q quit and do it  esc cancel"
	}
	s.WriteString("\n" + pickDim.Render(help))
	return s.String()
}

// directoryView draws the entries the registries' directories propose, the
// malformed directories, and the alias being edited.
func (b *browser) directoryView(t *browseTab) string {
	var s strings.Builder
	s.WriteString("\n" + pickGroup.Render("Offered by the registries' directories") + "\n")
	for _, p := range t.problems {
		s.WriteString(pickDim.Render("  "+p) + "\n")
	}
	if len(t.directory) == 0 && len(t.problems) == 0 {
		s.WriteString(pickDim.Render("  the configured registries publish no "+directoryFile) + "\n")
	}
	items := make([]browseItem, 0, len(t.directory))
	for _, it := range t.directory {
		items = append(items, browseItem{name: it.Alias, detail: []string{it.Source, "from " + it.from, it.Description}})
	}
	for i, line := range columns(items) {
		cursor := "  "
		if !t.onProject && i == t.dirCursor {
			cursor = pickCursor.Render("›") + " "
		}
		it := t.directory[i]
		if it.declared != "" {
			line += pickDim.Render("  declared as " + it.declared)
		} else if it.mark != "" {
			line += pickDim.Render("  " + it.mark)
		}
		s.WriteString(cursor + line + "\n")
		if b.editing == it {
			s.WriteString("    " + it.Alias + " is already declared; alias: " + b.alias + pickCursor.Render("_") + "\n")
			if b.aliasErr != "" {
				s.WriteString("    " + pickDim.Render(b.aliasErr) + "\n")
			}
		}
	}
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
				t.project = append(t.project, browseItem{name: alias, detail: []string{reg.Source, reg.Ref}})
			}
		case TypePreset:
			for _, p := range presets {
				t.project = append(t.project, browseItem{name: p})
			}
		default:
			for _, row := range rows {
				if row.Type == bt.typ {
					t.project = append(t.project, browseItem{name: row.Resource, detail: []string{row.Origin, row.State}})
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
		regs := tabs[len(tabs)-1]
		entries, err := readDirectory(reg.root)
		if err != nil {
			regs.problems = append(regs.problems, fmt.Sprintf("the %s of %s is malformed: %v", directoryFile, alias, err))
		}
		for _, e := range entries {
			it := &dirItem{directoryEntry: e, from: alias}
			for _, a := range slices.Sorted(maps.Keys(d.Registries)) {
				if canonicalSource(d.Registries[a].Source) == canonicalSource(e.Source) && it.declared == "" {
					it.declared = a
				}
			}
			regs.directory = append(regs.directory, it)
		}
	}
	return tabs, nil
}

// directoryFile is where a registry publishes its directory: the registries it
// proposes for discovery. Only the registries tab reads it.
const directoryFile = "directory.yaml"

// directoryEntry is one registry a directory proposes. It has no ref: the
// registry is declared on its default branch.
type directoryEntry struct {
	Alias       string `yaml:"alias"`
	Source      string `yaml:"source"`
	Description string `yaml:"description"`
}

// readDirectory reads the directory at a registry's root: none when the
// registry publishes none, an error when it is malformed.
func readDirectory(root string) ([]directoryEntry, error) {
	b, err := os.ReadFile(filepath.Join(root, directoryFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	var out []directoryEntry
	if err := dec.Decode(&out); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	for i, e := range out {
		if !resourceName.MatchString(e.Alias) {
			return nil, fmt.Errorf("entry %d: %q is not a valid registry alias", i+1, e.Alias)
		}
		if strings.TrimSpace(e.Source) == "" {
			return nil, fmt.Errorf("entry %d (%s) has no source", i+1, e.Alias)
		}
	}
	return out, nil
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

// browseType is `souk` itself: the browser on a type's tab, where i and d ask
// for actions.
// Once it is quit with q, each action is printed and run as the command it is.
func browseType(g Globals, d *Descriptor, typ string, r *Reporter) error {
	b, err := readBrowser(g, d, r, typ)
	if err != nil {
		return err
	}
	b.acting = true
	if err := b.show(r); err != nil {
		return err
	}
	return b.run(g, r)
}

// run prints each asked action and runs it as the command it is. The first
// that fails stops the rest, which are still printed, as not run.
func (b *browser) run(g Globals, r *Reporter) error {
	var failed error
	for _, a := range b.actions {
		cmd := "souk " + strings.Join(a.argv, " ")
		if failed != nil {
			r.Printf("%s (not run)", cmd)
			continue
		}
		r.Printf("%s", cmd)
		failed = commands[a.argv[0]].run(g, a.argv[1:], r)
	}
	return failed
}

// runBrowse is `souk` with no command on a terminal, inside a project.
func runBrowse(g Globals, r *Reporter) error {
	d, err := loadProject(g)
	if err != nil {
		return err
	}
	return browseType(g, d, TypeSkill, r)
}
