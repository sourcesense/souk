package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

func contribFixture() []*contribItem {
	built := func(name string) *contribItem {
		return &contribItem{res: Resource{Type: TypeSkill, Name: name}, c: &contribution{
			res: Resource{Type: TypeSkill, Name: name}, branch: "souk/skills/" + name,
			stat: "1 file changed", pr: "https://example.com/pr/" + name,
			title: "skills/" + name + ": changes from app", tail: "resolved: abc\n\nfiles:\n- SKILL.md\n",
			patch: "diff --git a/x b/x\n-old " + name + "\n+new " + name + "\n",
		}}
	}
	return []*contribItem{
		built("alpha"),
		built("beta"),
		{res: Resource{Type: TypeRule, Name: "local"}, reason: "it comes from a path registry: edit that registry directly"},
	}
}

// drive feeds the keys to the model and runs every command they return the
// way the event loop would, outcomes fed back in, until none is left.
func drive(m *contributeUI, keys ...string) {
	var queue []tea.Msg
	for _, k := range keys {
		queue = append(queue, keyMsg(k))
	}
	for len(queue) > 0 {
		msg := queue[0]
		queue = queue[1:]
		_, cmd := m.Update(msg)
		queue = append(queue, outcomes(cmd)...)
	}
}

// outcomes executes a command and the batches inside it, dropping the spinner's
// ticks and the quit, which have no outcome to feed back.
func outcomes(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, outcomes(c)...)
		}
		return out
	case spinner.TickMsg, tea.QuitMsg, nil:
		return nil
	default:
		return []tea.Msg{msg}
	}
}

func keyMsg(k string) tea.KeyMsg {
	switch k {
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "ctrl+a":
		return tea.KeyMsg{Type: tea.KeyCtrlA}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	case "ctrl+u":
		return tea.KeyMsg{Type: tea.KeyCtrlU}
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

// recorder is a push that remembers what it was asked to push, failing the
// names it is told to.
func recorder(fail ...string) (*[]string, func(*contribItem) error) {
	var got []string
	return &got, func(it *contribItem) error {
		got = append(got, it.res.Name)
		if slices.Contains(fail, it.res.Name) {
			return errf(ExitNetwork, "push-rejected", "the registry rejected %s", it.res.Name)
		}
		return nil
	}
}

func TestContributeScreenStartsWithEveryContributionPickedAndEnterPushesThem(t *testing.T) {
	got, push := recorder()
	m := newContributeUI(contribFixture(), push)
	drive(m, "enter")
	slices.Sort(*got)
	if !slices.Equal(*got, []string{"alpha", "beta"}) || m.quit {
		t.Fatalf("pushed %v, quit = %v", *got, m.quit)
	}
	for _, it := range m.items[:2] {
		if it.state != pushDone {
			t.Fatalf("%s ended in state %d", it.res.Name, it.state)
		}
	}
}

func TestContributeScreenSpaceUnpicksAndTheUnpickedIsNotPushed(t *testing.T) {
	got, push := recorder()
	m := newContributeUI(contribFixture(), push)
	drive(m, "down", " ", "enter")
	if !slices.Equal(*got, []string{"alpha"}) {
		t.Fatalf("pushed %v, want alpha alone", *got)
	}
	if m.items[1].state != pushIdle {
		t.Fatalf("the unpicked beta is in state %d", m.items[1].state)
	}
}

func TestContributeScreenNeverPicksWhatCannotBeContributed(t *testing.T) {
	got, push := recorder()
	m := newContributeUI(contribFixture(), push)
	drive(m, "down", "down", " ", "ctrl+a", "ctrl+a", "enter")
	slices.Sort(*got)
	if !slices.Equal(*got, []string{"alpha", "beta"}) {
		t.Fatalf("pushed %v", *got)
	}
	if v := m.View(); !strings.Contains(v, "path registry") {
		t.Fatalf("the reason of the row under the cursor is not shown:\n%s", v)
	}
}

func TestContributeScreenQuitPushesNothing(t *testing.T) {
	for _, k := range []string{"q", "esc", "ctrl+c"} {
		got, push := recorder()
		m := newContributeUI(contribFixture(), push)
		drive(m, k)
		if len(*got) != 0 || !m.quit {
			t.Fatalf("%s: pushed %v, quit = %v", k, *got, m.quit)
		}
	}
}

func TestContributeScreenEnterWithNothingPickedIsLeaving(t *testing.T) {
	got, push := recorder()
	m := newContributeUI(contribFixture(), push)
	drive(m, "ctrl+a", "enter")
	if len(*got) != 0 || !m.quit {
		t.Fatalf("pushed %v, quit = %v", *got, m.quit)
	}
}

func TestContributeScreenAFailedPushIsShownAndTheOthersStillPush(t *testing.T) {
	_, push := recorder("alpha")
	m := newContributeUI(contribFixture(), push)
	drive(m, "enter")
	if m.items[0].state != pushFailed || m.items[1].state != pushDone {
		t.Fatalf("states = %d, %d", m.items[0].state, m.items[1].state)
	}
	v := m.View()
	if !strings.Contains(v, "the registry rejected alpha") || !strings.Contains(v, "skill/beta  ✓") {
		t.Fatalf("the outcomes are not shown:\n%s", v)
	}
}

func TestContributeScreenShowsTheMessageAndTheDiffOfTheRowUnderTheCursor(t *testing.T) {
	_, push := recorder()
	m := newContributeUI(contribFixture(), push)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 30})
	drive(m, "down")
	v := m.View()
	for _, want := range []string{"skills/beta: changes from app", "resolved: abc", "-old beta", "+new beta"} {
		if !strings.Contains(v, want) {
			t.Fatalf("the pane misses %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "+new alpha") {
		t.Fatalf("the pane shows the row the cursor left:\n%s", v)
	}
}

func TestContributeScreenOnANarrowTerminalOpensTheDiffFullScreenWithTab(t *testing.T) {
	_, push := recorder()
	m := newContributeUI(contribFixture(), push)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 30})
	if v := m.View(); strings.Contains(v, "+new alpha") {
		t.Fatalf("the narrow list shows the diff beside it:\n%s", v)
	}
	drive(m, "tab")
	if v := m.View(); !strings.Contains(v, "+new alpha") || strings.Contains(v, "skill/beta") {
		t.Fatalf("tab does not open the diff full screen:\n%s", v)
	}
	drive(m, "esc")
	if v := m.View(); !strings.Contains(v, "skill/beta") || m.quit {
		t.Fatalf("esc does not go back to the list (quit = %v):\n%s", m.quit, v)
	}
}

func TestContributeScreenEditsTheTitleAndTheDescriptionOfOneContribution(t *testing.T) {
	_, push := recorder()
	m := newContributeUI(contribFixture(), push)
	drive(m, "e", "ctrl+u", "fix the typo", "tab", "the second line was wrong", "ctrl+s")
	alpha, beta := m.items[0].c, m.items[1].c
	if alpha.title != "fix the typo" || alpha.desc != "the second line was wrong" {
		t.Fatalf("alpha = %q / %q", alpha.title, alpha.desc)
	}
	if beta.title != "skills/beta: changes from app" || beta.desc != "" {
		t.Fatalf("editing alpha changed beta: %q / %q", beta.title, beta.desc)
	}
	if want := "fix the typo\n\nthe second line was wrong\n\nresolved: abc\n\nfiles:\n- SKILL.md\n"; alpha.message() != want {
		t.Fatalf("message = %q", alpha.message())
	}
	v := m.View()
	if !strings.Contains(v, "[x] skill/alpha *") || strings.Contains(v, "skill/beta *") {
		t.Fatalf("the edited row is not marked, or the other one is:\n%s", v)
	}
	if !strings.Contains(v, "the second line was wrong") {
		t.Fatalf("the pane does not show the edited message:\n%s", v)
	}
}

func TestContributeScreenAnEmptyTitleGoesBackToTheDefault(t *testing.T) {
	_, push := recorder()
	m := newContributeUI(contribFixture(), push)
	drive(m, "e", "ctrl+u", "esc")
	if got := m.items[0].c.title; got != "skills/alpha: changes from app" {
		t.Fatalf("title = %q", got)
	}
	if strings.Contains(m.View(), "skill/alpha *") || m.quit {
		t.Fatalf("an unchanged message is marked edited, or esc left the screen")
	}
}
