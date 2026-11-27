package cli

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// contribItem is one row of the contribute TUI: a contribution built and
// committed on its clone, or a resource that cannot be contributed, shown with
// the reason and never picked.
type contribItem struct {
	res     Resource
	c       *contribution // nil when the resource cannot be contributed
	reason  string
	initial string // the title the contribution was built with
	picked  bool
	state   pushState
	err     error
}

type pushState int

const (
	pushIdle pushState = iota
	pushRunning
	pushDone
	pushFailed
)

func (it *contribItem) label() string { return it.res.Type + "/" + it.res.Name }

// edited reports whether the message differs from the one committed at build.
func (it *contribItem) edited() bool {
	return it.c != nil && (it.c.title != it.initial || it.c.desc != "")
}

// pushed is the outcome of one item's push, back from its command.
type pushed struct {
	i   int
	err error
}

// contributeUI is the interactive `contribute`: the diverged resources, all
// picked, beside the commit message and the diff of the one under the cursor.
// Space unpicks, enter pushes what is picked and q leaves without pushing
// anything. Below narrowWidth columns the diff opens full screen with tab.
// push runs off the event loop, one command per item.
type contributeUI struct {
	items         []*contribItem
	cursor        int
	push          func(*contribItem) error
	spinner       spinner.Model
	pane          viewport.Model
	width, height int
	full          bool // the diff full screen, on a narrow terminal
	editing       bool // the message form replaces the pane
	title         textinput.Model
	desc          textarea.Model
	pending       int
	pushing       bool
	quit          bool // left without pushing
}

const narrowWidth = 100

func newContributeUI(items []*contribItem, push func(*contribItem) error) *contributeUI {
	for _, it := range items {
		it.picked = it.c != nil
		if it.c != nil {
			it.initial = it.c.title
		}
	}
	m := &contributeUI{items: items, push: push, spinner: spinner.New(spinner.WithSpinner(spinner.Dot)),
		pane: viewport.New(0, 0), title: textinput.New(), desc: textarea.New()}
	m.title.Prompt = ""
	m.desc.ShowLineNumbers = false
	m.desc.Placeholder = "why the change: the pull request's description"
	m.resize(120, 30)
	return m
}

// listWidth is how many columns the list takes beside the pane, all of them on
// a narrow terminal.
func (m *contributeUI) listWidth() int {
	if m.width < narrowWidth {
		return m.width
	}
	return min(48, m.width/3)
}

func (m *contributeUI) resize(w, h int) {
	m.width, m.height = w, h
	m.pane.Height = max(h-3, 3)
	m.pane.Width = w
	if w >= narrowWidth {
		m.pane.Width = w - m.listWidth() - 3
	}
	m.title.Width = max(m.pane.Width-1, 10)
	m.desc.SetWidth(max(m.pane.Width, 10))
	m.desc.SetHeight(max(min(m.pane.Height-5, 10), 3))
	m.refresh()
}

// refresh puts the row under the cursor in the pane, scrolled to its top.
func (m *contributeUI) refresh() {
	m.pane.SetContent(paneOf(m.items[m.cursor], m.pane.Width))
	m.pane.GotoTop()
}

var (
	diffAdd  = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	diffDel  = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	diffHunk = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	paneWarn = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
)

// paneOf is what the pane shows for a row: the commit message as `git show`
// prints it and the diff, coloured, or why the resource cannot be contributed.
func paneOf(it *contribItem, width int) string {
	wrap := lipgloss.NewStyle().Width(max(width, 20))
	if it.c == nil {
		return pickGroup.Render(it.label()) + "\n\n" + wrap.Render(pickDim.Render(it.reason))
	}
	var b strings.Builder
	b.WriteString(pickGroup.Render(it.label()) + pickDim.Render("  "+it.c.stat) + "\n")
	switch it.state {
	case pushDone:
		b.WriteString(wrap.Render(diffAdd.Render("pushed: "+it.c.pr)) + "\n")
	case pushFailed:
		b.WriteString(wrap.Render(diffDel.Render(redact(asError(it.err).Message))) + "\n")
	}
	for _, line := range []string{it.c.moved, it.c.note} {
		if line != "" {
			b.WriteString(wrap.Render(paneWarn.Render(line)) + "\n")
		}
	}
	b.WriteString("\n" + pickGroup.Render(it.c.title) + "\n\n")
	if it.c.desc != "" {
		b.WriteString(wrap.Render(it.c.desc) + "\n\n")
	}
	b.WriteString(pickDim.Render(strings.TrimRight(it.c.tail, "\n")) + "\n\n")
	for _, line := range strings.Split(strings.TrimRight(it.c.patch, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"), strings.HasPrefix(line, "diff "):
			line = pickGroup.Render(line)
		case strings.HasPrefix(line, "+"):
			line = diffAdd.Render(line)
		case strings.HasPrefix(line, "-"):
			line = diffDel.Render(line)
		case strings.HasPrefix(line, "@@"):
			line = diffHunk.Render(line)
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func (m *contributeUI) Init() tea.Cmd { return nil }

func (m *contributeUI) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case pushed:
		it := m.items[msg.i]
		it.state, it.err = pushDone, msg.err
		if msg.err != nil {
			it.state = pushFailed
		}
		if msg.i == m.cursor {
			// the outcome joins the pane where the reader left it
			y := m.pane.YOffset
			m.refresh()
			m.pane.SetYOffset(y)
		}
		if m.pending--; m.pending == 0 {
			return m, tea.Quit
		}
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil
	case tea.KeyMsg:
		if m.pushing {
			return m, nil // a push under way is never interrupted
		}
		// A burst of runes is a key each, as in the picker.
		if msg.Type == tea.KeyRunes && len(msg.Runes) > 1 && !msg.Paste {
			var cmds []tea.Cmd
			for _, r := range msg.Runes {
				_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				cmds = append(cmds, cmd)
			}
			return m, tea.Batch(cmds...)
		}
		if m.editing {
			return m.updateForm(msg)
		}
		if m.full {
			switch msg.String() {
			case "esc", "tab", "q":
				m.full = false
				return m, nil
			}
			var cmd tea.Cmd
			m.pane, cmd = m.pane.Update(msg)
			return m, cmd
		}
		switch msg.String() {
		case "ctrl+c", "esc", "q":
			m.quit = true
			return m, tea.Quit
		case "up", "k":
			m.cursor = max(m.cursor-1, 0)
			m.refresh()
		case "down", "j":
			m.cursor = min(m.cursor+1, len(m.items)-1)
			m.refresh()
		case "tab":
			m.full = m.width < narrowWidth
		case "e":
			if it := m.items[m.cursor]; it.c != nil {
				m.editing = true
				m.title.SetValue(it.c.title)
				m.title.CursorEnd()
				m.desc.SetValue(it.c.desc)
				m.desc.Blur()
				return m, m.title.Focus()
			}
		case "pgdown", "pgup", "ctrl+d", "ctrl+u":
			var cmd tea.Cmd
			m.pane, cmd = m.pane.Update(msg)
			return m, cmd
		case " ":
			if it := m.items[m.cursor]; it.c != nil {
				it.picked = !it.picked
			}
		case "ctrl+a":
			all := true
			for _, it := range m.items {
				all = all && (it.c == nil || it.picked)
			}
			for _, it := range m.items {
				it.picked = it.c != nil && !all
			}
		case "enter":
			return m, m.startPush()
		}
	}
	return m, nil
}

// updateForm feeds keys to the message form: tab moves between the title and
// the description, enter too from the title, and esc or ctrl+s keep what was
// typed. An empty title is the one the contribution was built with.
func (m *contributeUI) updateForm(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		m.quit = true
		return m, tea.Quit
	case "esc", "ctrl+s":
		it := m.items[m.cursor]
		it.c.title = strings.TrimSpace(m.title.Value())
		if it.c.title == "" {
			it.c.title = it.initial
		}
		it.c.desc = strings.TrimSpace(m.desc.Value())
		m.editing = false
		m.title.Blur()
		m.desc.Blur()
		m.refresh()
		return m, nil
	case "tab":
		if m.title.Focused() {
			m.title.Blur()
			return m, m.desc.Focus()
		}
		m.desc.Blur()
		return m, m.title.Focus()
	case "enter":
		if m.title.Focused() {
			m.title.Blur()
			return m, m.desc.Focus()
		}
	}
	var cmd tea.Cmd
	if m.title.Focused() {
		m.title, cmd = m.title.Update(msg)
	} else {
		m.desc, cmd = m.desc.Update(msg)
	}
	return m, cmd
}

// form is the message form, in the pane's place.
func (m *contributeUI) form() string {
	return pickGroup.Render("Title") + "\n" + m.title.View() + "\n\n" +
		pickGroup.Render("Description") + "\n" + m.desc.View() + "\n\n" +
		pickDim.Render(strings.TrimRight(m.items[m.cursor].c.tail, "\n"))
}

// startPush pushes every picked item, each in a command of its own; nothing
// picked is the same as leaving.
func (m *contributeUI) startPush() tea.Cmd {
	cmds := []tea.Cmd{m.spinner.Tick}
	for i, it := range m.items {
		if !it.picked {
			continue
		}
		it.state = pushRunning
		m.pending++
		cmds = append(cmds, func() tea.Msg { return pushed{i, m.push(it)} })
	}
	if m.pending == 0 {
		m.quit = true
		return tea.Quit
	}
	m.pushing = true
	return tea.Batch(cmds...)
}

func (m *contributeUI) View() string {
	help := "space pick  ctrl+a all  e message  pgup/pgdn scroll  enter push  q quit"
	if m.width < narrowWidth {
		help = "space pick  ctrl+a all  e message  tab diff  enter push  q quit"
	}
	pane := m.pane.View()
	if m.editing {
		help = "tab next field  ctrl+s/esc save"
		pane = lipgloss.NewStyle().Height(m.pane.Height).MaxHeight(m.pane.Height).Render(m.form())
		if m.width < narrowWidth {
			return pane + "\n" + pickDim.Render(help)
		}
	}
	if m.full {
		return pane + "\n" + paneWarn.Width(m.width).Render(syncWarning) + "\n" + pickDim.Render("↑/↓ scroll  esc back")
	}
	var b strings.Builder
	b.WriteString(pickGroup.Render("Contribute to the registry") + "\n")
	// the window of rows around the cursor that fits under the title
	span := max(m.pane.Height-1, 1)
	top := min(max(m.cursor-span/2, 0), max(len(m.items)-span, 0))
	for i := top; i < min(top+span, len(m.items)); i++ {
		// a row is cut, never wrapped: the pane has the whole of it
		b.WriteString(ansi.Truncate(m.row(m.items[i], i == m.cursor), m.listWidth(), "…") + "\n")
	}
	list := lipgloss.NewStyle().Width(m.listWidth()).Height(m.pane.Height).
		Render(strings.TrimSuffix(b.String(), "\n"))
	if m.width >= narrowWidth {
		sep := pickDim.Render(strings.TrimSuffix(strings.Repeat(" │ \n", m.pane.Height), "\n"))
		list = lipgloss.JoinHorizontal(lipgloss.Top, list, sep, pane)
	}
	return list + "\n" + paneWarn.Width(m.width).Render(syncWarning) + "\n" + pickDim.Width(m.width).Render(help)
}

func (m *contributeUI) row(it *contribItem, current bool) string {
	box := "[ ]"
	switch {
	case it.c == nil:
		box = "[=]"
	case it.picked:
		box = "[x]"
	}
	line := box + " " + it.label()
	if it.edited() {
		line += " *"
	}
	switch {
	case it.c == nil:
		line = pickDim.Render(line + "  not contributable")
	case it.state == pushRunning:
		line += "  " + m.spinner.View()
	case it.state == pushDone:
		line += "  ✓ " + it.c.pr
	case it.state == pushFailed:
		line += "  ✗ " + redact(asError(it.err).Message)
	default:
		line += pickDim.Render("  " + it.c.stat)
	}
	if current {
		return pickCursor.Render("›") + " " + line
	}
	return "  " + line
}

// runContributeUI draws the TUI on stderr and returns once it is left or every
// push has an outcome.
func runContributeUI(r *Reporter, m *contributeUI) error {
	_, err := tea.NewProgram(m, tea.WithInput(promptInput()), tea.WithOutput(r.stderr), tea.WithAltScreen()).Run()
	if err != nil {
		return fmt.Errorf("the contribute screen failed: %v", err)
	}
	return nil
}

// contribItems are the rows of the screen: what was built, then what could
// not be, with the reason.
func contribItems(built []contribution, failed []failure, skipped []skip) []*contribItem {
	var items []*contribItem
	for i := range built {
		items = append(items, &contribItem{res: built[i].res, c: &built[i]})
	}
	for _, f := range failed {
		items = append(items, &contribItem{res: f.res, reason: redact(asError(f.err).Message)})
	}
	for _, sk := range skipped {
		items = append(items, &contribItem{res: sk.res, reason: sk.reason})
	}
	return items
}
