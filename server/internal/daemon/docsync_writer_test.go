package daemon

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func canonicalTestDoc(path, content string) projectorchestration.CanonicalDocument {
	sum := sha256.Sum256([]byte(content))
	return projectorchestration.CanonicalDocument{Path: path, Content: content, Digest: hex.EncodeToString(sum[:])}
}

func TestWriteCanonicalDocumentsAtomicallyWritesOwnedPaths(t *testing.T) {
	root := t.TempDir()
	conflicts, err := WriteCanonicalDocuments(root, []projectorchestration.CanonicalDocument{
		canonicalTestDoc(projectorchestration.CanonicalPRDPath, "# PRD\n"),
		canonicalTestDoc(projectorchestration.CanonicalContractPath, "{}\n"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("unexpected conflicts: %#v", conflicts)
	}
	for path, want := range map[string]string{"docs/PRD.md": "# PRD\n", ".multica/contract.lock.json": "{}\n"} {
		got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("%s = %q, want %q", path, got, want)
		}
	}
}

func TestWriteCanonicalDocumentsRejectsUnownedPathsBeforeWriting(t *testing.T) {
	root := t.TempDir()
	_, err := WriteCanonicalDocuments(root, []projectorchestration.CanonicalDocument{
		canonicalTestDoc(projectorchestration.CanonicalPRDPath, "do not write"), canonicalTestDoc("../../outside", "bad"),
	}, nil)
	if err == nil {
		t.Fatal("expected unsupported path to fail")
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "PRD.md")); !os.IsNotExist(err) {
		t.Fatal("writer partially applied invalid batch")
	}
}

func TestWriteCanonicalDocumentsRejectsSymlinkedDirectory(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "docs")); err != nil {
		t.Fatal(err)
	}
	_, err := WriteCanonicalDocuments(root, []projectorchestration.CanonicalDocument{canonicalTestDoc(projectorchestration.CanonicalPRDPath, "# unsafe")}, nil)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("error = %v, want symlink rejection", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "PRD.md")); !os.IsNotExist(err) {
		t.Fatal("writer escaped assigned root")
	}
}

func TestWriteCanonicalDocumentsPreservesUnsyncedUserEdits(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "docs", "PRD.md")
	if err := os.WriteFile(path, []byte("user edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	conflicts, err := WriteCanonicalDocuments(root, []projectorchestration.CanonicalDocument{canonicalTestDoc(projectorchestration.CanonicalPRDPath, "platform version\n")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || conflicts[0].Path != projectorchestration.CanonicalPRDPath {
		t.Fatalf("conflicts = %#v", conflicts)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "user edit\n" {
		t.Fatalf("user content overwritten: %q", content)
	}
}

func TestWriteCanonicalDocumentsThreeWayMergesDisjointPRDSections(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	base := "---\nmultica_project_id: project\nspec_revision: 1\nspec_digest: base\n---\n\n# Goal\n\nSummary.\n\n## Personas\n\n- Operators\n\n## Scope In\n\n- Search\n"
	local := strings.Replace(base, "- Operators", "- Operators\n- Reviewers", 1)
	platform := strings.Replace(base, "spec_revision: 1", "spec_revision: 2", 1)
	platform = strings.Replace(platform, "- Search", "- Search\n- Export", 1)
	path := filepath.Join(root, filepath.FromSlash(projectorchestration.CanonicalPRDPath))
	if err := os.WriteFile(path, []byte(local), 0o600); err != nil {
		t.Fatal(err)
	}
	baseDigest := digestText(base)
	conflicts, err := WriteCanonicalDocumentsWithBase(root, []projectorchestration.CanonicalDocument{canonicalTestDoc(projectorchestration.CanonicalPRDPath, platform)}, map[string]string{projectorchestration.CanonicalPRDPath: baseDigest}, map[string]string{projectorchestration.CanonicalPRDPath: base})
	if err != nil || len(conflicts) != 0 {
		t.Fatalf("merge conflicts=%#v err=%v", conflicts, err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"spec_revision: 2", "- Reviewers", "- Export"} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("merged file omitted %q:\n%s", want, got)
		}
	}
}

func TestWriteCanonicalDocumentsThreeWayMergesTaskNodesAndKeepsPlatformStatus(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	base := canonicalTasksFixture(t, "Review catalog", "before", false)
	local := canonicalTasksFixture(t, "Review searchable catalog", "before", false)
	platform := canonicalTasksFixture(t, "Review catalog", "platform updated", true)
	filename := filepath.Join(root, filepath.FromSlash(projectorchestration.CanonicalTasksPath))
	if err := os.WriteFile(filename, []byte(local), 0o600); err != nil {
		t.Fatal(err)
	}
	platformDoc := canonicalTestDoc(projectorchestration.CanonicalTasksPath, platform)
	conflicts, err := WriteCanonicalDocumentsWithBase(root, []projectorchestration.CanonicalDocument{platformDoc}, map[string]string{projectorchestration.CanonicalTasksPath: digestText(base)}, map[string]string{projectorchestration.CanonicalTasksPath: base})
	if err != nil || len(conflicts) != 0 {
		t.Fatalf("TASKS merge conflicts=%+v err=%v", conflicts, err)
	}
	got, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"title":"Review searchable catalog"`, `"description":"platform updated"`, "- [x] "} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("merged TASKS omitted %q:\n%s", want, got)
		}
	}
}

func TestAtomicCanonicalWriteDoesNotReplaceEditArrivingDuringPreparation(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, filepath.FromSlash(projectorchestration.CanonicalPRDPath))
	base := "previous approved content\n"
	if err := os.WriteFile(path, []byte(base), 0o600); err != nil {
		t.Fatal(err)
	}
	lateEdit := "user edit arriving while the daemon prepares its replacement\n"
	err := atomicWriteCanonicalDocBeforeReplace(root, projectorchestration.CanonicalPRDPath, []byte("new approved content\n"), digestText(base), true, func() {
		if writeErr := os.WriteFile(path, []byte(lateEdit), 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
	})
	if err == nil {
		t.Fatal("writer did not detect edit arriving during preparation")
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil || string(got) != lateEdit {
		t.Fatalf("concurrent user edit was replaced: got=%q err=%v", got, readErr)
	}
}

func TestWriteCanonicalDocumentsKeepsSameSectionConflictUntouched(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	base := "---\nmultica_project_id: project\nspec_revision: 1\nspec_digest: base\n---\n\n# Goal\n\nSummary.\n\n## Scope In\n\n- Search\n"
	local := strings.Replace(base, "- Search", "- Search and export", 1)
	platform := strings.Replace(base, "spec_revision: 1", "spec_revision: 2", 1)
	platform = strings.Replace(platform, "- Search", "- Search and audit", 1)
	path := filepath.Join(root, filepath.FromSlash(projectorchestration.CanonicalPRDPath))
	if err := os.WriteFile(path, []byte(local), 0o600); err != nil {
		t.Fatal(err)
	}
	conflicts, err := WriteCanonicalDocumentsWithBase(root, []projectorchestration.CanonicalDocument{canonicalTestDoc(projectorchestration.CanonicalPRDPath, platform)}, map[string]string{projectorchestration.CanonicalPRDPath: digestText(base)}, map[string]string{projectorchestration.CanonicalPRDPath: base})
	if err != nil || len(conflicts) != 1 {
		t.Fatalf("same-section conflicts=%#v err=%v", conflicts, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != local {
		t.Fatalf("conflicting local content changed: %q err=%v", got, err)
	}
}

func TestWriteCanonicalDocumentsConflictLeavesWholeBatchUntouched(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	userPRD := filepath.Join(root, "docs", "PRD.md")
	if err := os.WriteFile(userPRD, []byte("user edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	conflicts, err := WriteCanonicalDocuments(root, []projectorchestration.CanonicalDocument{
		canonicalTestDoc(projectorchestration.CanonicalArchitecturePath, "# architecture\n"),
		canonicalTestDoc(projectorchestration.CanonicalPRDPath, "platform version\n"),
	}, nil)
	if err != nil || len(conflicts) != 1 {
		t.Fatalf("conflicts=%#v err=%v", conflicts, err)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "ARCHITECTURE.md")); !os.IsNotExist(err) {
		t.Fatal("non-conflicting path was written despite batch conflict")
	}
	content, err := os.ReadFile(userPRD)
	if err != nil || string(content) != "user edit\n" {
		t.Fatalf("user PRD changed: %q err=%v", content, err)
	}
}

func TestWriteCanonicalDocumentsAcceptsRetryOfAlreadyWrittenTarget(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "docs", "PRD.md")
	if err := os.WriteFile(path, []byte("target\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	conflicts, err := WriteCanonicalDocuments(root, []projectorchestration.CanonicalDocument{canonicalTestDoc(projectorchestration.CanonicalPRDPath, "target\n")}, nil)
	if err != nil || len(conflicts) != 0 {
		t.Fatalf("retry conflicts=%#v err=%v", conflicts, err)
	}
}
