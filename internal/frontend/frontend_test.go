package frontend

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallPreservesHookAndIsIdempotent(t *testing.T) {
	root := t.TempDir()
	header := filepath.Join(root, "templates", "custom", "header.tmpl")
	if err := os.MkdirAll(filepath.Dir(header), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(header, []byte("existing customization\n"), 0640); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Install(root); err != nil {
			t.Fatal(err)
		}
	}
	body, err := os.ReadFile(header)
	if err != nil || !strings.HasPrefix(string(body), "existing customization\n") || strings.Count(string(body), begin) != 1 {
		t.Fatalf("hook not preserved: %s %v", body, err)
	}
	if info, err := os.Stat(header); err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("hook permissions changed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "public", "assets", "gitea-plus", "extension.js")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(header, []byte(legacyHook), 0640); err != nil {
		t.Fatal(err)
	}
	if err := Install(root); err != nil {
		t.Fatalf("legacy managed hook was not upgraded: %v", err)
	}
	body, err = os.ReadFile(header)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "extension.js?v=") {
		t.Fatal("asset URLs were not versioned")
	}
	if err := os.WriteFile(header, []byte(begin+"\ncustom conflict\n"+end), 0640); err != nil {
		t.Fatal(err)
	}
	if err := Install(root); err == nil {
		t.Fatal("conflicting user-edited block was overwritten")
	}
}

func TestManagedDirRejectsUnmarkedDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "public", "assets", "gitea-plus")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := ManagedDir(root); err == nil {
		t.Fatal("accepted directory without marker")
	}
}
