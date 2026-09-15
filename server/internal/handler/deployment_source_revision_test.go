package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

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
