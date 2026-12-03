package projectorchestration

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/multica-ai/multica/server/internal/util"
)

const maxQualityWebhookRequest = 1 << 20

type QualityGateWebhookServerConfig struct {
	BearerToken    string
	RepositoryRoot string
	ScratchRoot    string
	Runner         QualityGateRunner
}

type qualityGateWebhookPayload struct {
	Action             string           `json:"action"`
	WorkspaceID        string           `json:"workspace_id"`
	ProjectID          string           `json:"project_id"`
	PlanID             string           `json:"plan_id"`
	NodeID             string           `json:"node_id"`
	IssueID            string           `json:"issue_id"`
	TaskID             string           `json:"task_id"`
	GateType           string           `json:"gate_type"`
	WorktreePath       string           `json:"worktree_path"`
	RepoPath           string           `json:"repo_path"`
	CommitSHA          string           `json:"commit_sha"`
	ExpectedRunnerType string           `json:"expected_runner_type"`
	ReleaseContract    *ReleaseContract `json:"release_contract,omitempty"`
	Artifact           map[string]any   `json:"artifact"`
}

type qualityGateWebhookServer struct {
	secret         string
	repositoryRoot string
	scratchRoot    string
	runner         QualityGateRunner
}

func NewQualityGateWebhookHandler(cfg QualityGateWebhookServerConfig) (http.Handler, error) {
	if strings.TrimSpace(cfg.BearerToken) == "" {
		return nil, errors.New("quality webhook server requires a bearer token")
	}
	repositoryRoot, err := canonicalQualityRoot(cfg.RepositoryRoot)
	if err != nil {
		return nil, fmt.Errorf("configure repository root: %w", err)
	}
	scratchRoot, err := canonicalQualityRoot(cfg.ScratchRoot)
	if err != nil {
		return nil, fmt.Errorf("configure scratch root: %w", err)
	}
	if filepath.Clean(os.TempDir()) != filepath.Clean(cfg.ScratchRoot) {
		return nil, errors.New("TMPDIR must be the same host-shared path as the quality scratch root")
	}
	probe, err := os.CreateTemp(scratchRoot, ".quality-gate-write-check-*")
	if err != nil {
		return nil, fmt.Errorf("quality scratch root is not writable: %w", err)
	}
	if err := probe.Close(); err != nil {
		_ = os.Remove(probe.Name())
		return nil, fmt.Errorf("close quality scratch probe: %w", err)
	}
	if err := os.Remove(probe.Name()); err != nil {
		return nil, fmt.Errorf("remove quality scratch probe: %w", err)
	}
	if cfg.Runner == nil {
		cfg.Runner = NewDaemonQualityGateRunner()
	}
	server := &qualityGateWebhookServer{
		secret: cfg.BearerToken, repositoryRoot: repositoryRoot,
		scratchRoot: scratchRoot, runner: cfg.Runner,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /quality-gate", server.handleQualityGate)
	return mux, nil
}

func (s *qualityGateWebhookServer) handleQualityGate(w http.ResponseWriter, r *http.Request) {
	if !authorizedQualityWebhook(r.Header.Get("Authorization"), s.secret) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var payload qualityGateWebhookPayload
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxQualityWebhookRequest))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		http.Error(w, "invalid quality gate request", http.StatusBadRequest)
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(w, "invalid quality gate request", http.StatusBadRequest)
		return
	}
	request, err := payload.qualityRequest()
	if err != nil || payload.Action != "quality_gate" || payload.ExpectedRunnerType != "webhook_oci" {
		http.Error(w, "invalid quality gate identity", http.StatusBadRequest)
		return
	}
	repository, err := qualityPathWithinRoot(s.repositoryRoot, request.RepoPath)
	if err != nil {
		http.Error(w, "repository is outside the configured quality root", http.StatusForbidden)
		return
	}
	result, err := s.run(ctxOrBackground(r.Context()), request, repository)
	if err != nil {
		http.Error(w, "isolated quality gate could not verify the recorded commit", http.StatusUnprocessableEntity)
		return
	}
	result.WorktreePath = request.WorktreePath
	result.RepoPath = request.RepoPath
	result.RunnerType = "webhook_oci"
	result.Evidence["worktree_path"] = result.WorktreePath
	result.Evidence["repo_path"] = result.RepoPath
	result.Evidence["runner_type"] = result.RunnerType
	delete(result.Evidence, "container_runtime")
	result.ArtifactDigest = qualityResultDigest(result)
	result.Evidence["artifact_digest"] = result.ArtifactDigest
	command, err := qualityCommandFromResult(request, result)
	if err != nil {
		http.Error(w, "quality gate command is not allowed", http.StatusUnprocessableEntity)
		return
	}
	payloadBytes, err := qualityGateAttestationPayloadFor(request, command, result)
	if err != nil {
		http.Error(w, "quality gate evidence cannot be attested", http.StatusUnprocessableEntity)
		return
	}
	result.Attestation = signQualityGateAttestation(s.secret, payloadBytes)
	result.Evidence["attestation"] = result.Attestation
	if err := validateWebhookQualityGateResult(s.secret, request, &result); err != nil {
		http.Error(w, "quality gate evidence failed attestation validation", http.StatusUnprocessableEntity)
		return
	}
	delete(result.Evidence, "remote_attestation_verified")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func (s *qualityGateWebhookServer) run(ctx context.Context, request QualityGateRequest, repository string) (QualityGateResult, error) {
	commonDir, err := qualityGitOutput(ctx, repository, "rev-parse", "--git-common-dir")
	if err != nil {
		return QualityGateResult{}, errors.New("allowed repository path is not a Git repository")
	}
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(repository, commonDir)
	}
	commonDir, err = filepath.EvalSymlinks(commonDir)
	if err != nil {
		return QualityGateResult{}, errors.New("repository Git metadata could not be resolved")
	}
	if _, err := qualityPathWithinRoot(s.repositoryRoot, commonDir); err != nil {
		return QualityGateResult{}, errors.New("repository Git metadata is outside the configured quality root")
	}
	for _, entry := range []string{"config", "HEAD", "objects"} {
		info, err := os.Lstat(filepath.Join(commonDir, entry))
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return QualityGateResult{}, errors.New("repository Git metadata contains an unsafe link")
		}
	}
	objectsRoot := filepath.Join(commonDir, "objects")
	if err := filepath.WalkDir(objectsRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return errors.New("Git object store contains a symlink")
		}
		relative, err := filepath.Rel(commonDir, path)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return errors.New("Git object store escapes the repository metadata root")
		}
		return nil
	}); err != nil {
		return QualityGateResult{}, errors.New("repository Git object store contains unsafe links")
	}
	if _, err := os.Lstat(filepath.Join(commonDir, "objects", "info", "alternates")); err == nil {
		return QualityGateResult{}, errors.New("quality repository uses external Git object alternates")
	} else if !errors.Is(err, os.ErrNotExist) {
		return QualityGateResult{}, errors.New("repository Git alternates could not be inspected")
	}
	sourceRoot, err := os.MkdirTemp(s.scratchRoot, "multica-quality-source-")
	if err != nil {
		return QualityGateResult{}, err
	}
	defer os.RemoveAll(sourceRoot)
	repo := filepath.Join(sourceRoot, "repo")
	worktree := filepath.Join(sourceRoot, "worktree")
	if err := runQualityGit(ctx, "clone", "--no-hardlinks", "--no-checkout", "--template=", "--", repository, repo); err != nil {
		return QualityGateResult{}, fmt.Errorf("clone quality repository: %w", err)
	}
	if err := runQualityGit(ctx, "-C", repo, "cat-file", "-e", request.CommitSHA+"^{commit}"); err != nil {
		return QualityGateResult{}, errors.New("recorded task commit is unavailable in the allowed repository")
	}
	if err := runQualityGit(ctx, "-C", repo, "worktree", "add", "--detach", worktree, request.CommitSHA); err != nil {
		return QualityGateResult{}, fmt.Errorf("create exact-commit quality worktree: %w", err)
	}
	if _, err := qualityPathWithinRoot(s.scratchRoot, worktree); err != nil {
		return QualityGateResult{}, errors.New("temporary quality worktree escaped scratch root")
	}
	runRequest := request
	runRequest.WorktreePath = worktree
	runRequest.RepoPath = repo
	result, err := s.runner.Run(ctx, runRequest)
	if err != nil {
		return QualityGateResult{}, err
	}
	if result.RunnerType != "daemon_oci" || result.Evidence == nil || result.ExitCode == nil {
		return QualityGateResult{}, errors.New("quality runner omitted attributable evidence")
	}
	return result, nil
}

func runQualityGit(ctx context.Context, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = []string{
		"PATH=/usr/bin:/bin:/usr/local/bin", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=file",
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, boundedQualityString(string(output), 2048))
	}
	return nil
}

func (p qualityGateWebhookPayload) qualityRequest() (QualityGateRequest, error) {
	var request QualityGateRequest
	var err error
	if request.WorkspaceID, err = util.ParseUUID(p.WorkspaceID); err != nil {
		return request, err
	}
	if request.ProjectID, err = util.ParseUUID(p.ProjectID); err != nil {
		return request, err
	}
	if request.PlanID, err = util.ParseUUID(p.PlanID); err != nil {
		return request, err
	}
	if request.NodeID, err = util.ParseUUID(p.NodeID); err != nil {
		return request, err
	}
	if request.IssueID, err = util.ParseUUID(p.IssueID); err != nil {
		return request, err
	}
	if request.TaskID, err = util.ParseUUID(p.TaskID); err != nil {
		return request, err
	}
	request.GateType, request.WorktreePath, request.RepoPath = strings.TrimSpace(p.GateType), p.WorktreePath, p.RepoPath
	request.CommitSHA, request.Artifact, request.ReleaseContract = p.CommitSHA, p.Artifact, p.ReleaseContract
	if request.GateType == "" || !gitCommitSHA.MatchString(request.CommitSHA) || strings.TrimSpace(request.WorktreePath) == "" {
		return request, errors.New("quality gate type, worktree metadata, or commit SHA is invalid")
	}
	if request.ReleaseContract != nil {
		if err := validateReleaseContract(*request.ReleaseContract); err != nil {
			return request, err
		}
	}
	return request, nil
}

func authorizedQualityWebhook(value, secret string) bool {
	const prefix = "Bearer "
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	token := strings.TrimPrefix(value, prefix)
	return len(token) == len(secret) && subtle.ConstantTimeCompare([]byte(token), []byte(secret)) == 1
}

func canonicalQualityRoot(path string) (string, error) {
	if !filepath.IsAbs(strings.TrimSpace(path)) {
		return "", errors.New("configured path must be absolute")
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	if resolved == string(filepath.Separator) {
		return "", errors.New("filesystem root is too broad")
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("configured path must be a directory")
	}
	return resolved, nil
}

func qualityPathWithinRoot(root, path string) (string, error) {
	if !filepath.IsAbs(strings.TrimSpace(path)) {
		return "", errors.New("path must be absolute")
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(root, resolved)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", errors.New("path is outside the configured root")
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", errors.New("path must resolve to a directory")
	}
	return resolved, nil
}

func ctxOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}
