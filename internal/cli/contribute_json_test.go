package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type contributeEnvelope struct {
	Command     string `json:"command"`
	ExitCode    int    `json:"exit_code"`
	Data        contributeData
	Diagnostics []Diagnostic `json:"diagnostics"`
}

func contributeJSON(t *testing.T, args ...string) (int, contributeEnvelope) {
	t.Helper()
	code, out, _ := run(t, append([]string{"--json"}, args...)...)
	var env contributeEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("not an envelope: %v\n%s", err, out)
	}
	return code, env
}

func TestContributeDryRunShowsSummariesAndBranchesAndChangesNothing(t *testing.T) {
	notty(t)
	dir, url, tmp := contribProject(t)
	before := snapshot(t, dir)
	code, out, errOut := run(t, "-C", dir, "contribute", "--dry-run")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	for _, want := range []string{"skill/alpha: 1 file changed", "souk/skills/alpha", "--dry-run"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output misses %q:\n%s", want, out)
		}
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("a dry run pushed %q", got)
	}
	sameSnapshot(t, before, snapshot(t, dir))
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("a temp directory was left behind: %s", left[0].Name())
	}
}

func TestContributeDryRunNeverPromptsEvenOnATerminal(t *testing.T) {
	tty(t) // no answer queued: a prompt would end as a refusal and say so
	dir, url, _ := contribProject(t)
	code, out, errOut := run(t, "-C", dir, "contribute", "--dry-run")
	if code != ExitOK || strings.Contains(out, "Nothing was contributed") || strings.Contains(errOut, "Push") {
		t.Fatalf("exit = %d, it prompted:\n%s\n%s", code, out, errOut)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q", got)
	}
}

func TestContributeDryRunReportsRefusalsWithTheExitCodesOfARealRun(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	runGit(t, repoDir(url), "branch", "souk/skills/alpha")
	code, out, _ := run(t, "-C", dir, "contribute", "--dry-run")
	if code != ExitConfig || !strings.Contains(out, "already exists") {
		t.Fatalf("exit = %d, want %d:\n%s", code, ExitConfig, out)
	}
}

func TestContributeDryRunJSONListsTheBranchesAndPushesNothing(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	code, env := contributeJSON(t, "-C", dir, "contribute", "--dry-run")
	if code != ExitOK || env.ExitCode != code || env.Command != "contribute" {
		t.Fatalf("exit = %d, envelope %+v", code, env)
	}
	want := contributeRow{Type: "skill", Name: "alpha", Branch: "souk/skills/alpha", URL: url, Outcome: "would-push"}
	if !env.Data.DryRun || len(env.Data.Resources) != 1 || env.Data.Resources[0] != want {
		t.Fatalf("data = %+v, want row %+v", env.Data, want)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q", got)
	}
}

func TestContributeJSONWithoutYesIsExitTwoNamingItAndPushesNothing(t *testing.T) {
	tty(t, keyYes) // --json never prompts, a terminal or not
	dir, url, _ := contribProject(t)
	code, env := contributeJSON(t, "-C", dir, "contribute")
	if code != ExitConfig || env.ExitCode != ExitConfig || len(env.Diagnostics) != 1 ||
		!strings.Contains(env.Diagnostics[0].Message, "--yes") {
		t.Fatalf("exit = %d, envelope %+v", code, env)
	}
	if got := branches(t, url); got != "" {
		t.Fatalf("branches = %q", got)
	}
}

func TestContributeJSONListsPushedAndFailedResources(t *testing.T) {
	notty(t)
	dir, url, _ := contribProject(t)
	if err := os.WriteFile(filepath.Join(dir, DefaultSkillsDir, "beta", SkillManifest),
		[]byte("---\nname: beta\n---\nbeta edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rejectPushes(t, url, "souk/skills/beta")
	code, env := contributeJSON(t, "-C", dir, "contribute", "--yes")
	if code != ExitNetwork || env.ExitCode != ExitNetwork {
		t.Fatalf("exit = %d, envelope %+v", code, env)
	}
	got := map[string]contributeRow{}
	for _, row := range env.Data.Resources {
		got[row.Name] = row
	}
	if r := got["alpha"]; r.Outcome != "pushed" || r.Branch != "souk/skills/alpha" || r.URL != url {
		t.Fatalf("alpha = %+v", r)
	}
	if r := got["beta"]; r.Outcome != "failed" || r.Code != "push-rejected" || r.Reason == "" {
		t.Fatalf("beta = %+v", r)
	}
	if env.Data.DryRun {
		t.Fatal("dry_run is set on a real run")
	}
}

func TestContributeJSONListsSkippedResources(t *testing.T) {
	notty(t)
	dir, _ := mixedProject(t)
	code, env := contributeJSON(t, "-C", dir, "contribute", "--yes")
	if code != ExitOK {
		t.Fatalf("exit = %d, envelope %+v", code, env)
	}
	got := map[string]contributeRow{}
	for _, row := range env.Data.Resources {
		got[row.Name] = row
	}
	if got["alpha"].Outcome != "pushed" {
		t.Fatalf("alpha = %+v", got["alpha"])
	}
	for _, name := range []string{"viaurl", "viapath"} {
		if r := got[name]; r.Outcome != "skipped" || r.Reason == "" || r.Branch != "" {
			t.Fatalf("%s = %+v", name, r)
		}
	}
}
