package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// pickNode is one row of the picker's tree: a registry or a plugin, which
// groups, or a resource, which is what a selection is made of. A resource is
// identified by its source and path, so one listed under two plugins is one
// selection.
type pickNode struct {
	label     string
	desc      string
	source    string
	path      string
	installed bool
	mark      string // the action the browser was asked for on it
	open      bool
	children  []*pickNode
}

// leaf reports whether the node is a resource rather than a heading.
func (n *pickNode) leaf() bool { return n.children == nil }

// key is the resource's identity across the headings it appears under.
func (n *pickNode) key() string { return n.source + "\x00" + n.path }

// leaves are the resources under a node, the node itself if it is one.
func (n *pickNode) leaves() []*pickNode {
	if n.leaf() {
		return []*pickNode{n}
	}
	var out []*pickNode
	for _, c := range n.children {
		out = append(out, c.leaves()...)
	}
	return out
}

// pickTree is the browsing tree of one registry. Skills come under the
// plugins that load them, in name order, then `altre`, or flat when no plugin
// loads one; a skill two plugins load is under both, and is one pick. Plugins
// are flat, one row per plugin, so picking one is plainly picking the whole of
// it. A resource already declared is shown, and cannot be picked.
func pickTree(d *Descriptor, typ, source string, reg *registry, candidates []string) *pickNode {
	root := &pickNode{label: source, desc: reg.name, source: source, open: true}
	leaf := func(p string) *pickNode {
		label := defaultName(typ, p)
		if pl, ok := reg.pluginAt(p); ok && typ == TypePlugin {
			label = pl.name
		}
		return &pickNode{
			label:     label,
			desc:      reg.description(typ, p),
			source:    source,
			path:      p,
			installed: declared(d, typ, Entry{Type: typ, Source: source, Include: []string{p}}),
		}
	}
	group := func(n *pickNode, paths []string) {
		for _, p := range paths {
			if slices.Contains(candidates, p) {
				n.children = append(n.children, leaf(p))
			}
		}
		slices.SortStableFunc(n.children, func(a, b *pickNode) int { return strings.Compare(a.label, b.label) })
	}
	if typ != TypeSkill || !reg.grouping() {
		group(root, candidates)
		return root
	}
	var headings []*pickNode
	ungrouped := slices.Clone(candidates)
	for _, pl := range reg.plugins {
		n := &pickNode{label: pl.name}
		group(n, pl.skills)
		ungrouped = slices.DeleteFunc(ungrouped, func(p string) bool { return slices.Contains(pl.skills, p) })
		if len(n.children) > 0 {
			headings = append(headings, n)
		}
	}
	altre := &pickNode{label: ungroupedPlugin}
	group(altre, ungrouped)
	if len(altre.children) > 0 {
		headings = append(headings, altre)
	}
	for _, n := range headings {
		n.desc = fmt.Sprintf("%d %ss", len(n.children), typ)
	}
	root.children = headings
	return root
}

// pickRow is a node as the tree currently shows it.
type pickRow struct {
	node  *pickNode
	depth int
}

// picker is the tree the interactive `add` browses: space picks a resource,
// or every resource under a registry or a plugin; ctrl+a picks everything
// shown; the arrows move and fold; `/` filters by name; enter confirms and esc
// cancels.
type picker struct {
	title     string
	roots     []*pickNode
	selected  map[string]bool
	cursor    int
	height    int
	width     int
	filter    textinput.Model
	filtering bool
	done      bool
	readOnly  bool // drawn without pick boxes: a browser tab `add` did not open
	blurred   bool // drawn without the cursor: the browser's cursor is elsewhere
}

func newPicker(title string, roots []*pickNode) *picker {
	f := textinput.New()
	f.Prompt = "/"
	return &picker{title: title, roots: roots, selected: map[string]bool{}, filter: f, height: 20, width: 80}
}

// rows is the tree as shown: open nodes only, and under a filter every node
// whose name matches together with the path down to it.
func (m *picker) rows() []pickRow {
	q := strings.ToLower(m.filter.Value())
	var out []pickRow
	var walk func(n *pickNode, depth int) bool
	walk = func(n *pickNode, depth int) bool {
		at := len(out)
		out = append(out, pickRow{n, depth})
		match := q == "" || strings.Contains(strings.ToLower(n.label), q)
		if q != "" && match {
			// a matching group shows everything it holds
			for _, c := range n.children {
				walk(c, depth+1)
			}
			return true
		}
		inner := false
		if q != "" || n.open {
			for _, c := range n.children {
				inner = walk(c, depth+1) || inner
			}
		}
		if q != "" && !inner {
			out = out[:at]
			return false
		}
		return true
	}
	for _, r := range m.roots {
		walk(r, 0)
	}
	return out
}

func (m *picker) Init() tea.Cmd { return nil }

func (m *picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.height, m.width = msg.Height, msg.Width
		return m, nil
	case tea.KeyMsg:
		// Keys typed faster than they are read arrive as one burst of runes:
		// each is a key of its own, or `/` and the filter after it are lost.
		if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Paste {
			var cmds []tea.Cmd
			for _, r := range msg.Runes {
				_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				cmds = append(cmds, cmd)
			}
			return m, tea.Batch(cmds...)
		}
		if m.filtering {
			return m.updateFilter(msg)
		}
		rows := m.rows()
		if len(rows) == 0 && !slices.Contains([]string{"ctrl+c", "esc", "enter", "/"}, msg.String()) {
			return m, nil // a filter that matches nothing leaves no row to act on
		}
		switch msg.String() {
		case "ctrl+c", "esc":
			m.selected = map[string]bool{}
			return m, tea.Quit
		case "enter":
			m.done = true
			return m, tea.Quit
		case "up", "k":
			m.cursor = max(m.cursor-1, 0)
		case "down", "j":
			m.cursor = min(m.cursor+1, len(rows)-1)
		case "right", "l":
			if n := rows[m.cursor].node; !n.leaf() {
				n.open = true
			}
		case "left", "h":
			m.fold(rows)
		case " ":
			m.toggle(rows[m.cursor].node.leaves())
		case "ctrl+a":
			// Everything the tree shows, folded plugins included.
			for _, r := range rows {
				if r.node.leaf() || (!r.node.open && m.filter.Value() == "") {
					for _, l := range r.node.leaves() {
						if !l.installed {
							m.selected[l.key()] = true
						}
					}
				}
			}
		case "/":
			m.filtering = true
			return m, m.filter.Focus()
		}
	}
	return m, nil
}

// fold closes the node under the cursor, or moves to its parent when there is
// nothing to close.
func (m *picker) fold(rows []pickRow) {
	r := rows[m.cursor]
	if !r.node.leaf() && r.node.open && m.filter.Value() == "" {
		r.node.open = false
		return
	}
	for i := m.cursor - 1; i >= 0; i-- {
		if rows[i].depth < r.depth {
			m.cursor = i
			return
		}
	}
}

// toggle picks every pickable resource given, or unpicks them all when every
// one is already picked.
func (m *picker) toggle(nodes []*pickNode) {
	var free []*pickNode
	for _, n := range nodes {
		if !n.installed {
			free = append(free, n)
		}
	}
	all := len(free) > 0 && !slices.ContainsFunc(free, func(n *pickNode) bool { return !m.selected[n.key()] })
	for _, n := range free {
		if all {
			delete(m.selected, n.key())
		} else {
			m.selected[n.key()] = true
		}
	}
}

// updateFilter feeds keys to the filter while it is being typed: enter keeps
// it and goes back to the tree.
func (m *picker) updateFilter(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "esc":
		m.selected = map[string]bool{}
		return m, tea.Quit
	case "enter":
		m.filtering = false
		m.filter.Blur()
		m.cursor = 0
		// land on the first name the filter matched, not on a heading
		q := strings.ToLower(m.filter.Value())
		for i, r := range m.rows() {
			if q != "" && strings.Contains(strings.ToLower(r.node.label), q) {
				m.cursor = i
				break
			}
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	m.cursor = 0
	return m, cmd
}

var (
	pickCursor = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	pickDim    = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	pickGroup  = lipgloss.NewStyle().Bold(true)
)

func (m *picker) View() string {
	if m.done {
		return ""
	}
	var b strings.Builder
	b.WriteString(pickGroup.Render(m.title) + "\n")
	// the window of rows around the cursor that fits above the help and the
	// description
	b.WriteString(m.body(max(m.height-6, 3)))
	b.WriteString(pickDim.Render("space pick  ←/→ fold  / filter  ctrl+a all  enter confirm  esc cancel"))
	return b.String()
}

// body is the tree without its title and help: span rows around the cursor,
// the filter and the description of the row under the cursor.
func (m *picker) body(span int) string {
	rows := m.rows()
	var b strings.Builder
	top := min(max(m.cursor-span/2, 0), max(len(rows)-span, 0))
	for i := top; i < min(top+span, len(rows)); i++ {
		b.WriteString(m.row(rows[i], i == m.cursor && !m.blurred) + "\n")
	}
	if m.filtering || m.filter.Value() != "" {
		b.WriteString(m.filter.View() + "\n")
	}
	if len(rows) > 0 && !m.blurred {
		desc := rows[min(m.cursor, len(rows)-1)].node.desc
		b.WriteString(pickDim.Width(max(m.width-2, 20)).Render(desc) + "\n")
	}
	return b.String()
}

// row draws one line: the pick box, the fold marker of a heading with how
// much of it is picked, or the `installed` mark of a declared resource.
func (m *picker) row(r pickRow, current bool) string {
	n := r.node
	box := "[ ]"
	free := slices.DeleteFunc(n.leaves(), func(l *pickNode) bool { return l.installed })
	picked := 0
	for _, l := range free {
		if m.selected[l.key()] {
			picked++
		}
	}
	switch {
	case len(free) == 0:
		box = "[=]"
	case picked == len(free):
		box = "[x]"
	case picked > 0:
		box = "[-]"
	}
	label := n.label
	switch {
	case n.leaf() && n.mark != "":
		label += pickDim.Render("  " + n.mark)
	case n.leaf() && n.installed:
		label += pickDim.Render("  installed")
	case !n.leaf():
		fold := "▸ "
		if n.open || m.filter.Value() != "" {
			fold = "▾ "
		}
		label = fold + pickGroup.Render(label) + pickDim.Render(fmt.Sprintf("  %d/%d", picked, len(free)))
	}
	line := strings.Repeat("  ", r.depth) + box + " " + label
	if m.readOnly {
		line = strings.Repeat("  ", r.depth) + label
	}
	if current {
		return pickCursor.Render("›") + " " + line
	}
	return "  " + line
}

// picked are the resources selected, in tree order, each once.
func (m *picker) picked() []*pickNode {
	if !m.done {
		return nil
	}
	var out []*pickNode
	seen := map[string]bool{}
	for _, r := range m.roots {
		for _, l := range r.leaves() {
			if m.selected[l.key()] && !seen[l.key()] {
				seen[l.key()] = true
				out = append(out, l)
			}
		}
	}
	return out
}

// runPicker draws the picker on stderr and returns what was picked: nothing
// when it is cancelled or confirmed empty.
func runPicker(r *Reporter, title string, roots []*pickNode) []*pickNode {
	m := newPicker(title, roots)
	if _, err := tea.NewProgram(m, tea.WithInput(promptInput()), tea.WithOutput(r.stderr)).Run(); err != nil {
		return nil
	}
	return m.picked()
}

// withSpinner runs load behind a spinner on stderr. load reports through its
// own Reporter, whose diagnostics are replayed once the spinner is gone, so the
// two never write to the terminal at once.
func withSpinner(r *Reporter, label string, load func(quiet *Reporter)) {
	quiet := &Reporter{g: r.g, stdout: io.Discard, stderr: io.Discard}
	p := tea.NewProgram(spinnerModel{spinner: spinner.New(spinner.WithSpinner(spinner.Dot)), label: label},
		tea.WithInput(nil), tea.WithOutput(r.stderr))
	finished := make(chan struct{})
	go func() {
		load(quiet)
		close(finished)
		p.Send(loaded{})
	}()
	_, _ = p.Run()
	<-finished // Run may end first, on an interrupt
	for _, d := range quiet.diags {
		r.Diag(d)
	}
}

// loaded tells the spinner that load has returned.
type loaded struct{}

// spinnerModel is a spinner and its label, gone once loaded arrives.
type spinnerModel struct {
	spinner spinner.Model
	label   string
	done    bool
}

func (s spinnerModel) Init() tea.Cmd { return s.spinner.Tick }

func (s spinnerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(loaded); ok {
		s.done = true
		return s, tea.Quit
	}
	var cmd tea.Cmd
	s.spinner, cmd = s.spinner.Update(msg)
	return s, cmd
}

func (s spinnerModel) View() string {
	if s.done {
		return ""
	}
	return s.spinner.View() + " " + s.label
}
