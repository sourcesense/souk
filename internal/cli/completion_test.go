package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestCompletionPrintsAScriptForEachShell(t *testing.T) {
	for shell, marker := range map[string]string{
		"bash": "complete -o default -F _souk souk",
		"zsh":  "#compdef souk",
		"fish": "complete -c souk",
	} {
		code, out, errOut := run(t, "-C", t.TempDir(), "completion", shell)
		if code != ExitOK {
			t.Fatalf("%s: exit = %d (%q)", shell, code, errOut)
		}
		if !strings.Contains(out, marker) || !strings.Contains(out, "souk __complete") {
			t.Fatalf("%s script misses %q or the __complete call:\n%s", shell, marker, out)
		}
	}
}

func TestCompletionRefusesAnUnknownShell(t *testing.T) {
	code, _, _ := run(t, "completion", "powershell")
	if code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
}

func candidates(t *testing.T, words ...string) []string {
	t.Helper()
	code, out, errOut := run(t, append([]string{"__complete"}, words...)...)
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	return strings.Fields(out)
}

func wantAll(t *testing.T, got []string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Fatalf("candidates miss %q: %v", w, got)
		}
	}
}

func TestCompleteOffersCommandsVerbsAndFlags(t *testing.T) {
	dir := t.TempDir()
	wantAll(t, candidates(t, "-C", dir), "sync", "skills", "completion", "help", "--json", "-C")
	wantAll(t, candidates(t, "-C", dir, "skills"), "ls", "info", "add", "rm", "update")
	wantAll(t, candidates(t, "-C", dir, "sync"), "--dry-run", "--prune", "--json")
	wantAll(t, candidates(t, "-C", dir, "skills", "add"), "--source", "--as", "--no-sync", "--quiet", "-q")
	wantAll(t, candidates(t, "completion"), "zsh", "bash", "fish")
	if got := candidates(t, "-C", dir, "skills", "add", "--source"); len(got) != 0 {
		t.Fatalf("a flag's value gets no candidates, got %v", got)
	}
	if got := candidates(t, "-C"); len(got) != 0 {
		t.Fatalf("-C's directory gets no candidates, got %v", got)
	}
}

const completionProject = minimal + "skills:\n  - source: default\n    include: [skills/golang-review, skills/deploy]\n" +
	"rules:\n  - source: default\n    include: [rules/style]\n"

func TestCompleteOffersTheDeclaredNames(t *testing.T) {
	dir := project(t, completionProject)
	for _, verb := range []string{"rm", "update", "info"} {
		got := candidates(t, "-C", dir, "skills", verb)
		wantAll(t, got, "golang-review", "deploy")
		if slices.Contains(got, "style") {
			t.Fatalf("skills %s offers a rule: %v", verb, got)
		}
	}
	wantAll(t, candidates(t, "-C", dir, "rules", "rm"), "style")
	wantAll(t, candidates(t, "-C", dir, "update"), "golang-review", "deploy", "style")
	wantAll(t, candidates(t, "-C", dir, "registry", "rm"), "default")
	if got := candidates(t, "-C", dir, "skills", "rm", "deploy"); slices.Contains(got, "deploy") {
		t.Fatalf("a name already typed is offered again: %v", got)
	}
	if got := candidates(t, "-C", dir, "skills", "add"); slices.Contains(got, "deploy") {
		t.Fatalf("add offers declared names: %v", got)
	}
}
