package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/lipgloss/table"
	"golang.org/x/term"
)

// Diagnostic levels, shared with doctor (SPEC section 7).
const (
	LevelError   = "error"
	LevelWarning = "warning"
	LevelInfo    = "info"
)

// Diagnostic is one entry of the --json envelope's `diagnostics` list.
type Diagnostic struct {
	Level    string `json:"level"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	Resource string `json:"resource,omitempty"`
}

// Envelope is the single --json shape every command emits on stdout.
type Envelope struct {
	Version     int          `json:"version"`
	Command     string       `json:"command"`
	Data        any          `json:"data"`
	Diagnostics []Diagnostic `json:"diagnostics"`
	ExitCode    int          `json:"exit_code"`
}

const envelopeVersion = 1

// Reporter routes a command's output either to text streams or into the --json
// envelope: everything that goes to stderr in text mode becomes a diagnostic.
type Reporter struct {
	g       Globals
	command string
	stdout  io.Writer
	stderr  io.Writer
	diags   []Diagnostic
	data    any
}

func newReporter(g Globals, command string, stdout, stderr io.Writer) *Reporter {
	return &Reporter{g: g, command: command, stdout: stdout, stderr: stderr, diags: []Diagnostic{}}
}

// Printf writes a command's primary text output; in --json mode the payload
// travels in `data` instead, so nothing is printed.
func (r *Reporter) Printf(format string, args ...any) {
	if r.g.JSON || r.g.Verbosity < 0 {
		return
	}
	fmt.Fprintf(r.stdout, format+"\n", args...)
}

// Verbosef writes only under -v.
func (r *Reporter) Verbosef(format string, args ...any) {
	if r.g.JSON || r.g.Verbosity < 1 {
		return
	}
	fmt.Fprintf(r.stderr, format+"\n", args...)
}

// Prompt writes one line of an interactive question. It ignores -q, because an
// unanswered question would hang, and it is never reached under --json, which
// does not prompt.
func (r *Reporter) Prompt(format string, args ...any) {
	fmt.Fprintf(r.stderr, format+"\n", args...)
}

// Diag records a diagnostic; in text mode it goes to stderr immediately.
func (r *Reporter) Diag(d Diagnostic) {
	r.diags = append(r.diags, d)
	if r.g.JSON {
		return
	}
	if d.Level == LevelInfo && r.g.Verbosity < 0 {
		return
	}
	fmt.Fprintf(r.stderr, "souk: %s: %s\n", d.Level, d.Message)
}

// Table prints a bordered table through Printf, so --json and -q keep
// suppressing the text output.
func (r *Reporter) Table(header []string, rows [][]string) {
	rows = fitToWidth(header, rows, terminalWidth(r.stdout))
	cell := lipgloss.NewStyle().Padding(0, 1)
	t := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("240"))).
		Headers(header...).
		Rows(rows...).
		StyleFunc(func(row, _ int) lipgloss.Style {
			if row == table.HeaderRow {
				return cell.Bold(true)
			}
			return cell
		})
	for _, line := range strings.Split(t.String(), "\n") {
		r.Printf("%s", line)
	}
}

// terminalWidth is how wide the table may render. Output that is not a
// terminal - a pipe, a test buffer - gets a fixed width, so a redirected
// listing does not depend on the window it was run from.
func terminalWidth(w io.Writer) int {
	f, ok := w.(*os.File)
	if !ok {
		return defaultTableWidth
	}
	n, _, err := term.GetSize(int(f.Fd()))
	if err != nil || n <= 0 {
		return defaultTableWidth
	}
	return n
}

const (
	defaultTableWidth = 100
	minColumnWidth    = 12
)

// fitToWidth truncates the widest column until the table fits the terminal:
// one long cell - a description - otherwise pushes every border off the right
// edge and the whole table wraps into noise.
func fitToWidth(header []string, rows [][]string, width int) [][]string {
	widths := make([]int, len(header))
	for i, h := range header {
		widths[i] = lipgloss.Width(h)
	}
	for _, row := range rows {
		for i, c := range row {
			widths[i] = max(widths[i], lipgloss.Width(c))
		}
	}
	total := 1 // the closing border
	widest := 0
	for i, w := range widths {
		total += w + 3 // "| " before the cell and the space after it
		if w > widths[widest] {
			widest = i
		}
	}
	if total <= width {
		return rows
	}
	allowed := max(widths[widest]-(total-width), minColumnWidth)
	out := make([][]string, len(rows))
	for i, row := range rows {
		out[i] = slices.Clone(row)
		out[i][widest] = truncate(row[widest], allowed)
	}
	return out
}

func truncate(s string, width int) string {
	rs := []rune(s)
	if len(rs) <= width {
		return s
	}
	return strings.TrimRight(string(rs[:max(width-3, 1)]), " ,.;:-") + "..."
}

// SetCommand names the command in the --json envelope: a subcommand only knows
// its full name once its own arguments have been parsed.
func (r *Reporter) SetCommand(name string) { r.command = name }

// SetData sets the --json `data` payload.
func (r *Reporter) SetData(v any) { r.data = v }

// Finish emits the envelope in --json mode and returns the exit code.
func (r *Reporter) Finish(code int) int {
	if !r.g.JSON {
		return code
	}
	env := Envelope{
		Version:     envelopeVersion,
		Command:     r.command,
		Data:        r.data,
		Diagnostics: r.diags,
		ExitCode:    code,
	}
	if env.Data == nil {
		env.Data = struct{}{}
	}
	env.Data = emptyLists(env.Data)
	enc := json.NewEncoder(r.stdout)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(env); err != nil {
		fmt.Fprintf(r.stderr, "souk: error: cannot encode json output: %v\n", err)
		return ExitConfig
	}
	return code
}

// emptyLists gives a payload's nil slices an empty one instead. Every list in
// the envelope is documented as a list, so a consumer that ranges one must
// never meet a null - and a command that only ever appends to a field leaves
// it nil when nothing happened. Every payload is a struct.
func emptyLists(v any) any {
	rv := reflect.ValueOf(v)
	out := reflect.New(rv.Type()).Elem()
	out.Set(rv)
	for i := range out.NumField() {
		if f := out.Field(i); f.Kind() == reflect.Slice && f.IsNil() {
			f.Set(reflect.MakeSlice(f.Type(), 0, 0))
		}
	}
	return out.Interface()
}
