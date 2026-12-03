package projectorchestration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/util"
)

const qualityGateServerTestSecret = "local-quality-gate-test-secret-32-bytes"

func TestQualityGateWebhookServerAuthAndRepositoryRoot(t *testing.T) {
	repo, commit := qualityGateServerRepo(t)
	var calls int
	handler := qualityGateServerHandler(t, repo, qualityGateRunnerFunc(func(ctx context.Context, request QualityGateRequest) (QualityGateResult, error) {
		calls++
		return qualityGateServerResult(t, ctx, request), nil
	}))

	for _, test := range []struct {
		name       string
		authority  string
		repoPath   string
		wantStatus int
		wantCalls  int
	}{
		{name: "unauthorized", repoPath: repo, wantStatus: http.StatusUnauthorized},
		{name: "outside repository root", authority: "Bearer " + qualityGateServerTestSecret, repoPath: t.TempDir(), wantStatus: http.StatusForbidden},
		{name: "allowed repository", authority: "Bearer " + qualityGateServerTestSecret, repoPath: repo, wantStatus: http.StatusOK, wantCalls: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload := qualityGateServerPayload(repo, test.repoPath, commit)
			body, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/quality-gate", bytes.NewReader(body))
			if test.authority != "" {
				req.Header.Set("Authorization", test.authority)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, test.wantStatus, response.Body.String())
			}
			if calls != test.wantCalls {
				t.Fatalf("runner calls = %d, want %d", calls, test.wantCalls)
			}
			if test.wantStatus == http.StatusOK {
				var result QualityGateResult
				if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				request := payload.qualityRequestForTest(t)
				if result.WorktreePath != request.WorktreePath || result.RepoPath != request.RepoPath || result.CommitSHA != request.CommitSHA {
					t.Fatalf("response lost original task evidence paths or commit: %+v", result)
				}
				if err := validateWebhookQualityGateResult(qualityGateServerTestSecret, request, &result); err != nil {
					t.Fatalf("server response did not satisfy webhook contract: %v", err)
				}
				if result.Evidence["remote_attestation_verified"] != true {
					t.Fatal("response HMAC was not verified")
				}
				if err := ValidateQualityGatePass(request, result); err != nil {
					t.Fatalf("signed exact-commit result was not accepted without the expired task worktree: %v", err)
				}
			}
		})
	}
}

func TestQualityCommandFromWebhookEvidenceAllowsOnlyPinnedCommands(t *testing.T) {
	request := QualityGateRequest{GateType: "unit_test"}
	for _, test := range []struct {
		command string
		image   string
		want    bool
	}{
		{command: "go test -v ./...", image: qualityGoImage, want: true},
		{command: "go -C services/api test -v ./...", image: qualityGoImage, want: true},
		{command: "go -C ../outside test -v ./...", image: qualityGoImage},
		{command: "sh -c touch /tmp/pwned", image: qualityGoImage},
		{command: "corepack pnpm test", image: qualityNodeImage, want: true},
		{command: "corepack pnpm --dir web test", image: qualityNodeImage, want: true},
	} {
		result := QualityGateResult{ExecutedCommand: test.command, Evidence: map[string]any{"container_image": test.image}}
		_, err := qualityCommandFromResult(request, result)
		if (err == nil) != test.want {
			t.Errorf("command %q accepted=%v, want %v (error %v)", test.command, err == nil, test.want, err)
		}
	}
}

func TestQualityGateWebhookRejectsGitMetadataOutsideRepositoryRoot(t *testing.T) {
	repo, commit := qualityGateServerRepo(t)
	allowedRoot := t.TempDir()
	linkedWorktree := filepath.Join(allowedRoot, "linked-worktree")
	gitTestCommand(t, repo, "worktree", "add", "--detach", linkedWorktree, commit)
	calls := 0
	handler := qualityGateServerHandler(t, allowedRoot, qualityGateRunnerFunc(func(context.Context, QualityGateRequest) (QualityGateResult, error) {
		calls++
		return QualityGateResult{}, nil
	}))
	payload := qualityGateServerPayload(repo, linkedWorktree, commit)
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/quality-gate", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+qualityGateServerTestSecret)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusUnprocessableEntity || calls != 0 {
		t.Fatalf("status=%d runner_calls=%d; want external git metadata rejected before execution", response.Code, calls)
	}
}

func TestQualityGateWebhookRejectsSymlinkedObjectStoreEntry(t *testing.T) {
	repo, commit := qualityGateServerRepo(t)
	outside := t.TempDir()
	link := filepath.Join(repo, ".git", "objects", "external")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	calls := 0
	handler := qualityGateServerHandler(t, repo, qualityGateRunnerFunc(func(context.Context, QualityGateRequest) (QualityGateResult, error) {
		calls++
		return QualityGateResult{}, nil
	}))
	payload := qualityGateServerPayload(repo, repo, commit)
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/quality-gate", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+qualityGateServerTestSecret)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusUnprocessableEntity || calls != 0 {
		t.Fatalf("symlinked object store status/calls = %d/%d, want %d/0: %s", response.Code, calls, http.StatusUnprocessableEntity, response.Body.String())
	}
}

func TestWebhookReleaseBuilderRequiresExactSignedContract(t *testing.T) {
	contract := &ReleaseContract{Version: 1, Builder: "go_binary", Outputs: []string{"bin/app"}, Package: "./cmd/app"}
	repo, commit := qualityGateServerRepo(t)
	payload := qualityGateServerPayload(repo, repo, commit)
	payload.GateType = "build_verification"
	payload.ReleaseContract = contract
	request := payload.qualityRequestForTest(t)
	command, err := releaseBuilderCommand(*contract)
	if err != nil {
		t.Fatal(err)
	}
	result := QualityGateResult{
		ExecutedCommand: command.display,
		ExitCode:        intPointer(0),
		Evidence:        map[string]any{"container_image": command.image, "release_builder": "go_binary", "release_outputs": []any{"bin/app"}},
	}
	if _, err := qualityCommandFromResult(request, result); err != nil {
		t.Fatalf("exact release command was rejected: %v", err)
	}
	if err := validateWebhookReleaseEvidence(request, &result); err != nil {
		t.Fatalf("exact release evidence was rejected: %v", err)
	}
	result.Evidence["container_image_id"] = "sha256:" + strings.Repeat("a", 64)
	result.Evidence["source_snapshot_digest"] = strings.Repeat("b", 64)
	result.Evidence["source_snapshot"] = "git_archive_of_recorded_commit"
	result.Evidence["network_disabled"] = true
	result.Evidence["host_environment_inherited"] = false
	result.Evidence["task_worktree_mounted"] = false
	result.Evidence["resource_limits"] = map[string]string{"memory": qualityOCIMemoryLimit, "cpus": qualityOCICPUQuota, "pids": qualityOCIPIDLimit, "tmpfs": qualityOCITmpLimit}
	attested, err := qualityGateAttestationPayloadFor(request, command, result)
	if err != nil {
		t.Fatalf("release contract attestation payload failed: %v", err)
	}
	changedContract := *contract
	changedContract.Package = "./cmd/other"
	changedRequest := request
	changedRequest.ReleaseContract = &changedContract
	changedAttested, err := qualityGateAttestationPayloadFor(changedRequest, command, result)
	if err != nil {
		t.Fatalf("changed release contract attestation payload failed: %v", err)
	}
	if bytes.Equal(attested, changedAttested) {
		t.Fatal("attestation payload did not bind the release contract")
	}

	tampered := result
	tampered.Evidence = map[string]any{"container_image": command.image, "release_builder": "go_binary", "release_outputs": []any{"bin/other"}}
	if err := validateWebhookReleaseEvidence(request, &tampered); err == nil {
		t.Fatal("release evidence with an output outside the signed contract was accepted")
	}
	tampered = result
	tampered.ExecutedCommand = "go build -trimpath -buildvcs=false -o bin/other ./cmd/app"
	if _, err := qualityCommandFromResult(request, tampered); err == nil {
		t.Fatal("release builder command with a different output was accepted")
	}

	wirePayload := qualityGateWebhookPayload{ReleaseContract: contract}
	encoded, err := json.Marshal(wirePayload)
	if err != nil {
		t.Fatal(err)
	}
	var decoded qualityGateWebhookPayload
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.ReleaseContract == nil || decoded.ReleaseContract.Package != contract.Package || decoded.ReleaseContract.Outputs[0] != contract.Outputs[0] {
		t.Fatal("webhook request did not preserve the release contract")
	}
}

func TestWebhookQualityAdapterSendsReleaseContract(t *testing.T) {
	repo, commit := qualityGateServerRepo(t)
	payload := qualityGateServerPayload(repo, repo, commit)
	contract := &ReleaseContract{Version: 1, Builder: "go_binary", Outputs: []string{"bin/app"}, Package: "./cmd/app"}
	payload.ReleaseContract = contract
	request := payload.qualityRequestForTest(t)
	var received qualityGateWebhookPayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("decode quality request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	adapter := newWebhookAdapters(WebhookAdapterConfig{QualityURL: server.URL, BearerToken: qualityGateServerTestSecret})
	_, _ = adapter.Run(context.Background(), request)
	if received.ReleaseContract == nil || received.ReleaseContract.Builder != contract.Builder ||
		received.ReleaseContract.Package != contract.Package || len(received.ReleaseContract.Outputs) != 1 ||
		received.ReleaseContract.Outputs[0] != contract.Outputs[0] {
		t.Fatalf("outbound webhook request lost its release contract: %+v", received.ReleaseContract)
	}
}

type qualityGateRunnerFunc func(context.Context, QualityGateRequest) (QualityGateResult, error)

func (f qualityGateRunnerFunc) Run(ctx context.Context, request QualityGateRequest) (QualityGateResult, error) {
	return f(ctx, request)
}

func qualityGateServerHandler(t *testing.T, repo string, runner QualityGateRunner) http.Handler {
	t.Helper()
	handler, err := NewQualityGateWebhookHandler(QualityGateWebhookServerConfig{
		BearerToken: qualityGateServerTestSecret, RepositoryRoot: repo,
		ScratchRoot: os.TempDir(), Runner: runner,
	})
	if err != nil {
		t.Fatal(err)
	}
	return handler
}

func qualityGateServerRepo(t *testing.T) (string, string) {
	t.Helper()
	repo := t.TempDir()
	gitTestCommand(t, repo, "init")
	gitTestCommand(t, repo, "config", "user.name", "Quality Gate Test")
	gitTestCommand(t, repo, "config", "user.email", "quality-gate@example.invalid")
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module quality.test\n\ngo 1.26.9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTestCommand(t, repo, "add", "go.mod")
	gitTestCommand(t, repo, "commit", "-m", "quality gate fixture")
	return repo, strings.TrimSpace(gitTestCommand(t, repo, "rev-parse", "HEAD"))
}

func qualityGateServerPayload(repo, requestedRepo, commit string) qualityGateWebhookPayload {
	return qualityGateWebhookPayload{
		Action: "quality_gate", WorkspaceID: "00000000-0000-0000-0000-000000000001",
		ProjectID: "00000000-0000-0000-0000-000000000002", PlanID: "00000000-0000-0000-0000-000000000003",
		NodeID: "00000000-0000-0000-0000-000000000004", IssueID: "00000000-0000-0000-0000-000000000005",
		TaskID: "00000000-0000-0000-0000-000000000006", GateType: "unit_test",
		WorktreePath: filepath.Join(repo, "missing-task-worktree"), RepoPath: requestedRepo,
		CommitSHA: commit, ExpectedRunnerType: "webhook_oci",
	}
}

func (p qualityGateWebhookPayload) qualityRequestForTest(t *testing.T) QualityGateRequest {
	t.Helper()
	request, err := p.qualityRequest()
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func qualityGateServerResult(t *testing.T, ctx context.Context, request QualityGateRequest) QualityGateResult {
	t.Helper()
	if _, _, err := validateQualityWorktree(ctx, request.WorktreePath, request.RepoPath, request.CommitSHA); err != nil {
		t.Fatal(err)
	}
	command, err := detectDaemonQualityCommand(request.WorktreePath, request.GateType, request.CommitSHA)
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	return QualityGateResult{
		Passed: true, RunnerType: "daemon_oci", TaskID: util.UUIDToString(request.TaskID), GateType: request.GateType,
		ExecutedCommand: command.display, ExitCode: &zero, WorktreePath: request.WorktreePath,
		RepoPath: request.RepoPath, CommitSHA: request.CommitSHA, DurationMs: 7,
		Evidence: map[string]any{
			"runner_type": "daemon_oci", "task_id": util.UUIDToString(request.TaskID), "gate_type": request.GateType,
			"executed_command": command.display, "exit_code": zero, "worktree_path": request.WorktreePath,
			"repo_path": request.RepoPath, "commit_sha": request.CommitSHA, "duration_ms": int64(7),
			"stdout": "", "stderr": "", "output_truncated": false, "test_count": 0, "failed_count": 0,
			"container_image": qualityGoImage, "container_image_id": "sha256:" + strings.Repeat("a", 64),
			"source_snapshot_digest": strings.Repeat("b", 64), "source_snapshot": "git_archive_of_recorded_commit",
			"network_disabled": true, "host_environment_inherited": false, "task_worktree_mounted": false,
			"resource_limits":   map[string]string{"memory": qualityOCIMemoryLimit, "cpus": qualityOCICPUQuota, "pids": qualityOCIPIDLimit, "tmpfs": qualityOCITmpLimit},
			"container_runtime": "docker",
		},
	}
}
