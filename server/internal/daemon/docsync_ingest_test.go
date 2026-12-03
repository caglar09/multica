package daemon

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadProjectDocCandidate(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "docs", "PRD.md")
	if err := os.WriteFile(path, []byte("draft"), 0o600); err != nil {
		t.Fatal(err)
	}
	content, digest, exists, err := readProjectDocCandidate(root, "docs/PRD.md")
	if err != nil || !exists || string(content) != "draft" || len(digest) != 64 {
		t.Fatalf("unexpected candidate content=%q digest=%q exists=%v err=%v", content, digest, exists, err)
	}
	if _, _, _, err := readProjectDocCandidate(root, "../../etc/passwd"); err == nil {
		t.Fatal("noncanonical path accepted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := readProjectDocCandidate(root, "docs/PRD.md"); err == nil {
		t.Fatal("symlink target accepted")
	}
}
