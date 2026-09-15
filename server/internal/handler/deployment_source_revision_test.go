package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runTestGit(t *testing.T, repoPath string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repoPath}, args...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return string(output)
}

func TestResolveLocalGitHubSourceRevisionUsesMatchingOrigin(t *testing.T) {
	repoPath := t.TempDir()
	runTestGit(t, repoPath, "init", "-b", "main")
	runTestGit(t, repoPath, "config", "user.email", "test@example.com")
	runTestGit(t, repoPath, "config", "user.name", "Test User")
	if err := os.WriteFile(filepath.Join(repoPath, "README.md"), []byte("clock-time\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repoPath, "add", "README.md")
	runTestGit(t, repoPath, "commit", "-m", "fix: deploy clock-time")
	runTestGit(t, repoPath, "remote", "add", "origin", "git@github.com:caglar09/clock-time.git")

	wantSHA := runTestGit(t, repoPath, "rev-parse", "HEAD")
	revision, err := resolveLocalGitHubSourceRevision(
		context.Background(), repoPath, "caglar09", "clock-time", "main",
	)
	if err != nil {
		t.Fatalf("resolve local source revision: %v", err)
	}
	if revision.Repository != "caglar09/clock-time" || revision.GitRef != "main" {
		t.Fatalf("revision identity = %+v", revision)
	}
	if revision.CommitSHA != strings.TrimSpace(wantSHA) {
		t.Fatalf("commit SHA = %q, want %q", revision.CommitSHA, strings.TrimSpace(wantSHA))
	}
	if revision.CommitMessage != "fix: deploy clock-time" {
		t.Fatalf("commit message = %q", revision.CommitMessage)
	}
}

func TestFetchGitHubSourceRevisionResolvesSelectedBranchHead(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/caglar09/clock-time/commits/main" {
			http.Error(w, "unexpected path", http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "" {
			http.Error(w, "unexpected authorization", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sha":"c82e4ff816e642c2907b6953e19cb9","commit":{"message":"fix: deploy clock-time"}}`))
	}))
	defer server.Close()

	previousBase := githubAPIBase
	githubAPIBase = server.URL
	t.Cleanup(func() { githubAPIBase = previousBase })

	revision, err := fetchGitHubSourceRevision(
		context.Background(),
		server.Client(),
		"",
		"caglar09",
		"clock-time",
		"main",
	)
	if err != nil {
		t.Fatalf("fetch source revision: %v", err)
	}
	if revision.Repository != "caglar09/clock-time" || revision.GitRef != "main" || revision.CommitSHA != "c82e4ff816e642c2907b6953e19cb9" {
		t.Fatalf("revision = %+v", revision)
	}
	if revision.CommitMessage != "fix: deploy clock-time" {
		t.Fatalf("commit message = %q", revision.CommitMessage)
	}
}
