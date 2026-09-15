package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type deploymentSourceRevisionResponse struct {
	Repository    string `json:"repository"`
	GitRef        string `json:"git_ref"`
	CommitSHA     string `json:"commit_sha"`
	CommitMessage string `json:"commit_message,omitempty"`
}

type githubSourceRevision struct {
	Repository    string
	GitRef        string
	CommitSHA     string
	CommitMessage string
}

type githubSourceStatusError struct {
	status int
}

func (e githubSourceStatusError) Error() string {
	return fmt.Sprintf("github source API returned status %d", e.status)
}

func githubRepositoryParts(raw string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "git@github.com:") {
		raw = "https://github.com/" + strings.TrimPrefix(raw, "git@github.com:")
	} else if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(parsed.Hostname(), "github.com") {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) != 2 {
		return "", "", false
	}
	owner := strings.TrimSpace(parts[0])
	repo := strings.TrimSuffix(strings.TrimSpace(parts[1]), ".git")
	if owner == "" || repo == "" {
		return "", "", false
	}
	return owner, repo, true
}

func githubSourceRef(ref string) string {
	ref = strings.TrimSpace(ref)
	ref = strings.TrimPrefix(ref, "refs/heads/")
	return strings.TrimPrefix(ref, "refs/tags/")
}

func fetchGitHubSourceRevision(
	ctx context.Context,
	client *http.Client,
	token, owner, repo, requestedRef string,
) (githubSourceRevision, error) {
	ref := githubSourceRef(requestedRef)
	base := strings.TrimRight(githubAPIBase, "/")
	if ref == "" {
		repoReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/repos/%s/%s", base, url.PathEscape(owner), url.PathEscape(repo)), nil)
		if err != nil {
			return githubSourceRevision{}, err
		}
		if token != "" {
			setGitHubAPIHeaders(repoReq, token)
		}
		repoResp, err := client.Do(repoReq)
		if err != nil {
			return githubSourceRevision{}, err
		}
		defer repoResp.Body.Close()
		if repoResp.StatusCode != http.StatusOK {
			_, _ = io.Copy(io.Discard, io.LimitReader(repoResp.Body, githubAPIResponseLimit))
			return githubSourceRevision{}, githubSourceStatusError{status: repoResp.StatusCode}
		}
		var repoBody struct {
			DefaultBranch string `json:"default_branch"`
		}
		if err := json.NewDecoder(io.LimitReader(repoResp.Body, githubAPIResponseLimit)).Decode(&repoBody); err != nil {
			return githubSourceRevision{}, err
		}
		ref = strings.TrimSpace(repoBody.DefaultBranch)
		if ref == "" {
			return githubSourceRevision{}, errors.New("github repository has no default branch")
		}
	}

	commitReq, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/repos/%s/%s/commits/%s", base, url.PathEscape(owner), url.PathEscape(repo), escapeRefPath(ref)), nil)
	if err != nil {
		return githubSourceRevision{}, err
	}
	if token != "" {
		setGitHubAPIHeaders(commitReq, token)
	}
	commitResp, err := client.Do(commitReq)
	if err != nil {
		return githubSourceRevision{}, err
	}
	defer commitResp.Body.Close()
	if commitResp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(commitResp.Body, githubAPIResponseLimit))
		return githubSourceRevision{}, githubSourceStatusError{status: commitResp.StatusCode}
	}
	var commitBody struct {
		SHA    string `json:"sha"`
		Commit struct {
			Message string `json:"message"`
		} `json:"commit"`
	}
	if err := json.NewDecoder(io.LimitReader(commitResp.Body, githubAPIResponseLimit)).Decode(&commitBody); err != nil {
		return githubSourceRevision{}, err
	}
	if strings.TrimSpace(commitBody.SHA) == "" {
		return githubSourceRevision{}, errors.New("github returned an empty commit SHA")
	}
	return githubSourceRevision{
		Repository:    owner + "/" + repo,
		GitRef:        ref,
		CommitSHA:     strings.TrimSpace(commitBody.SHA),
		CommitMessage: strings.TrimSpace(commitBody.Commit.Message),
	}, nil
}

func runLocalGit(ctx context.Context, repoPath string, args ...string) (string, error) {
	if !filepath.IsAbs(repoPath) {
		return "", errors.New("local repository path must be absolute")
	}
	cmdArgs := append([]string{"-C", repoPath}, args...)
	cmd := exec.CommandContext(ctx, "git", cmdArgs...)
	output, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func resolveLocalGitHubSourceRevision(
	ctx context.Context,
	repoPath, owner, repo, requestedRef string,
) (githubSourceRevision, error) {
	remote, err := runLocalGit(ctx, repoPath, "remote", "get-url", "origin")
	if err != nil {
		return githubSourceRevision{}, err
	}
	remoteOwner, remoteRepo, ok := githubRepositoryParts(remote)
	if !ok || !strings.EqualFold(remoteOwner, owner) || !strings.EqualFold(remoteRepo, repo) {
		return githubSourceRevision{}, errors.New("local repository origin does not match project repository")
	}

	ref := githubSourceRef(requestedRef)
	if ref == "" {
		ref, err = runLocalGit(ctx, repoPath, "symbolic-ref", "--quiet", "--short", "HEAD")
		if err != nil {
			ref = "HEAD"
		}
	}
	commit, err := runLocalGit(ctx, repoPath, "rev-parse", "--verify", ref+"^{commit}")
	if err != nil || commit == "" {
		return githubSourceRevision{}, errors.New("local repository ref is unavailable")
	}
	message, err := runLocalGit(ctx, repoPath, "log", "-1", "--format=%B", commit)
	if err != nil {
		return githubSourceRevision{}, errors.New("local repository commit message is unavailable")
	}
	return githubSourceRevision{
		Repository:    owner + "/" + repo,
		GitRef:        ref,
		CommitSHA:     commit,
		CommitMessage: message,
	}, nil
}

func acquireGitHubInstallationToken(ctx context.Context, installationID int64, contentsRead bool) (*http.Client, string, error) {
	appJWT, err := signGitHubAppJWT(time.Now())
	if err != nil {
		return nil, "", err
	}
	if appJWT == "" {
		return nil, "", errors.New("github App JWT credentials unavailable")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	permissions := `{"permissions":{"metadata":"read"}}`
	if contentsRead {
		permissions = `{"permissions":{"contents":"read"}}`
	}
	tokenReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/app/installations/%d/access_tokens", strings.TrimRight(githubAPIBase, "/"), installationID), strings.NewReader(permissions))
	if err != nil {
		return nil, "", err
	}
	setGitHubAPIHeaders(tokenReq, appJWT)
	tokenReq.Header.Set("Content-Type", "application/json")
	tokenResp, err := client.Do(tokenReq)
	if err != nil {
		return nil, "", fmt.Errorf("create installation token: %w", err)
	}
	defer tokenResp.Body.Close()
	if tokenResp.StatusCode != http.StatusCreated {
		_, _ = io.Copy(io.Discard, io.LimitReader(tokenResp.Body, githubAPIResponseLimit))
		return nil, "", fmt.Errorf("create installation token: github status %d", tokenResp.StatusCode)
	}
	var tokenBody struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(io.LimitReader(tokenResp.Body, githubAPIResponseLimit)).Decode(&tokenBody); err != nil {
		return nil, "", fmt.Errorf("decode installation token: %w", err)
	}
	if tokenBody.Token == "" {
		return nil, "", errors.New("github returned an empty installation token")
	}
	return client, tokenBody.Token, nil
}

func (h *Handler) GetProjectDeploymentSourceRevision(w http.ResponseWriter, r *http.Request) {
	project, ok := h.loadProjectForResource(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	resources, err := h.Queries.ListProjectResources(r.Context(), project.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project resources")
		return
	}
	var repositoryURL, requestedRef string
	for _, resource := range resources {
		if resource.ResourceType != "github_repo" {
			continue
		}
		var ref struct {
			URL               string `json:"url"`
			Ref               string `json:"ref"`
			DefaultBranchHint string `json:"default_branch_hint"`
		}
		if json.Unmarshal(resource.ResourceRef, &ref) == nil {
			repositoryURL = strings.TrimSpace(ref.URL)
			requestedRef = strings.TrimSpace(ref.Ref)
			if requestedRef == "" {
				requestedRef = strings.TrimSpace(ref.DefaultBranchHint)
			}
			break
		}
	}
	owner, repo, valid := githubRepositoryParts(repositoryURL)
	if !valid {
		writeError(w, http.StatusUnprocessableEntity, "source revision unavailable")
		return
	}
	for _, resource := range resources {
		if resource.ResourceType != "local_directory" || resource.WorkspaceID != project.WorkspaceID {
			continue
		}
		var localRef localDirectoryRef
		if json.Unmarshal(resource.ResourceRef, &localRef) != nil {
			continue
		}
		if revision, localErr := resolveLocalGitHubSourceRevision(
			r.Context(),
			strings.TrimSpace(localRef.LocalPath),
			owner,
			repo,
			requestedRef,
		); localErr == nil {
			writeJSON(w, http.StatusOK, deploymentSourceRevisionResponse(revision))
			return
		}
	}

	client := &http.Client{Timeout: 15 * time.Second}
	if revision, publicErr := fetchGitHubSourceRevision(r.Context(), client, "", owner, repo, requestedRef); publicErr == nil {
		writeJSON(w, http.StatusOK, deploymentSourceRevisionResponse(revision))
		return
	}

	installations, err := h.Queries.ListGitHubInstallationsByWorkspace(r.Context(), project.WorkspaceID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load github connection")
		return
	}
	for _, installation := range installations {
		installationClient, token, tokenErr := acquireGitHubInstallationToken(r.Context(), installation.InstallationID, true)
		if tokenErr != nil {
			continue
		}
		revision, revisionErr := fetchGitHubSourceRevision(r.Context(), installationClient, token, owner, repo, requestedRef)
		revokeGitHubInstallationToken(installationClient, token)
		if revisionErr == nil {
			writeJSON(w, http.StatusOK, deploymentSourceRevisionResponse(revision))
			return
		}
	}
	writeError(w, http.StatusUnprocessableEntity, "source revision unavailable")
}
