package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestMain keeps every test off the network: a bare init reads the default
// preset of this repository from a local server, whatever the machine's
// SOUK_DEFAULT_PRESET says.
func TestMain(m *testing.M) {
	os.Unsetenv(DefaultPresetEnv)
	b, err := os.ReadFile(filepath.Join("..", "..", "presets", "default.yaml"))
	if err != nil {
		panic(err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/presets/default.yaml") {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	presetHTTP, defaultPresetBase = srv.Client(), srv.URL+"/sourcesense/souk/"
	code := m.Run()
	srv.Close()
	os.Exit(code)
}

// defaultPresetFile is the default preset souk publishes, read from this
// repository so the tests apply the file a release serves.
func defaultPresetFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "presets", "default.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// defaultPresetServer serves files over TLS in place of
// raw.githubusercontent.com and records the paths asked for.
func defaultPresetServer(t *testing.T, files map[string]string) (base string, asked func() []string) {
	t.Helper()
	var mu sync.Mutex
	var paths []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	prevClient, prevBase := presetHTTP, defaultPresetBase
	presetHTTP, defaultPresetBase = srv.Client(), srv.URL+"/sourcesense/souk/"
	t.Cleanup(func() { presetHTTP, defaultPresetBase = prevClient, prevBase })
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), paths...)
	}
}

func TestBareInitAppliesTheDefaultPresetAtMain(t *testing.T) {
	base, asked := defaultPresetServer(t, map[string]string{
		"/sourcesense/souk/main/presets/default.yaml": defaultPresetFile(t),
	})
	dir := t.TempDir()
	if code, out, errOut := run(t, "-C", dir, "init"); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if got := asked(); len(got) != 1 || got[0] != "/sourcesense/souk/main/presets/default.yaml" {
		t.Fatalf("an untagged build read %v, want main", got)
	}
	got := descriptorOf(t, dir)
	for _, reg := range []string{
		"github.com/mattpocock/skills", "github.com/cathrynlavery/diagram-design",
		"github.com/michael-denyer/pstack-claude", "github.com/blader/humanizer",
		"github.com/dietrichgebert/ponytail", "github.com/backnotprop/plannotator",
	} {
		if !strings.Contains(got, reg) {
			t.Fatalf("default preset did not declare %s:\n%s", reg, got)
		}
	}
	if !strings.Contains(got, "# from preset "+base+"/sourcesense/souk/main/presets/default.yaml\n") {
		t.Fatalf("no https provenance comment:\n%s", got)
	}
	if strings.Contains(got, "skills:") || strings.Contains(got, "rules:") {
		t.Fatalf("the default preset installed a resource:\n%s", got)
	}
}

func TestATaggedBuildReadsTheDefaultPresetAtItsTag(t *testing.T) {
	_, asked := defaultPresetServer(t, map[string]string{
		"/sourcesense/souk/v2.0.0/presets/default.yaml": defaultPresetFile(t),
	})
	prev := Version
	Version = "2.0.0"
	t.Cleanup(func() { Version = prev })
	dir := t.TempDir()
	if code, out, errOut := run(t, "-C", dir, "init"); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if got := asked(); len(got) != 1 || got[0] != "/sourcesense/souk/v2.0.0/presets/default.yaml" {
		t.Fatalf("a 2.0.0 build read %v, want v2.0.0", got)
	}
}

const housePreset = "version: 1\nregistries:\n  house: github.com/acme/house\n"
const flagPreset = "version: 1\nregistries:\n  flagged: github.com/acme/flagged\n"

func TestDefaultPresetEnvReplacesTheDefaultPreset(t *testing.T) {
	base, asked := defaultPresetServer(t, map[string]string{"/acme/house.yaml": housePreset})
	t.Setenv(DefaultPresetEnv, base+"/acme/house.yaml")
	dir := t.TempDir()
	if code, out, errOut := run(t, "-C", dir, "init"); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if got := asked(); len(got) != 1 || got[0] != "/acme/house.yaml" {
		t.Fatalf("init read %v, want only the preset of %s", got, DefaultPresetEnv)
	}
	if got := descriptorOf(t, dir); !strings.Contains(got, "house: github.com/acme/house") {
		t.Fatalf("%s was not applied:\n%s", DefaultPresetEnv, got)
	}
}

func TestPresetFlagWinsOverTheDefaultPresetEnv(t *testing.T) {
	base, asked := defaultPresetServer(t, map[string]string{
		"/acme/house.yaml": housePreset, "/acme/flag.yaml": flagPreset,
	})
	t.Setenv(DefaultPresetEnv, base+"/acme/house.yaml")
	dir := t.TempDir()
	if code, out, errOut := run(t, "-C", dir, "init", "--preset", base+"/acme/flag.yaml"); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if got := asked(); len(got) != 1 || got[0] != "/acme/flag.yaml" {
		t.Fatalf("init read %v, want only the --preset", got)
	}
	if got := descriptorOf(t, dir); !strings.Contains(got, "flagged:") || strings.Contains(got, "house:") {
		t.Fatalf("--preset did not replace %s:\n%s", DefaultPresetEnv, got)
	}
}

func TestNoPresetWritesNoRegistry(t *testing.T) {
	_, asked := defaultPresetServer(t, nil)
	dir := t.TempDir()
	if code, out, errOut := run(t, "-C", dir, "init", "--no-preset"); code != ExitOK {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	if got := asked(); len(got) != 0 {
		t.Fatalf("--no-preset fetched %v", got)
	}
	if got := descriptorOf(t, dir); !strings.Contains(got, "registries: {}") {
		t.Fatalf("--no-preset declared a registry:\n%s", got)
	}
}

func TestInitNoPresetWithPresetIsExitTwo(t *testing.T) {
	dir := t.TempDir()
	code, _, errOut := run(t, "-C", dir, "init", "--no-preset", "--preset", "p")
	if code != ExitConfig || !strings.Contains(errOut, "--no-preset") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, DescriptorName)); err == nil {
		t.Fatal("init wrote a descriptor")
	}
}

func TestInitSourceIsGone(t *testing.T) {
	dir := t.TempDir()
	code, _, errOut := run(t, "-C", dir, "init", "--no-preset", "--source", "./reg")
	if code != ExitConfig || !strings.Contains(errOut, "--source") {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	t.Setenv("SOUK_DEFAULT_REGISTRY", "./env-registry")
	if code, _, errOut := run(t, "-C", dir, "init", "--no-preset"); code != ExitOK {
		t.Fatalf("exit = %d (%q)", code, errOut)
	}
	if got := descriptorOf(t, dir); strings.Contains(got, "env-registry") {
		t.Fatalf("SOUK_DEFAULT_REGISTRY still read:\n%s", got)
	}
}

// A fresh project declares no registry, so a preset name has nowhere to be
// looked up: init refuses it, from the flag as from the environment, before
// writing anything, and says to give a location.
func TestInitRefusesAPresetNameOnAFreshProject(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T) []string{
		"--preset": func(t *testing.T) []string { return []string{"--preset", "backend"} },
		DefaultPresetEnv: func(t *testing.T) []string {
			t.Setenv(DefaultPresetEnv, "backend")
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			code, _, errOut := run(t, append([]string{"-C", dir, "init"}, setup(t)...)...)
			if code != ExitConfig || !strings.Contains(errOut, `"backend"`) ||
				!strings.Contains(errOut, "<git-url>//<path>@<ref>") || !strings.Contains(errOut, "https://") {
				t.Fatalf("exit = %d (%q)", code, errOut)
			}
			absent(t, dir, DescriptorName)
		})
	}
}

// A preset that installs nothing leaves nothing to lock: init writes no
// souk.lock.
func TestInitThatInstallsNothingWritesNoLock(t *testing.T) {
	defaultPresetServer(t, map[string]string{
		"/sourcesense/souk/main/presets/default.yaml": defaultPresetFile(t),
	})
	dir := t.TempDir()
	if code, out, errOut := run(t, "-C", dir, "init"); code != ExitOK || strings.Contains(out, LockName) {
		t.Fatalf("exit = %d (%q %q)", code, out, errOut)
	}
	absent(t, dir, LockName)
}
