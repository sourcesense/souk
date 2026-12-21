package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// presetRepo is a git repository of any shape holding goService at a path no
// registry convention knows, tagged v1, and then moved on with a second preset
// at HEAD.
func presetRepo(t *testing.T) (url, v1, head string) {
	t.Helper()
	url = gitRegistry(t, map[string]string{"team/go.yaml": goService})
	dir := repoDir(url)
	runGit(t, dir, "tag", "v1")
	v1 = runGit(t, dir, "rev-parse", "HEAD")
	head = commit(t, dir, map[string]string{"team/go.yaml": "version: 1\nregistries:\n  other: ./other-registry\n"})
	return url, v1, head
}

func TestPresetApplyFromAGitLocationReadsThePathAtTheRef(t *testing.T) {
	url, v1, _ := presetRepo(t)
	dir := presetProject(t, presetDefault, nil)
	loc := url + "//team/go.yaml"
	code, out, errOut := run(t, "-C", dir, "presets", "apply", loc+"@v1")
	if code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "acme: ./acme-registry") || strings.Contains(got, "other:") {
		t.Fatalf("descriptor did not get the preset at v1:\n%s", got)
	}
	if n := strings.Count(got, "# from preset "+loc+"@"+v1+"\n"); n != 5 {
		t.Fatalf("provenance comments = %d, want 5:\n%s", n, got)
	}
}

func TestPresetApplyFromAGitLocationWithoutARefReadsHead(t *testing.T) {
	url, _, head := presetRepo(t)
	dir := presetProject(t, presetDefault, nil)
	loc := url + "//team/go.yaml"
	if code, out, errOut := run(t, "-C", dir, "presets", "apply", loc); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "# from preset "+loc+"@"+head+"\n  other: ./other-registry") {
		t.Fatalf("descriptor did not get the preset at HEAD:\n%s", got)
	}
}

// rawServer serves files over TLS and makes it the client presets use.
func rawServer(t *testing.T, files map[string]string) string {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	prev := presetHTTP
	presetHTTP = srv.Client()
	t.Cleanup(func() { presetHTTP = prev })
	return srv.URL
}

func TestPresetApplyFromAnHTTPSURLAppliesTheRawFile(t *testing.T) {
	loc := rawServer(t, map[string]string{"/gist/go.yaml": goService}) + "/gist/go.yaml"
	dir := presetProject(t, presetDefault, nil)
	if code, out, errOut := run(t, "-C", dir, "presets", "apply", loc); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	got := descriptorOf(t, dir)
	if !strings.Contains(got, "acme: ./acme-registry") {
		t.Fatalf("descriptor did not get the preset:\n%s", got)
	}
	if n := strings.Count(got, "# from preset "+loc+"\n"); n != 5 {
		t.Fatalf("provenance comments = %d, want 5:\n%s", n, got)
	}
}

func TestInitPresetAcceptsBothLocations(t *testing.T) {
	url, v1, _ := presetRepo(t)
	raw := rawServer(t, map[string]string{"/p.yaml": "version: 1\nregistries:\n  house: ./local-registry\n"}) + "/p.yaml"
	dir := presetProject(t, presetDefault, nil)
	if err := os.Remove(filepath.Join(dir, DescriptorName)); err != nil {
		t.Fatal(err)
	}
	loc := url + "//team/go.yaml@v1"
	if code, out, errOut := run(t, "-C", dir, "init", "--preset", loc, "--preset", raw); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	got := descriptorOf(t, dir)
	for _, want := range []string{
		"# from preset " + url + "//team/go.yaml@" + v1 + "\n  acme: ./acme-registry",
		"# from preset " + raw + "\n  house: ./local-registry",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("descriptor missing %q:\n%s", want, got)
		}
	}
}

func TestPresetByLocationFollowsTheContentRules(t *testing.T) {
	open := "version: 1\nskills:\n  - source: acme\n    include: [skills/gamma]\n"
	url := gitRegistry(t, map[string]string{"open.yaml": open})
	raw := rawServer(t, map[string]string{"/open.yaml": open}) + "/open.yaml"
	for _, loc := range []string{url + "//open.yaml", raw} {
		dir := presetProject(t, presetDefault, nil)
		code, _, errOut := run(t, "-C", dir, "presets", "apply", loc)
		if code != ExitConfig || !strings.Contains(errOut, "undeclared-alias") && !strings.Contains(errOut, "does not declare") {
			t.Fatalf("%s: exit = %d (%q)", loc, code, errOut)
		}
		if got := descriptorOf(t, dir); got != presetDefault {
			t.Fatalf("%s: descriptor touched:\n%s", loc, got)
		}
	}
	// a collision on an alias is refused the same way as for a named preset
	taken := gitRegistry(t, map[string]string{"p.yaml": "version: 1\nregistries:\n  acme: ./other-registry\n"})
	dir := presetProject(t, presetDefault+"  acme: ./acme-registry\n", nil)
	before := descriptorOf(t, dir)
	if code, _, errOut := run(t, "-C", dir, "presets", "apply", taken+"//p.yaml"); code != ExitConfig || !strings.Contains(errOut, "rename one of the two aliases") {
		t.Fatalf("alias collision: exit = %d (%q)", code, errOut)
	}
	if descriptorOf(t, dir) != before {
		t.Fatal("alias collision touched the descriptor")
	}
}

func TestPresetAliasOnTheSameSourceSpelledDifferentlyIsNoCollision(t *testing.T) {
	loc := gitRegistry(t, map[string]string{"p.yaml": "version: 1\nregistries:\n  acme: acme-registry/\nskills:\n  - source: acme\n    include: [skills/gamma]\n"})
	dir := presetProject(t, presetDefault+"  acme: ./acme-registry\n", nil)
	if code, _, errOut := run(t, "-C", dir, "presets", "apply", loc+"//p.yaml"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); strings.Count(got, "acme:") != 1 {
		t.Fatalf("alias written twice:\n%s", got)
	}
}

func TestPresetEntryOnTheSameSourceSpelledDifferentlyIsAlreadyDeclared(t *testing.T) {
	url := gitRegistry(t, map[string]string{"skills/gamma/SKILL.md": "---\nname: gamma\n---\ng\n"})
	loc := gitRegistry(t, map[string]string{"p.yaml": "version: 1\nskills:\n  - source: " + url + ".git\n    include: [skills/gamma]\n"})
	dir := presetProject(t, presetDefault+"skills:\n  - source: "+url+"\n    include: [skills/gamma]\n", nil)
	if code, _, errOut := run(t, "-C", dir, "presets", "apply", loc+"//p.yaml"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); strings.Count(got, "skills/gamma") != 1 {
		t.Fatalf("entry written twice:\n%s", got)
	}
}

func TestPresetByLocationThatCannotBeReadLeavesTheDescriptorUntouched(t *testing.T) {
	url, _, _ := presetRepo(t)
	raw := rawServer(t, nil)
	for _, c := range []struct {
		loc  string
		code int
		says string
	}{
		{"file:///nonexistent/repo.git//p.yaml", ExitNetwork, "cannot"},
		{url + "//team/missing.yaml", ExitConfig, "has no file team/missing.yaml"},
		{url + "//team/go.yaml@no-such-tag", ExitNetwork, "no-such-tag"},
		{raw + "/missing.yaml", ExitConfig, "404"},
		{"https://127.0.0.1:1/p.yaml", ExitNetwork, "cannot fetch"},
	} {
		dir := presetProject(t, presetDefault, nil)
		code, _, errOut := run(t, "-C", dir, "presets", "apply", c.loc)
		if code != c.code || !strings.Contains(errOut, c.says) {
			t.Fatalf("%s: exit = %d (%q), want %d saying %q", c.loc, code, errOut, c.code, c.says)
		}
		if got := descriptorOf(t, dir); got != presetDefault {
			t.Fatalf("%s: descriptor touched:\n%s", c.loc, got)
		}
	}
}

// A location is no registry: `presets info` names the preset by its location
// and prints no empty row.
func TestPresetsInfoOnALocationPrintsNoEmptyRow(t *testing.T) {
	url, v1, _ := presetRepo(t)
	https := rawServer(t, map[string]string{"/gist/go.yaml": goService}) + "/gist/go.yaml"
	dir := presetProject(t, presetDefault, nil)
	for _, loc := range []string{url + "//team/go.yaml@v1", https} {
		code, out, errOut := run(t, "-C", dir, "presets", "info", loc)
		if code != ExitOK {
			t.Fatalf("%s: exit = %d (%q)", loc, code, errOut)
		}
		for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
			if len(strings.Fields(l)) < 2 && !strings.HasPrefix(l, " ") {
				t.Fatalf("%s: empty row %q:\n%s", loc, l, out)
			}
		}
		if strings.Contains(out, "registry ") {
			t.Fatalf("%s: a location has no registry row:\n%s", loc, out)
		}
	}
	if _, out, _ := run(t, "-C", dir, "presets", "info", url+"//team/go.yaml@v1"); !strings.Contains(out, "sha          "+v1) {
		t.Fatalf("the sha row is not the resolved sha:\n%s", out)
	}
}
