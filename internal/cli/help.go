package cli

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// Help is one contract with two renderings. Every command, every subcommand and
// every flag souk accepts is described once, here, and both the text usage and
// the `--json` payload are produced from that description: a flag a command
// parses but nobody wrote down here is a flag nobody can discover, and two
// hand-written usage strings would disagree with each other at the first change.
//
// `-h`/`--help` is a global, like `--version`: it is answered as soon as the
// command and the subcommand are resolved, before any argument is validated and
// before anything is loaded or written. Whoever asks for help is whoever does
// not know how the command is spelled, so an invocation that also happens to be
// malformed still gets the help rather than exit 2.

// flag is one option, as it is both printed and published.
type flag struct {
	Name string `json:"name"`          // "--source", or "-a, --all" when it has a short form
	Arg  string `json:"arg,omitempty"` // the value it takes, empty for a boolean
	Doc  string `json:"doc"`
}

// subcommand is one verb of a group command. A leaf command has none.
type subcommand struct {
	name    string
	summary string
	args    string // the argument line, flags excluded
	flags   []flag
}

// globalFlags are the flags accepted before or after the command name
// (SPEC section 7). They are listed under every help, because they apply to
// every command.
var globalFlags = []flag{
	{"-C", "<dir>", "project root (default: the nearest ancestor with souk.yaml)"},
	{"--json", "", "machine-readable output; never prompts"},
	{"--no-cache", "", "ignore the discovery and content caches"},
	{"--force", "", "allow destructive operations"},
	{"--version", "", "print the version and exit"},
	{"-h, --help", "", "print the help of the command and exit"},
	{"-v, --verbose", "", "more output"},
	{"-q, --quiet", "", "less output"},
}

// The flags more than one verb accepts are declared once and composed: a flag
// spelled twice is a flag that will be documented two ways.
var (
	sourceFlag  = flag{"--source", "<alias|url|path>", "the registry to take it from; a name needs one"}
	refFlag     = flag{"--ref", "<branch|tag|sha>", "the git ref to pin the entry to"}
	includeFlag = flag{"--include", "<path>", "select a path in the source; repeatable"}
	noSyncFlag  = flag{"--no-sync", "", "write souk.yaml and skip the implicit sync"}
	allFlag     = flag{"-a, --all", "", "list what the configured registries publish, not what this project declares"}
)

// addFlags are the flags of `add`, which is the same verb for skills and rules.
var addFlags = []flag{
	sourceFlag, refFlag,
	{"--as", "<name>", "install it under another name; selects exactly one resource"},
	includeFlag,
	{"--all", "", "select everything the source publishes of this type"},
	noSyncFlag,
}

var lsFlags = []flag{allFlag}

// typeSubcommands is the verb set skills and rules share. typ is the singular -
// TypeSkill, TypeRule - and section the plural the command is spelled with.
func typeSubcommands(typ, section string) []subcommand {
	return []subcommand{
		{"ls", "list the declared " + section + ", or with -a what the registries publish", "", lsFlags},
		{"info", "describe one " + typ + ", declared or available", "<name>", nil},
		{"add", "declare one or more " + section + " and sync", "[<name|url>...]", addFlags},
		{"rm", "drop declared " + section + " and sync", "<name>...", []flag{noSyncFlag}},
		{"update", "re-resolve the sources the named " + section + " come from", "[<name>...]", nil},
	}
}

// pluginSubcommands are the verbs of `plugins`. A plugin is installed whole
// and named by its plugin.json, so `add` takes no `--as`; `souk update` moves
// plugins with everything else.
var pluginSubcommands = []subcommand{
	{"ls", "list the declared plugins, or with -a what the registries publish", "", lsFlags},
	{"add", "declare one or more plugins and sync", "[<name|url>...]", []flag{
		sourceFlag, refFlag, includeFlag,
		{"--all", "", "select every plugin the source publishes"},
		noSyncFlag,
	}},
	{"rm", "drop declared plugins and sync", "<name>...", []flag{noSyncFlag}},
}

// helpData is one command's help: the text usage and the --json payload are
// both rendered from it.
type helpData struct {
	Command     string     `json:"command"`
	Summary     string     `json:"summary,omitempty"`
	Usage       string     `json:"usage"`
	Subcommands []helpVerb `json:"subcommands,omitempty"`
	Flags       []flag     `json:"flags,omitempty"`
	Globals     []flag     `json:"globals"`
	Commands    []helpVerb `json:"commands,omitempty"`
}

type helpVerb struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

// topHelp is the help of `souk` itself: the command list.
func topHelp() helpData {
	h := helpData{
		Command: "souk",
		Summary: "package manager for a project's reusable resources",
		Usage:   "souk [global flags] <command> [arguments]",
		Globals: globalFlags,
	}
	for _, name := range slices.Sorted(maps.Keys(commands)) {
		h.Commands = append(h.Commands, helpVerb{name, commands[name].summary})
	}
	h.Commands = append(h.Commands, helpVerb{"help", "print this message"})
	return h
}

// commandHelp is the help of one command: the subcommand list for a group, the
// flags for a leaf.
func commandHelp(name string) helpData {
	c := commands[name]
	h := helpData{
		Command: "souk " + name,
		Summary: c.summary,
		Usage:   strings.TrimRight("souk "+name+" "+usageArgs(c.subs, c.args, c.flags), " "),
		Flags:   c.flags,
		Globals: globalFlags,
	}
	for _, s := range c.subs {
		h.Subcommands = append(h.Subcommands, helpVerb{s.name, s.summary})
	}
	return h
}

// subcommandHelp is the help of one verb of a group command.
func subcommandHelp(name string, s subcommand) helpData {
	return helpData{
		Command: "souk " + name + " " + s.name,
		Summary: s.summary,
		Usage:   strings.TrimRight("souk "+name+" "+s.name+" "+usageArgs(nil, s.args, s.flags), " "),
		Flags:   s.flags,
		Globals: globalFlags,
	}
}

// usageArgs is the tail of a usage line: what the command takes after its name.
func usageArgs(subs []subcommand, args string, flags []flag) string {
	var parts []string
	if len(subs) > 0 {
		parts = append(parts, "<subcommand>")
	}
	if len(flags) > 0 {
		parts = append(parts, "[flags]")
	}
	if args != "" {
		parts = append(parts, args)
	}
	return strings.Join(parts, " ")
}

// subcommand looks one verb up on a group command.
func (c command) subcommand(name string) (subcommand, bool) {
	for _, s := range c.subs {
		if s.name == name {
			return s, true
		}
	}
	return subcommand{}, false
}

// render writes the text form of a help. It is the only place a usage line is
// printed, `souk` with no command included.
func (h helpData) render(w io.Writer) {
	if h.Summary != "" && h.Command != "souk" {
		fmt.Fprintf(w, "%s - %s\n\n", h.Command, h.Summary)
	}
	fmt.Fprintf(w, "Usage: %s\n", h.Usage)
	section(w, "Commands", h.Commands)
	section(w, "Subcommands", h.Subcommands)
	flagSection(w, "Flags", h.Flags)
	flagSection(w, "Global flags", h.Globals)
}

func section(w io.Writer, title string, verbs []helpVerb) {
	if len(verbs) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s:\n", title)
	width := 0
	for _, v := range verbs {
		width = max(width, len(v.Name))
	}
	for _, v := range verbs {
		fmt.Fprintf(w, "  %-*s  %s\n", width, v.Name, v.Summary)
	}
}

func flagSection(w io.Writer, title string, flags []flag) {
	if len(flags) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s:\n", title)
	spelled := make([]string, len(flags))
	width := 0
	for i, f := range flags {
		spelled[i] = strings.TrimRight(f.Name+" "+f.Arg, " ")
		width = max(width, len(spelled[i]))
	}
	for i, f := range flags {
		fmt.Fprintf(w, "  %-*s  %s\n", width, spelled[i], f.Doc)
	}
}
