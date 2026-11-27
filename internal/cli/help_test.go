package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestHelpFlagOnASubcommandListsItsFlags(t *testing.T) {
	dir := t.TempDir() // no descriptor: the help must not need a project
	code, out, errOut := run(t, "-C", dir, "skills", "add", "--help")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"souk skills add", "--source", "--ref", "--as", "--include", "--all", "--no-sync"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help misses %q:\n%s", want, out)
		}
	}
}

func TestHelpFlagOnAGroupListsItsSubcommands(t *testing.T) {
	code, out, errOut := run(t, "-C", t.TempDir(), "skills", "--help")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"ls", "info", "add", "rm", "update"} {
		if !strings.Contains(out, want) {
			t.Fatalf("help misses subcommand %q:\n%s", want, out)
		}
	}
}

// Every group answers a bare invocation with its help, not with an error: the
// dispatchers are written in four places and must not behave in four ways.
func TestGroupWithNoSubcommandPrintsItsHelp(t *testing.T) {
	for _, group := range []string{"skills", "rules", "bundles", "presets", "registry"} {
		code, out, errOut := run(t, "-C", t.TempDir(), group)
		if code != ExitOK {
			t.Fatalf("%s: exit = %d (%q)", group, code, errOut)
		}
		if !strings.Contains(out, "Usage: souk "+group) {
			t.Fatalf("%s: stdout = %q", group, out)
		}
	}
}

// Whoever asks for help is whoever does not know how the command is spelled, so
// the help wins over every validation the invocation would otherwise fail.
func TestHelpWinsOverAMalformedInvocation(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"skills", "add", "--help", "--source"}, // --source with no value
		{"skills", "rm", "--help"},              // no project, no name
		{"sync", "--help", "--frobnicate"},      // a flag sync does not accept
		{"registry", "add", "--help"},           // missing both arguments
	} {
		code, out, errOut := run(t, append([]string{"-C", dir}, args...)...)
		if code != ExitOK {
			t.Fatalf("%v: exit = %d (%q)", args, code, errOut)
		}
		if !strings.HasPrefix(out, "souk ") {
			t.Fatalf("%v: stdout = %q", args, out)
		}
	}
}

// A help is never a write: the descriptor a `--help` invocation would otherwise
// have created or edited must still not be there.
func TestHelpWritesNothing(t *testing.T) {
	dir := t.TempDir()
	if code, _, _ := run(t, "-C", dir, "init", "--help"); code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("init --help wrote %d entries", len(entries))
	}
}

func TestHelpJSONCarriesTheCommandDescription(t *testing.T) {
	code, out, _ := run(t, "-C", t.TempDir(), "--json", "skills", "add", "--help")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	var env struct {
		Command string   `json:"command"`
		Data    helpData `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("stdout is not json: %q", out)
	}
	if env.Command != "help" {
		t.Fatalf("command = %q", env.Command)
	}
	if env.Data.Command != "souk skills add" || env.Data.Usage == "" {
		t.Fatalf("data = %+v", env.Data)
	}
	names := []string{}
	for _, f := range env.Data.Flags {
		names = append(names, f.Name)
		if f.Doc == "" {
			t.Fatalf("flag %q has no doc", f.Name)
		}
	}
	for _, want := range []string{"--source", "--include"} {
		if !strings.Contains(strings.Join(names, " "), want) {
			t.Fatalf("flags = %v, want %s", names, want)
		}
	}
	if len(env.Data.Globals) == 0 {
		t.Fatalf("no global flags in the payload")
	}
}

// `--help` is one spelling and `help <command>` is not a second one.
func TestHelpVerbTakesNoArguments(t *testing.T) {
	code, _, errOut := run(t, "help", "skills")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, "souk skills --help") {
		t.Fatalf("stderr does not point at the one spelling: %q", errOut)
	}
}

func TestUnknownSubcommandWithHelpIsExitTwoAndPrintsTheGroupHelp(t *testing.T) {
	code, _, errOut := run(t, "-C", t.TempDir(), "skills", "frobnicate", "--help")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, "unknown skills subcommand") || !strings.Contains(errOut, "Subcommands:") {
		t.Fatalf("stderr = %q", errOut)
	}
}

// The verb list lives in `subs` and nowhere else, so an unknown verb is
// answered with it - with or without `--help`, as an unknown command is.
func TestUnknownSubcommandPrintsTheGroupHelp(t *testing.T) {
	for _, group := range []string{"skills", "rules", "presets", "registry"} {
		code, _, errOut := run(t, "-C", t.TempDir(), group, "frobnicate")
		if code != ExitConfig {
			t.Fatalf("%s: exit = %d, want %d", group, code, ExitConfig)
		}
		if !strings.Contains(errOut, "unknown "+group+" subcommand") {
			t.Fatalf("%s: stderr = %q", group, errOut)
		}
		if !strings.Contains(errOut, "Subcommands:") {
			t.Fatalf("%s: stderr does not carry the group help: %q", group, errOut)
		}
	}
}

func TestShortHelpFlagIsTheSameAsTheLongOne(t *testing.T) {
	_, long, _ := run(t, "-C", t.TempDir(), "sync", "--help")
	_, short, _ := run(t, "-C", t.TempDir(), "sync", "-h")
	if long != short || long == "" {
		t.Fatalf("-h = %q, --help = %q", short, long)
	}
}

// -q silences a command's output, never an answer that was asked for.
func TestQuietDoesNotSilenceTheHelp(t *testing.T) {
	_, out, _ := run(t, "-C", t.TempDir(), "-q", "doctor", "--help")
	if !strings.Contains(out, "--fix") {
		t.Fatalf("stdout = %q", out)
	}
}

// Every flag `add` documents is a flag `add` parses: the two lists are one
// declaration, and this is what keeps them one. parseOpts is the whole parser
// of add and rm, so it can be asked directly, without running anything.
func TestEveryDocumentedAddFlagIsParsed(t *testing.T) {
	for _, group := range []string{"skills", "rules"} {
		for _, s := range commands[group].subs {
			if s.name != "add" && s.name != "rm" {
				continue
			}
			for _, f := range s.flags {
				args := spell(f)
				if _, err := parseOpts(group+" "+s.name, args, s.name == "add"); err != nil {
					t.Errorf("souk %s %s documents %s and refuses it: %v", group, s.name, f.Name, err)
				}
			}
		}
	}
}

// spell turns a documented flag into the arguments that exercise it.
func spell(f flag) []string {
	name, _, _ := strings.Cut(f.Name, ",")
	name = strings.TrimSpace(name)
	if f.Arg == "" {
		return []string{name}
	}
	return []string{name, placeholder(f.Arg)}
}

func placeholder(arg string) string {
	if arg == "<key=value>" {
		return "k=v"
	}
	return "x"
}
