package cli

import (
	"errors"
	"io"
	"os"

	keys "github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/huh"
	"golang.org/x/term"
)

// The terminal seam: --json never prompts, and neither does a pipe or a CI run.
// Nothing interactive is built on those paths, so a form is never constructed
// there either.
var (
	isTTY = func() bool {
		return term.IsTerminal(int(os.Stdin.Fd()))
	}
	// promptInput hands each prompt its own input. On a terminal that is
	// always os.Stdin; the tests swap it for a queue that answers one prompt
	// per call, because a form reads its input in chunks and a single shared
	// reader would let the first prompt swallow the next one's answer.
	promptInput = func() io.Reader { return os.Stdin }
)

func interactive(g Globals) bool { return !g.JSON && isTTY() }

// ask runs one field as a huh form: the single place the binary draws a
// question. It writes to stderr, because stdout carries the command's output,
// and it ignores -q, because an unanswered question would hang.
//
// It reports whether the question was refused - esc, ctrl+c - and every caller
// answers that with the default its question declares, which is what a closed
// stdin gave before the forms existed. Anything else the run ends on leaves a
// value the caller can use: a field writes through to its value as it is
// answered and starts on the answer the question declares as its default.
func ask(r *Reporter, field huh.Field) bool {
	form := huh.NewForm(huh.NewGroup(field)).
		WithKeyMap(escAborts()).
		WithTheme(huh.ThemeBase()).
		WithInput(promptInput()).
		WithOutput(r.stderr)
	return errors.Is(form.Run(), huh.ErrUserAborted)
}

// escAborts is huh's keymap with esc added to the quit binding: out of the box
// only ctrl+c refuses a form, and esc is left to the filter and back actions,
// so a prompt with nothing left to read would never end. The form checks quit
// before the field sees the key, so esc refuses even a filtered list.
func escAborts() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.Quit = keys.NewBinding(keys.WithKeys("ctrl+c", "esc"))
	return km
}
