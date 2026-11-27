package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestNoArgsPrintsUsageAndCommandList(t *testing.T) {
	notty(t) // on a terminal, inside souk's own repository, it is the browser
	code, _, errOut := run(t)
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, "Usage:") || !strings.Contains(errOut, "init") {
		t.Fatalf("usage missing command list: %q", errOut)
	}
}

func TestHelpIsExitZero(t *testing.T) {
	code, out, _ := run(t, "help")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(out, "Usage:") {
		t.Fatalf("no usage on stdout: %q", out)
	}
}

func TestUnknownCommandIsExitTwo(t *testing.T) {
	code, _, _ := run(t, "frobnicate")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
}

func TestGlobalFlagsParsedAnywhere(t *testing.T) {
	g, rest, err := parseGlobals([]string{"-v", "init", "--json", "-C", "/tmp/x", "--no-cache", "--force", "-q"})
	if err != nil {
		t.Fatal(err)
	}
	if !g.JSON || !g.NoCache || !g.Force || g.Dir != "/tmp/x" {
		t.Fatalf("globals = %+v", g)
	}
	if g.Verbosity != 0 {
		t.Fatalf("verbosity = %d, want 0 (-v then -q)", g.Verbosity)
	}
	if len(rest) != 1 || rest[0] != "init" {
		t.Fatalf("rest = %v", rest)
	}
}

func TestGlobalFlagMissingValueIsExitTwo(t *testing.T) {
	code, _, _ := run(t, "-C")
	if code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
}

func TestInitWritesDescriptorAndNothingElse(t *testing.T) {
	dir := t.TempDir()
	code, out, errOut := run(t, "-C", dir, "init", "--no-preset")
	if code != ExitOK {
		t.Fatalf("exit = %d (stderr=%q)", code, errOut)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != DescriptorName {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("init created %v, want only %s", names, DescriptorName)
	}
	b, err := os.ReadFile(filepath.Join(dir, DescriptorName))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(b), "\n")
	if lines[0] != "# yaml-language-server: $schema=https://raw.githubusercontent.com/sourcesense/souk/main/souk.schema.json" {
		t.Fatalf("first line = %q", lines[0])
	}
	if !strings.Contains(string(b), "version: 1") {
		t.Fatalf("no version: %s", b)
	}
	// the binary knows no registry, so without a preset init declares none
	if !strings.Contains(string(b), "registries: {}") || strings.Contains(string(b), "default") {
		t.Fatalf("init declared a registry: %s", b)
	}
	if !strings.Contains(out, "souk doctor") {
		t.Fatalf("does not point at doctor: %q", out)
	}
}

func TestInitCountsExistingSkillsAndRules(t *testing.T) {
	dir := t.TempDir()
	mk := func(p string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(p)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mk("_claude/skills/alpha")
	mk("_claude/skills/beta")
	mk("_claude/rules/golang")
	mk("_claude/rules/java")
	mk("_claude/rules/nested")
	if err := os.Rename(filepath.Join(dir, "_claude"), filepath.Join(dir, ".claude")); err != nil {
		t.Fatal(err)
	}
	write := func(p string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(p)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".claude/skills/alpha/SKILL.md")
	write(".claude/rules/golang/golang.md")
	write(".claude/rules/java/java.md")
	write(".claude/rules/nested/deep.md")
	write(".claude/rules/notes.txt")

	code, out, errOut := run(t, "-C", dir, "init")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if !strings.Contains(out, "2 skills") || !strings.Contains(out, "3 rules") {
		t.Fatalf("counts wrong: %q", out)
	}
}

func TestInitTwiceIsExitTwo(t *testing.T) {
	dir := t.TempDir()
	if code, _, _ := run(t, "-C", dir, "init"); code != ExitOK {
		t.Fatalf("first init exit = %d", code)
	}
	code, _, errOut := run(t, "-C", dir, "init")
	if code != ExitConfig {
		t.Fatalf("second init exit = %d, want %d", code, ExitConfig)
	}
	if !strings.Contains(errOut, DescriptorName) {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestInitInsideAnExistingProjectIsExitTwo(t *testing.T) {
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, DescriptorName), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(base, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run(t, "-C", sub, "init"); code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
}

func TestJSONEnvelopeOnSuccess(t *testing.T) {
	dir := t.TempDir()
	code, out, _ := run(t, "-C", dir, "--json", "init")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("stdout is not json: %q", out)
	}
	for _, k := range []string{"version", "command", "data", "diagnostics", "exit_code"} {
		if _, ok := env[k]; !ok {
			t.Fatalf("envelope missing %q: %v", k, env)
		}
	}
	if env["command"] != "init" {
		t.Fatalf("command = %v", env["command"])
	}
	if env["exit_code"].(float64) != 0 {
		t.Fatalf("exit_code = %v", env["exit_code"])
	}
	if _, ok := env["data"].(map[string]any); !ok {
		t.Fatalf("data is not an object: %v", env["data"])
	}
	if _, ok := env["diagnostics"].([]any); !ok {
		t.Fatalf("diagnostics is not an array: %v", env["diagnostics"])
	}
}

func TestJSONEnvelopeOnError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, DescriptorName), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run(t, "-C", dir, "--json", "init")
	if code != ExitConfig {
		t.Fatalf("exit = %d", code)
	}
	if errOut != "" {
		t.Fatalf("stderr should be empty in json mode: %q", errOut)
	}
	var env struct {
		ExitCode    int          `json:"exit_code"`
		Diagnostics []Diagnostic `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("stdout is not json: %q", out)
	}
	if env.ExitCode != ExitConfig {
		t.Fatalf("exit_code = %d", env.ExitCode)
	}
	if len(env.Diagnostics) == 0 || env.Diagnostics[0].Level != LevelError {
		t.Fatalf("diagnostics = %+v", env.Diagnostics)
	}
	if env.Diagnostics[0].Code == "" || env.Diagnostics[0].Message == "" {
		t.Fatalf("diagnostic not shaped: %+v", env.Diagnostics[0])
	}
}

func TestQuietSuppressesTheSummary(t *testing.T) {
	dir := t.TempDir()
	code, out, _ := run(t, "-C", dir, "-q", "init")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if strings.TrimSpace(out) != "" {
		t.Fatalf("stdout = %q, want empty", out)
	}
}

func TestExitCodeContract(t *testing.T) {
	got := []int{ExitOK, ExitOutOfSync, ExitConfig, ExitNetwork, ExitConflict}
	for i, c := range got {
		if c != i {
			t.Fatalf("exit codes are not 0..4: %v", got)
		}
	}
}

func TestJSONEnvelopeOnInvocationErrors(t *testing.T) {
	for _, args := range [][]string{{"--json"}, {"--json", "-C"}, {"--json", "frobnicate"}} {
		code, out, errOut := run(t, args...)
		if code != ExitConfig {
			t.Fatalf("%v: exit = %d", args, code)
		}
		if errOut != "" {
			t.Fatalf("%v: stderr = %q, want empty in json mode", args, errOut)
		}
		var env Envelope
		if err := json.Unmarshal([]byte(out), &env); err != nil {
			t.Fatalf("%v: stdout is not json: %q", args, out)
		}
		if env.ExitCode != ExitConfig || len(env.Diagnostics) == 0 {
			t.Fatalf("%v: envelope = %+v", args, env)
		}
	}
}

func TestVerboseReportsTheProjectRoot(t *testing.T) {
	dir := t.TempDir()
	code, _, errOut := run(t, "-C", dir, "-v", "init")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	if !strings.Contains(errOut, "project root") {
		t.Fatalf("stderr = %q", errOut)
	}
}

func TestVersionCommandAndFlagPrintTheVersion(t *testing.T) {
	for _, arg := range []string{"version", "--version"} {
		dir := t.TempDir() // no descriptor anywhere below it
		code, out, errOut := run(t, "-C", dir, arg)
		if code != ExitOK {
			t.Fatalf("%s: exit = %d (stderr=%q)", arg, code, errOut)
		}
		if strings.TrimSpace(out) != "souk "+Version {
			t.Fatalf("%s: stdout = %q, want %q", arg, out, "souk "+Version)
		}
	}
}

func TestVersionJSONCarriesTheVersionInData(t *testing.T) {
	code, out, _ := run(t, "--json", "--version")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	var env struct {
		Command string `json:"command"`
		Data    struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("bad json %q: %v", out, err)
	}
	if env.Command != "version" {
		t.Fatalf("command = %q, want version", env.Command)
	}
	if env.Data.Version != Version {
		t.Fatalf("data.version = %q, want %q", env.Data.Version, Version)
	}
}

func TestUsageListsTheVersionFlag(t *testing.T) {
	_, out, _ := run(t, "help")
	if !strings.Contains(out, "--version") {
		t.Fatalf("--version flag missing from usage: %q", out)
	}
}

func TestVersionFlagAfterCommandNamePrintsTheVersion(t *testing.T) {
	for _, args := range [][]string{
		{"skills", "ls", "--version"},
		{"sync", "--version"},
		{"status", "--version"},
	} {
		dir := t.TempDir() // no descriptor anywhere below it
		code, out, errOut := run(t, append([]string{"-C", dir}, args...)...)
		if code != ExitOK {
			t.Fatalf("%v: exit = %d (stderr=%q)", args, code, errOut)
		}
		if strings.TrimSpace(out) != "souk "+Version {
			t.Fatalf("%v: stdout = %q, want %q", args, out, "souk "+Version)
		}
	}
}

func TestVersionFlagAfterCommandNameCarriesTheSameJSONEnvelope(t *testing.T) {
	dir := t.TempDir()
	code, out, _ := run(t, "-C", dir, "skills", "ls", "--version", "--json")
	if code != ExitOK {
		t.Fatalf("exit = %d", code)
	}
	var env struct {
		Command string `json:"command"`
		Data    struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("bad json %q: %v", out, err)
	}
	if env.Command != "version" {
		t.Fatalf("command = %q, want version", env.Command)
	}
	if env.Data.Version != Version {
		t.Fatalf("data.version = %q, want %q", env.Data.Version, Version)
	}
}
