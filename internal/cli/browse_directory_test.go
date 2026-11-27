package cli

import (
	"strings"
	"testing"
)

// directoryProject has two registries, each publishing a directory: default's
// proposes tools and an acme that collides with the declared alias, acme's is
// malformed.
func directoryProject(t *testing.T) string {
	t.Helper()
	return localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  acme: ./acme-registry\n", map[string]string{
		"local-registry/skills/beta/SKILL.md": "---\nname: beta\ndescription: b\n---\nb\n",
		"local-registry/directory.yaml": "- alias: tools\n  source: https://example.com/tools.git\n  description: the team's tools\n" +
			"- alias: acme\n  source: https://example.com/acme-public.git\n  description: acme's public registry\n",
		"acme-registry/skills/gamma/SKILL.md": "---\nname: gamma\ndescription: g\n---\ng\n",
		"acme-registry/directory.yaml":        "- alias: [broken\n",
	})
}

const toRegistries = keyTab + keyTab + keyTab + keyTab + keyTab

// The registries tab lists the entries of every configured registry's
// directory; a malformed one is reported in the tab, and the browser opens.
func TestTheRegistriesTabListsEveryDirectory(t *testing.T) {
	view := browserOf(t, directoryProject(t), "registries").View()
	for _, want := range []string{"tools", "https://example.com/tools.git", "the team's tools",
		"https://example.com/acme-public.git", "acme-registry", "directory.yaml"} {
		if !strings.Contains(view, want) {
			t.Fatalf("the registries tab misses %q:\n%s", want, view)
		}
	}
	if !strings.Contains(view, "acme") || !strings.Contains(view, "malformed") {
		t.Fatalf("the malformed directory of acme is not reported:\n%s", view)
	}
}

// A directory entry missing its source, or carrying a ref, is malformed too.
func TestADirectoryEntryWithoutSourceOrWithARefIsMalformed(t *testing.T) {
	for _, body := range []string{"- alias: tools\n", "- alias: tools\n  source: https://x/y.git\n  ref: v1\n", "alias: tools\n"} {
		dir := localProject(t, localDefault, map[string]string{
			"local-registry/skills/beta/SKILL.md": "---\nname: beta\ndescription: b\n---\nb\n",
			"local-registry/directory.yaml":       body,
		})
		view := browserOf(t, dir, "registries").View()
		if !strings.Contains(view, "malformed") {
			t.Fatalf("%q is not reported malformed:\n%s", body, view)
		}
	}
}

// i on a directory entry declares the registry under its proposed alias, as
// `registry add` would, and q prints the command.
func TestTheBrowserAddsARegistryAsRegistryAddWould(t *testing.T) {
	// directory rows: tools, acme
	got := actInBrowser(t, directoryProject, toRegistries+"i"+keyQuit,
		"registry", "add", "tools", "https://example.com/tools.git")
	if !strings.Contains(got, "tools: https://example.com/tools.git") {
		t.Fatalf("tools was not declared:\n%s", got)
	}
}

// On an alias the project already declares, i opens the alias for editing:
// enter adds the registry under the edited one.
func TestOnACollisionTheAliasIsEditedBeforeAdding(t *testing.T) {
	got := actInBrowser(t, directoryProject, toRegistries+"j"+"i"+"\x7f\x7f\x7f\x7f"+"corp"+keyEnter+keyQuit,
		"registry", "add", "corp", "https://example.com/acme-public.git")
	if !strings.Contains(got, "corp: https://example.com/acme-public.git") || !strings.Contains(got, "acme: ./acme-registry") {
		t.Fatalf("corp was not declared beside acme:\n%s", got)
	}
}

// Editing refuses an alias still in use, and esc leaves the edit asking
// nothing; i again takes an asked registry back.
func TestTheAliasEditRefusesACollisionAndEscAsksNothing(t *testing.T) {
	b := browserOf(t, directoryProject(t), "registries")
	b.acting = true
	pressIn(b, "j", "i", "enter")
	if len(b.actions) != 0 || !strings.Contains(b.View(), "already declared") {
		t.Fatalf("a colliding alias was asked: %v\n%s", b.actions, b.View())
	}
	pressIn(b, "esc")
	if b.quit || len(b.actions) != 0 {
		t.Fatalf("esc in the edit quit or asked: quit=%v %v", b.quit, b.actions)
	}
	pressIn(b, "k", "i", "i")
	if len(b.actions) != 0 {
		t.Fatalf("i twice did not take it back: %v", b.actions)
	}
}

// A directory entry whose source is a declared registry's, spelled
// differently, is marked declared.
func TestADirectoryEntryMatchesADeclaredRegistryCanonically(t *testing.T) {
	dir := localProject(t, "version: 1\nregistries:\n  default: ./local-registry\n  acme: ./acme-registry\n", map[string]string{
		"local-registry/skills/beta/SKILL.md": "---\nname: beta\ndescription: b\n---\nb\n",
		"local-registry/directory.yaml":       "- alias: corp\n  source: ./acme-registry/\n  description: acme\n",
		"acme-registry/skills/gamma/SKILL.md": "---\nname: gamma\ndescription: g\n---\ng\n",
	})
	if view := browserOf(t, dir, "registries").View(); !strings.Contains(view, "declared as acme") {
		t.Fatalf("./acme-registry/ is not acme:\n%s", view)
	}
}
