// Package cli implements the souk command line: global flags, the project
// root, the exit-code contract and the --json envelope.
package cli

import (
	"fmt"
	"io"
	"strings"
)

// Globals are the flags accepted before or after the command name (SPEC section 7).
type Globals struct {
	Dir       string // -C: forces the project root
	JSON      bool   // --json: machine-readable envelope on stdout, never prompts
	NoCache   bool   // --no-cache: ignore both caches
	Force     bool   // --force: allow destructive operations
	Version   bool   // --version: print the version and exit, whatever follows it
	Help      bool   // -h/--help: print the help of the resolved command and exit
	Verbosity int    // -v raises, -q lowers
}

// command is one top-level command, as it is run and as it is documented: the
// two are the same declaration, so `--help` can never describe a flag the
// parser does not accept (help.go).
type command struct {
	summary string
	args    string       // the argument line of a leaf command, flags excluded
	flags   []flag       // the flags a leaf command accepts
	subs    []subcommand // the verbs of a group command; a leaf has none
	run     func(g Globals, args []string, r *Reporter) error
}

var commands = map[string]command{
	"status": {summary: "show the declared resources and their state", run: runStatus},
	"sync": {summary: "reconcile the project with souk.yaml and souk.lock", run: runSync, flags: []flag{
		{"--dry-run", "", "report what would change and write nothing"},
		{"--check", "", "exit 1 when the project is out of sync, changing nothing"},
		{"--frozen", "", "refuse to resolve anything the lock does not already cover"},
		{"--restore", "", "rebuild every managed resource, drift included"},
		{"--prune", "", "remove the managed resources the descriptor no longer declares"},
	}},
	"update": {summary: "re-resolve the refs, rewrite the lock and sync", args: "[<name>...]",
		run: func(g Globals, args []string, r *Reporter) error { return runUpdate(g, "", args, r) }},
	"contribute": {summary: "send the edits made to managed resources back to their registry", run: runContribute, flags: []flag{
		{"--yes", "", "push without asking; the summary and the warning are still printed"},
		{"--dry-run", "", "print the summaries and the branches that would be pushed; ask nothing, push nothing"},
		{"-m", "<title>", "replace the commit title; the body keeps the resolved and the touched files"},
		{"--registry", "<alias>", "the git registry a named orphan is published to, when the descriptor declares more than one"},
		{"--path", "<path>", "where a named orphan goes in the registry, instead of skills/, plugins/ or rules/<name>"},
	}},
	"init": {summary: "create souk.yaml in the current project and apply the default preset", run: runInit, flags: []flag{
		{"--preset", "<location|name>", "apply this preset instead of the default one (or $SOUK_DEFAULT_PRESET); repeatable, the first one a location"},
		{"--no-preset", "", "apply no preset: write `registries: {}`"},
	}},
	"doctor": {summary: "report what is wrong with the project, and --fix what is mechanical", run: runDoctor, flags: []flag{
		{"--fix", "", "repair what can be repaired mechanically, short-form entries included; on a terminal, ask for each orphan whether to declare it unmanaged"},
		{"--unmanage-orphans", "", "declare every orphan unmanaged without asking, and repair nothing else unless --fix is given too"},
	}},
	"skills":     {summary: "add, remove or update declared skills", subs: typeSubcommands(TypeSkill, "skills"), run: typeCommand(TypeSkill, "skills")},
	"rules":      {summary: "add, remove or update declared rules", subs: typeSubcommands(TypeRule, "rules"), run: typeCommand(TypeRule, "rules")},
	"plugins":    {summary: "add, remove or list declared plugins", subs: pluginSubcommands, run: typeCommand(TypePlugin, "plugins")},
	"bundles":    {summary: "add, remove or list declared bundles", subs: bundleSubcommands, run: runBundles},
	"presets":    {summary: "apply a preset, or list what the registries publish", subs: presetSubcommands, run: runPresets},
	"registry":   {summary: "list, add or remove registry aliases", subs: registrySubcommands, run: runRegistry},
	"harnesses":  {summary: "list, add or remove this machine's harnesses", subs: harnessesSubcommands, run: runHarnesses},
	"version":    {summary: "print the version, also available as --version", run: runVersion},
	"completion": {summary: "print the shell completion script for zsh, bash or fish", args: "<zsh|bash|fish>", run: runCompletion},
}

var presetSubcommands = []subcommand{
	{"apply", "expand a preset into souk.yaml, then sync", "<name|location>...", []flag{
		{"--dry-run", "", "print the diff on souk.yaml and write nothing"},
		noSyncFlag,
	}},
	{"ls", "list the presets the registries publish; -a is the only shape", "", lsFlags},
	{"info", "describe what a preset expands into", "<name>", nil},
}

var registrySubcommands = []subcommand{
	{"ls", "list the registry aliases the descriptor declares", "", nil},
	{"add", "declare a registry alias", "<alias> <source>", []flag{
		{"--ref", "<branch|tag|sha>", "the channel every entry naming the alias reads it on"},
	}},
	{"rm", "drop a registry alias no entry uses", "<alias>", nil},
}

// runVersion prints the build's version; it never looks for a project root.
func runVersion(g Globals, args []string, r *Reporter) error {
	if len(args) > 0 {
		return errf(ExitConfig, "unexpected-argument", "version takes no arguments, got %s", args[0])
	}
	r.SetData(struct {
		Version string `json:"version"`
	}{Version})
	r.Printf("souk %s", Version)
	return nil
}

// Run executes one invocation and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	// The hidden endpoint the completion scripts call: before the globals are
	// parsed, because its arguments are the words of another invocation.
	if len(args) > 0 && args[0] == "__complete" {
		for _, c := range completions(args[1:]) {
			fmt.Fprintln(stdout, c)
		}
		return ExitOK
	}
	g, rest, err := parseGlobals(args)
	if err != nil {
		r := newReporter(g, "", stdout, stderr)
		r.Diag(Diagnostic{Level: LevelError, Code: "invalid-flag", Message: err.Error()})
		if !g.JSON {
			usage(stderr)
		}
		return r.Finish(ExitConfig)
	}
	if g.Version {
		r := newReporter(g, "version", stdout, stderr)
		_ = runVersion(g, nil, r) // with no arguments it cannot fail
		return r.Finish(ExitOK)
	}
	if len(rest) == 0 {
		if g.Help {
			return reportHelp(g, topHelp(), stdout, stderr)
		}
		// On a terminal, inside a project, no command is the browser.
		if interactive(g) {
			if dir, err := startDir(g); err == nil {
				if _, err := FindRoot(dir); err == nil {
					r := newReporter(g, "", stdout, stderr)
					if err := runBrowse(g, r); err != nil {
						r.Diag(diagOf(err))
						return r.Finish(codeOf(err))
					}
					return r.Finish(ExitOK)
				}
			}
		}
		r := newReporter(g, "", stdout, stderr)
		r.Diag(Diagnostic{Level: LevelError, Code: "no-command", Message: "no command given"})
		if !g.JSON {
			usage(stderr)
		}
		return r.Finish(ExitConfig)
	}
	name := rest[0]
	if name == "help" {
		// One spelling per question: `--help` is the only way to the help of a
		// command, so `help` stays the top-level one and says so.
		if len(rest) > 1 {
			r := newReporter(g, "help", stdout, stderr)
			r.Diag(Diagnostic{Level: LevelError, Code: "unexpected-argument",
				Message: "help takes no arguments: the help of a command is `souk " + strings.Join(rest[1:], " ") + " --help`"})
			return r.Finish(ExitConfig)
		}
		return reportHelp(g, topHelp(), stdout, stderr)
	}
	cmd, ok := commands[name]
	if !ok {
		r := newReporter(g, name, stdout, stderr)
		r.Diag(Diagnostic{Level: LevelError, Code: "unknown-command", Message: "unknown command " + name})
		if !g.JSON {
			usage(stderr)
		}
		return r.Finish(ExitConfig)
	}
	cmdArgs := rest[1:]
	// The help short-circuits as soon as the command and the subcommand are
	// resolved: before any validation, so a malformed invocation that asks for
	// help gets the help, and before any work, so nothing is loaded or written.
	// A group command with no subcommand is asking the same question.
	if g.Help || (len(cmd.subs) > 0 && len(cmdArgs) == 0) {
		return helpFor(g, name, cmd, cmdArgs, stdout, stderr)
	}
	r := newReporter(g, name, stdout, stderr)
	if err := cmd.run(g, cmdArgs, r); err != nil {
		d := diagOf(err)
		r.Diag(d)
		// A verb the group does not have is answered like a command souk does
		// not have: the diagnostic, then the help of the level that was typed.
		// It is also why the dispatchers do not spell their verbs out in prose:
		// the list lives in `subs`, and this is what prints it.
		if d.Code == "unknown-subcommand" && !g.JSON {
			commandHelp(name).render(stderr)
		}
		return r.Finish(codeOf(err))
	}
	return r.Finish(ExitOK)
}

// helpFor answers a resolved `--help`: the subcommand's help when one is named,
// the command's otherwise. A verb the group does not have is exit 2 with the
// group's help, exactly as an unknown command is exit 2 with the top-level one.
func helpFor(g Globals, name string, cmd command, args []string, stdout, stderr io.Writer) int {
	if len(cmd.subs) > 0 && len(args) > 0 {
		if sub, ok := cmd.subcommand(args[0]); ok {
			return reportHelp(g, subcommandHelp(name, sub), stdout, stderr)
		}
		r := newReporter(g, "help", stdout, stderr)
		r.Diag(Diagnostic{Level: LevelError, Code: "unknown-subcommand",
			Message: "unknown " + name + " subcommand " + args[0]})
		if !g.JSON {
			commandHelp(name).render(stderr)
		}
		return r.Finish(ExitConfig)
	}
	return reportHelp(g, commandHelp(name), stdout, stderr)
}

// reportHelp prints a help and exits 0. It ignores -q - a help nobody asked for
// is never printed, and one that was asked for must answer - and under --json it
// travels in the envelope like any other read.
func reportHelp(g Globals, h helpData, stdout, stderr io.Writer) int {
	r := newReporter(g, "help", stdout, stderr)
	r.SetData(h)
	if !g.JSON {
		h.render(stdout)
	}
	return r.Finish(ExitOK)
}

// parseGlobals pulls the global flags out of args wherever they appear and
// returns what is left: the command name and its own arguments.
func parseGlobals(args []string) (Globals, []string, error) {
	var g Globals
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch a {
		case "-C":
			if i+1 >= len(args) || args[i+1] == "" {
				return g, nil, errf(ExitConfig, "invalid-flag", "flag -C needs a directory")
			}
			i++
			g.Dir = args[i]
		case "--json":
			g.JSON = true
		case "--no-cache":
			g.NoCache = true
		case "--force":
			g.Force = true
		case "--version":
			g.Version = true
		case "-h", "--help":
			g.Help = true
		case "-v", "--verbose":
			g.Verbosity++
		case "-q", "--quiet":
			g.Verbosity--
		default:
			rest = append(rest, a)
		}
	}
	return g, rest, nil
}

// usage is the top-level help, printed on stderr when an invocation names no
// command or an unknown one.
func usage(w io.Writer) { topHelp().render(w) }
