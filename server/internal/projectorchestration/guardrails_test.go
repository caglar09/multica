package projectorchestration

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyWorktreeGuardrails(t *testing.T) {
	tests := []struct {
		name      string
		files     []string
		allowed   []string
		forbidden []string
		wantErr   bool
	}{
		{name: "nested allowed path", files: []string{"apps/web/page.tsx", "apps/web/components/card.tsx"}, allowed: []string{"apps/web/**"}},
		{name: "double star matches zero directories", files: []string{"README.md"}, allowed: []string{"**/*.md"}},
		{name: "outside allowed path", files: []string{"server/internal/handler.go"}, allowed: []string{"apps/web/**"}, wantErr: true},
		{name: "forbidden match wins", files: []string{"apps/web/secret.ts"}, allowed: []string{"apps/web/**"}, forbidden: []string{"**/secret.ts"}, wantErr: true},
		{name: "protected PRD", files: []string{"docs/PRD.md"}, allowed: []string{"docs/**"}, wantErr: true},
		{name: "protected lock", files: []string{".multica/contract.lock.json"}, allowed: []string{".multica/**"}, wantErr: true},
		{name: "traversal", files: []string{"apps/web/../../secrets"}, allowed: []string{"apps/web/**"}, wantErr: true},
		{name: "absolute path", files: []string{"/tmp/source.go"}, allowed: []string{"**"}, wantErr: true},
		{name: "missing authority fails closed", files: []string{"apps/web/page.tsx"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := VerifyWorktreeGuardrails(tt.files, tt.allowed, tt.forbidden)
			if (err != nil) != tt.wantErr {
				t.Fatalf("VerifyWorktreeGuardrails() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && !errors.Is(err, ErrWorktreeGuardrailViolation) {
				t.Fatalf("VerifyWorktreeGuardrails() error = %v, want guardrail sentinel", err)
			}
		})
	}
}

func TestVerifyRecordedWorktreeGuardrailsUsesCommitDiff(t *testing.T) {
	tests := []struct {
		name          string
		files         map[string]string
		allowed       []string
		forbiddenDeps []string
		wantErr       bool
	}{
		{name: "approved source change", files: map[string]string{"server/new.go": "package server\n"}, allowed: []string{"server/**"}},
		{name: "out of scope source change", files: map[string]string{"apps/web/page.tsx": "export {}\n"}, allowed: []string{"server/**"}, wantErr: true},
		{name: "adds skipped test", files: map[string]string{"server/project_test.go": "package server\nfunc TestOne(t *testing.T) { t.Skip(\"later\") }\n"}, allowed: []string{"server/**"}, wantErr: true},
		{name: "adds skipped pytest", files: map[string]string{"server/test_project.py": "import pytest\n@pytest.mark.skip(reason=\"later\")\ndef test_one(): pass\n"}, allowed: []string{"**/*"}, wantErr: true},
		{name: "adds ignored Rust test", files: map[string]string{"server/search_tests.rs": "#[ignore]\n#[test]\nfn test_one() {}\n"}, allowed: []string{"**/*"}, wantErr: true},
		{name: "adds forbidden dependency", files: map[string]string{"package.json": "{\n  \"dependencies\": {\n    \"blocked-lib\": \"^1.0.0\"\n  }\n}\n"}, allowed: []string{"**/*"}, forbiddenDeps: []string{"blocked-lib"}, wantErr: true},
		{name: "single-line go require", files: map[string]string{"go.mod": "module example.test/app\ngo 1.24\nrequire example.test/blocked v1.0.0\n"}, allowed: []string{"**/*"}, forbiddenDeps: []string{"example.test/blocked"}, wantErr: true},
		{name: "go require block", files: map[string]string{"go.mod": "module example.test/app\ngo 1.24\nrequire (\n\texample.test/blocked v1.0.0\n)\n"}, allowed: []string{"**/*"}, forbiddenDeps: []string{"example.test/blocked"}, wantErr: true},
		{name: "PEP 621 dependency array", files: map[string]string{"pyproject.toml": "[project]\ndependencies = [\n  \"blocked_lib>=1.0\",\n]\n"}, allowed: []string{"**/*"}, forbiddenDeps: []string{"blocked-lib"}, wantErr: true},
		{name: "Cargo dependency table", files: map[string]string{"Cargo.toml": "[dependencies]\nblocked-lib = \"1.0\"\n"}, allowed: []string{"**/*"}, forbiddenDeps: []string{"blocked-lib"}, wantErr: true},
		{name: "unsupported Python manifest fails closed", files: map[string]string{"requirements.txt": "blocked-lib==1.0\n"}, allowed: []string{"**/*"}, forbiddenDeps: []string{"blocked-lib"}, wantErr: true},
		{name: "malformed changed manifest fails closed", files: map[string]string{"package.json": "{ broken"}, allowed: []string{"**/*"}, forbiddenDeps: []string{"blocked-lib"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commit := guardrailTestCommit(t, tt.files)
			err := VerifyRecordedWorktreeGuardrails(context.Background(), commit, tt.allowed, nil, tt.forbiddenDeps)
			if (err != nil) != tt.wantErr {
				t.Fatalf("VerifyRecordedWorktreeGuardrails() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}

	t.Run("rejects daemon metadata that disagrees with commit", func(t *testing.T) {
		commit := guardrailTestCommit(t, map[string]string{"server/new.go": "package server\n"})
		commit.ChangedFiles = []string{"server/other.go"}
		if err := VerifyRecordedWorktreeGuardrails(context.Background(), commit, []string{"server/**"}, nil, nil); !errors.Is(err, ErrWorktreeGuardrailViolation) {
			t.Fatalf("VerifyRecordedWorktreeGuardrails() error = %v, want changed-file mismatch", err)
		}
	})

	t.Run("rejects deletion of an existing test file", func(t *testing.T) {
		commit := guardrailTestCommitWithDeleted(t, nil, []string{"server/existing_test.go"})
		if err := VerifyRecordedWorktreeGuardrails(context.Background(), commit, []string{"server/**"}, nil, nil); !errors.Is(err, ErrWorktreeGuardrailViolation) {
			t.Fatalf("VerifyRecordedWorktreeGuardrails() error = %v, want deleted-test failure", err)
		}
	})
}

func TestVerifyCommittedDiffGuardrailsUsesDaemonRepositoryObjects(t *testing.T) {
	commit := guardrailTestCommit(t, map[string]string{"server/new.go": "package server\n"})
	if err := VerifyCommittedDiffGuardrails(context.Background(), commit.RepoPath, commit.BaseSHA, commit.CommitSHA, commit.ChangedFiles, []string{"server/**"}, nil, nil); err != nil {
		t.Fatalf("VerifyCommittedDiffGuardrails() = %v", err)
	}
	if err := VerifyCommittedDiffGuardrails(context.Background(), commit.RepoPath, commit.BaseSHA, commit.CommitSHA, []string{"server/other.go"}, []string{"server/**"}, nil, nil); !errors.Is(err, ErrWorktreeGuardrailViolation) {
		t.Fatalf("VerifyCommittedDiffGuardrails() error = %v, want metadata mismatch", err)
	}
	if err := VerifyCommittedDiffGuardrails(context.Background(), commit.RepoPath, commit.BaseSHA, commit.CommitSHA, commit.ChangedFiles, []string{"apps/**"}, nil, nil); !errors.Is(err, ErrWorktreeGuardrailViolation) {
		t.Fatalf("VerifyCommittedDiffGuardrails() error = %v, want path violation", err)
	}
}

func TestVerifyCommittedDiffGuardrailsEnforcesNonGoalsAndQATestOwnership(t *testing.T) {
	t.Run("blocks an exact non-goal added to the commit", func(t *testing.T) {
		commit := guardrailTestCommit(t, map[string]string{"server/billing.go": "package server\n// Do not implement invoice settlement\n"})
		boundary := ProjectWriteBoundary{AllowedWriteGlobs: []string{"server/**"}, NonGoals: []string{"Do not implement invoice settlement"}, ActorRole: "backend_engineer"}
		if _, err := VerifyCommittedDiffAgainstBoundary(context.Background(), commit.RepoPath, commit.BaseSHA, commit.CommitSHA, commit.ChangedFiles, boundary); !errors.Is(err, ErrWorktreeGuardrailViolation) {
			t.Fatalf("VerifyCommittedDiffAgainstBoundary() error = %v, want non-goal violation", err)
		}
	})

	t.Run("blocks a developer from changing a QA-authored test", func(t *testing.T) {
		commit := guardrailTestCommit(t, map[string]string{"server/quality_test.go": "package server\nfunc TestOne() {}\n"})
		boundary := ProjectWriteBoundary{AllowedWriteGlobs: []string{"server/**"}, ActorRole: "backend_engineer", QAOwnedTestFiles: []string{"server/quality_test.go"}}
		if _, err := VerifyCommittedDiffAgainstBoundary(context.Background(), commit.RepoPath, commit.BaseSHA, commit.CommitSHA, commit.ChangedFiles, boundary); !errors.Is(err, ErrWorktreeGuardrailViolation) {
			t.Fatalf("VerifyCommittedDiffAgainstBoundary() error = %v, want QA ownership violation", err)
		}
	})

	t.Run("allows the QA role to update its test", func(t *testing.T) {
		commit := guardrailTestCommit(t, map[string]string{"server/quality_test.go": "package server\nfunc TestOne() {}\n"})
		boundary := ProjectWriteBoundary{AllowedWriteGlobs: []string{"server/**"}, ActorRole: "qa_engineer", QAOwnedTestFiles: []string{"server/quality_test.go"}}
		if _, err := VerifyCommittedDiffAgainstBoundary(context.Background(), commit.RepoPath, commit.BaseSHA, commit.CommitSHA, commit.ChangedFiles, boundary); err != nil {
			t.Fatalf("VerifyCommittedDiffAgainstBoundary() error = %v", err)
		}
	})
}

func guardrailTestCommit(t *testing.T, changes map[string]string) TaskCommit {
	return guardrailTestCommitWithDeleted(t, changes, nil)
}

func guardrailTestCommitWithDeleted(t *testing.T, changes map[string]string, deletes []string) TaskCommit {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	worktree := filepath.Join(root, "worktree")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	guardrailGitTestCommand(t, "", "init", repo)
	guardrailGitTestCommand(t, repo, "config", "user.name", "Guardrail Test")
	guardrailGitTestCommand(t, repo, "config", "user.email", "guardrail@example.invalid")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	existingTest := filepath.Join(repo, "server", "existing_test.go")
	if err := os.MkdirAll(filepath.Dir(existingTest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existingTest, []byte("package server\nfunc TestExisting(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	guardrailGitTestCommand(t, repo, "add", "README.md", "server/existing_test.go")
	guardrailGitTestCommand(t, repo, "commit", "-m", "base")
	base := guardrailGitTestCommand(t, repo, "rev-parse", "HEAD")
	guardrailGitTestCommand(t, repo, "worktree", "add", "--detach", worktree, base)
	for file, content := range changes {
		full := filepath.Join(worktree, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		guardrailGitTestCommand(t, worktree, "add", "--", file)
	}
	for _, file := range deletes {
		if err := os.Remove(filepath.Join(worktree, filepath.FromSlash(file))); err != nil {
			t.Fatal(err)
		}
		guardrailGitTestCommand(t, worktree, "add", "--", file)
	}
	guardrailGitTestCommand(t, worktree, "commit", "-m", "change")
	commitSHA := guardrailGitTestCommand(t, worktree, "rev-parse", "HEAD")
	files := make([]string, 0, len(changes)+len(deletes))
	for file := range changes {
		files = append(files, file)
	}
	files = append(files, deletes...)
	return TaskCommit{BaseSHA: base, CommitSHA: commitSHA, Worktree: worktree, RepoPath: repo, ChangedFiles: files}
}

func guardrailGitTestCommand(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	if dir != "" {
		command.Dir = dir
	}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}
