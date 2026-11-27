package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindRootWalksUp(t *testing.T) {
	base := t.TempDir()
	deep := filepath.Join(base, "a", "b", "c")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, DescriptorName), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := FindRoot(deep)
	if err != nil {
		t.Fatalf("FindRoot: %v", err)
	}
	if want, _ := filepath.EvalSymlinks(base); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestFindRootNotFound(t *testing.T) {
	base := t.TempDir()
	_, err := FindRoot(base)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), base) {
		t.Fatalf("message does not name the directory: %q", err)
	}
	if code := codeOf(err); code != ExitConfig {
		t.Fatalf("exit = %d, want %d", code, ExitConfig)
	}
}
