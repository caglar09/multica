package deployment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	core "github.com/multica-ai/multica/server/internal/deployment"
)

const defaultVercelAPI = "https://api.vercel.com"

var (
	ErrVercelConfirmationRequired = errors.New("vercel target creation requires confirmation")
	ErrVercelProjectName          = errors.New("invalid vercel project name")
	ErrVercelTargetConfig         = errors.New("invalid vercel target configuration")
	ErrVercelScope                = errors.New("vercel team scope is not accessible")
	ErrVercelUnsupported          = errors.New("vercel operation is not supported")
)

// VercelProvider implements connection validation and project target management.
// The remaining deployment lifecycle methods are intentionally left for the
// deployment execution connector; this adapter only advertises what it does.
type VercelProvider struct {
	BaseURL    string
	HTTPClient *http.Client
}

// VercelClient is kept as the public client name for callers that use the
// adapter as a direct REST client.
type VercelClient = VercelProvider

func NewVercelProvider(baseURL string, clients ...*http.Client) *VercelProvider {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultVercelAPI
	}
	client := http.DefaultClient
	if len(clients) > 0 && clients[0] != nil {
		client = clients[0]
	}
	return &VercelProvider{BaseURL: strings.TrimRight(baseURL, "/"), HTTPClient: client}
}

func NewVercelClient(baseURL string, clients ...*http.Client) *VercelClient {
	return NewVercelProvider(baseURL, clients...)
}

func (p *VercelProvider) Kind() string { return "vercel" }

func (p *VercelProvider) Capabilities() core.CapabilitySet {
	return core.CapabilitySet{TargetDiscovery: true, TargetCreate: true}
}

type vercelCredentials struct {
	Token string
}

func parseVercelCredentials(creds core.ConnectionCredentials) (vercelCredentials, error) {
	value := strings.TrimSpace(string(creds.RawSecret))
	if value == "" {
		return vercelCredentials{}, errors.New("vercel credentials are required")
	}
	if strings.HasPrefix(value, "{") {
		var obj struct {
			Token       string `json:"token"`
			AccessToken string `json:"access_token"`
		}
		if err := json.Unmarshal([]byte(value), &obj); err != nil {
			return vercelCredentials{}, errors.New("vercel credentials are invalid")
		}
		value = obj.AccessToken
		if value == "" {
			value = obj.Token
		}
	} else if strings.HasPrefix(value, "\"") {
		var token string
		if json.Unmarshal([]byte(value), &token) == nil {
			value = token
		}
	}
	if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n") {
		return vercelCredentials{}, errors.New("vercel credentials are invalid")
	}
	return vercelCredentials{Token: strings.TrimSpace(value)}, nil
}

type vercelScope struct {
	TeamID   string
	TeamSlug string
}

func connectionScope(conn core.ProviderConnection) vercelScope {
	var cfg map[string]any
	if json.Unmarshal(conn.Config, &cfg) != nil {
		return vercelScope{}
	}
	stringValue := func(keys ...string) string {
		for _, key := range keys {
			if value, ok := cfg[key].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
		return ""
	}
	return vercelScope{
		TeamID:   stringValue("team_id", "teamId", "scope_id"),
		TeamSlug: stringValue("team_slug", "teamSlug", "scope_slug"),
	}
}

type vercelUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Email    string `json:"email"`
	Name     string `json:"name"`
}

type vercelTeam struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type vercelTeams struct {
	Teams []vercelTeam `json:"teams"`
}

func (p *VercelProvider) ValidateConnection(ctx context.Context, creds core.ConnectionCredentials) (core.ConnectionInfo, error) {
	parsed, err := parseVercelCredentials(creds)
	if err != nil {
		return core.ConnectionInfo{}, err
	}
	scope := connectionScope(core.ProviderConnection{Config: creds.Config})
	if scope.TeamID != "" || scope.TeamSlug != "" {
		var response vercelTeams
		if err := p.doJSON(ctx, http.MethodGet, "/v2/teams", parsed.Token, "", nil, &response); err != nil {
			return core.ConnectionInfo{}, err
		}
		for _, team := range response.Teams {
			if (scope.TeamID != "" && team.ID == scope.TeamID) || (scope.TeamSlug != "" && team.Slug == scope.TeamSlug) {
				return core.ConnectionInfo{AccountID: team.ID, ScopeID: team.ID, ScopeName: team.Name, DisplayName: team.Name}, nil
			}
		}
		return core.ConnectionInfo{}, fmt.Errorf("%w: requested team", ErrVercelScope)
	}
	var response struct {
		User vercelUser `json:"user"`
	}
	if err := p.doJSON(ctx, http.MethodGet, "/v2/user", parsed.Token, "", nil, &response); err != nil {
		return core.ConnectionInfo{}, err
	}
	if response.User.ID == "" {
		return core.ConnectionInfo{}, errors.New("vercel user response is missing an id")
	}
	return core.ConnectionInfo{AccountID: response.User.ID, ScopeID: response.User.ID, ScopeName: response.User.Username, DisplayName: firstNonEmpty(response.User.Name, response.User.Email, response.User.Username)}, nil
}

func (p *VercelProvider) validateScopedConnection(ctx context.Context, conn core.ProviderConnection, creds vercelCredentials) (core.ConnectionInfo, vercelScope, error) {
	scope := connectionScope(conn)
	if scope.TeamID == "" && scope.TeamSlug == "" {
		info, err := p.ValidateConnection(ctx, core.ConnectionCredentials{Config: conn.Config, RawSecret: []byte(creds.Token)})
		return info, scope, err
	}
	var response vercelTeams
	if err := p.doJSON(ctx, http.MethodGet, "/v2/teams", creds.Token, "", nil, &response); err != nil {
		return core.ConnectionInfo{}, scope, err
	}
	for _, team := range response.Teams {
		if (scope.TeamID != "" && team.ID == scope.TeamID) || (scope.TeamSlug != "" && team.Slug == scope.TeamSlug) {
			scope.TeamID, scope.TeamSlug = team.ID, team.Slug
			return core.ConnectionInfo{AccountID: team.ID, ScopeID: team.ID, ScopeName: team.Name, DisplayName: team.Name}, scope, nil
		}
	}
	return core.ConnectionInfo{}, scope, fmt.Errorf("%w: requested team", ErrVercelScope)
}

type vercelProject struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Framework string `json:"framework"`
	AccountID string `json:"accountId"`
	Link      *struct {
		Type             string `json:"type"`
		Repo             string `json:"repo"`
		ProductionBranch string `json:"productionBranch"`
	} `json:"link"`
	Targets map[string]struct {
		URL string `json:"url"`
	} `json:"targets"`
}

type vercelProjectPage struct {
	Projects   []vercelProject `json:"projects"`
	Pagination struct {
		Next    int  `json:"next"`
		HasMore bool `json:"hasMore"`
	} `json:"pagination"`
}

func (p *VercelProvider) ListTargets(ctx context.Context, conn core.ProviderConnection, creds core.ConnectionCredentials) ([]core.RemoteTarget, error) {
	parsed, err := parseVercelCredentials(creds)
	if err != nil {
		return nil, err
	}
	_, scope, err := p.validateScopedConnection(ctx, conn, parsed)
	if err != nil {
		return nil, err
	}
	var targets []core.RemoteTarget
	for cursor, pages := 0, 0; ; pages++ {
		if pages >= 100 { // ponytail: bounded pagination; Vercel's API must expose a finite cursor chain.
			return nil, errors.New("vercel project pagination exceeded limit")
		}
		query := ""
		if scope.TeamID != "" {
			query = "teamId=" + url.QueryEscape(scope.TeamID)
		}
		if cursor > 0 {
			if query != "" {
				query += "&"
			}
			query += fmt.Sprintf("until=%d", cursor)
		}
		var page vercelProjectPage
		if err := p.doJSON(ctx, http.MethodGet, "/v9/projects", parsed.Token, query, nil, &page); err != nil {
			return nil, err
		}
		for _, project := range page.Projects {
			targets = append(targets, projectTarget(project, scope.TeamID))
		}
		if !page.Pagination.HasMore || page.Pagination.Next <= 0 {
			return targets, nil
		}
		cursor = page.Pagination.Next
	}
}

func (p *VercelProvider) GetTarget(ctx context.Context, conn core.ProviderConnection, creds core.ConnectionCredentials, externalID string) (core.RemoteTarget, error) {
	parsed, err := parseVercelCredentials(creds)
	if err != nil {
		return core.RemoteTarget{}, err
	}
	_, scope, err := p.validateScopedConnection(ctx, conn, parsed)
	if err != nil {
		return core.RemoteTarget{}, err
	}
	if strings.TrimSpace(externalID) == "" {
		return core.RemoteTarget{}, errors.New("vercel project id is required")
	}
	var project vercelProject
	query := ""
	if scope.TeamID != "" {
		query = "teamId=" + url.QueryEscape(scope.TeamID)
	}
	if err := p.doJSON(ctx, http.MethodGet, "/v9/projects/"+url.PathEscape(externalID), parsed.Token, query, nil, &project); err != nil {
		return core.RemoteTarget{}, err
	}
	return projectTarget(project, scope.TeamID), nil
}

var vercelProjectNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)

type vercelTargetConfig struct {
	Framework     string
	RootDirectory string
	BuildCommand  string
}

func parseVercelTargetConfig(req core.CreateTargetRequest) (vercelTargetConfig, error) {
	var raw map[string]any
	if len(req.Config) > 0 && string(req.Config) != "null" {
		if err := json.Unmarshal(req.Config, &raw); err != nil || raw == nil {
			return vercelTargetConfig{}, fmt.Errorf("%w: config must be an object", ErrVercelTargetConfig)
		}
	}
	stringValue := func(primary, alternate string) (string, error) {
		value, exists := raw[primary]
		if !exists {
			value = raw[alternate]
			exists = value != nil
		}
		if !exists || value == nil {
			return "", nil
		}
		text, ok := value.(string)
		if !ok {
			return "", fmt.Errorf("%w: %s must be a string", ErrVercelTargetConfig, primary)
		}
		return strings.TrimSpace(text), nil
	}
	framework, err := stringValue("framework", "framework")
	if err != nil {
		return vercelTargetConfig{}, err
	}
	root, err := stringValue("rootDirectory", "root_directory")
	if err != nil {
		return vercelTargetConfig{}, err
	}
	build, err := stringValue("buildCommand", "build_command")
	if err != nil {
		return vercelTargetConfig{}, err
	}
	if req.Framework != "" {
		framework = strings.TrimSpace(req.Framework)
	}
	if req.RootDirectory != "" {
		root = strings.TrimSpace(req.RootDirectory)
	}
	if req.BuildCommand != "" {
		build = strings.TrimSpace(req.BuildCommand)
	}
	if framework != "" && (len(framework) > 64 || strings.ContainsAny(framework, "\r\n")) {
		return vercelTargetConfig{}, fmt.Errorf("%w: framework", ErrVercelTargetConfig)
	}
	if root != "" {
		clean := path.Clean(root)
		if len(root) > 256 || root != clean && root != "./" || path.IsAbs(root) || strings.HasPrefix(clean, "../") || strings.ContainsRune(root, '\x00') {
			return vercelTargetConfig{}, fmt.Errorf("%w: rootDirectory", ErrVercelTargetConfig)
		}
	}
	if len(build) > 512 || strings.ContainsAny(build, "\r\n") {
		return vercelTargetConfig{}, fmt.Errorf("%w: buildCommand", ErrVercelTargetConfig)
	}
	return vercelTargetConfig{Framework: framework, RootDirectory: root, BuildCommand: build}, nil
}

func (p *VercelProvider) ValidateTargetConfig(req core.CreateTargetRequest) error {
	_, err := parseVercelTargetConfig(req)
	return err
}

func (p *VercelProvider) CreateTarget(ctx context.Context, conn core.ProviderConnection, creds core.ConnectionCredentials, req core.CreateTargetRequest) (core.RemoteTarget, error) {
	if !req.Confirmed && !req.Confirm {
		return core.RemoteTarget{}, ErrVercelConfirmationRequired
	}
	name := strings.TrimSpace(req.Name)
	if !vercelProjectNamePattern.MatchString(name) {
		return core.RemoteTarget{}, ErrVercelProjectName
	}
	config, err := parseVercelTargetConfig(req)
	if err != nil {
		return core.RemoteTarget{}, err
	}
	parsed, err := parseVercelCredentials(creds)
	if err != nil {
		return core.RemoteTarget{}, err
	}
	_, scope, err := p.validateScopedConnection(ctx, conn, parsed)
	if err != nil {
		return core.RemoteTarget{}, err
	}
	body := map[string]any{"name": name}
	if config.Framework != "" {
		body["framework"] = config.Framework
	}
	if config.RootDirectory != "" {
		body["rootDirectory"] = config.RootDirectory
	}
	if config.BuildCommand != "" {
		body["buildCommand"] = config.BuildCommand
	}
	if repository := strings.TrimSuffix(strings.TrimSpace(req.Repository), ".git"); repository != "" {
		body["gitRepository"] = map[string]string{"type": repositoryType(repository), "repo": normalizeRepository(repository)}
	}
	query := ""
	if scope.TeamID != "" {
		query = "teamId=" + url.QueryEscape(scope.TeamID)
	}
	var project vercelProject
	if err := p.doJSON(ctx, http.MethodPost, "/v10/projects", parsed.Token, query, body, &project); err != nil {
		return core.RemoteTarget{}, err
	}
	return projectTarget(project, scope.TeamID), nil
}

func repositoryType(repository string) string {
	if parsed, err := url.Parse(repository); err == nil {
		switch parsed.Host {
		case "github.com":
			return "github"
		case "gitlab.com":
			return "gitlab"
		case "bitbucket.org":
			return "bitbucket"
		}
	}
	for _, item := range []struct{ prefix, kind string }{{"github.com/", "github"}, {"gitlab.com/", "gitlab"}, {"bitbucket.org/", "bitbucket"}} {
		if strings.HasPrefix(repository, item.prefix) {
			return item.kind
		}
	}
	return "github"
}

func normalizeRepository(repository string) string {
	if parsed, err := url.Parse(repository); err == nil && parsed.Host != "" {
		return strings.TrimPrefix(strings.TrimSuffix(parsed.Path, ".git"), "/")
	}
	return strings.TrimPrefix(repository, "github.com/")
}

func projectTarget(project vercelProject, teamID string) core.RemoteTarget {
	branch, repository := "", ""
	if project.Link != nil {
		branch, repository = project.Link.ProductionBranch, project.Link.Repo
	}
	webURL := ""
	if production, ok := project.Targets["production"]; ok {
		webURL = production.URL
	}
	if webURL == "" && project.Name != "" {
		webURL = "https://" + project.Name + ".vercel.app"
	}
	metadata, _ := json.Marshal(map[string]string{"team_id": teamID, "framework": project.Framework, "repository": repository})
	return core.RemoteTarget{ExternalID: project.ID, Name: project.Name, Environment: "production", DefaultBranch: branch, WebURL: webURL, Metadata: metadata}
}

func (p *VercelProvider) TriggerDeployment(context.Context, core.DeploymentRequest) (core.RemoteOperation, error) {
	return core.RemoteOperation{}, ErrVercelUnsupported
}
func (p *VercelProvider) GetOperation(context.Context, core.OperationLookup) (core.RemoteOperation, error) {
	return core.RemoteOperation{}, ErrVercelUnsupported
}
func (p *VercelProvider) CancelOperation(context.Context, core.CancelRequest) (core.RemoteOperation, error) {
	return core.RemoteOperation{}, ErrVercelUnsupported
}
func (p *VercelProvider) ParseWebhook(context.Context, core.WebhookRequest) (core.ProviderEvent, error) {
	return core.ProviderEvent{}, ErrVercelUnsupported
}

func (p *VercelProvider) doJSON(ctx context.Context, method, endpoint, token, query string, body any, out any) error {
	encoded := []byte(nil)
	var err error
	if body != nil {
		encoded, err = json.Marshal(body)
		if err != nil {
			return errors.New("encode vercel request")
		}
	}
	u := strings.TrimRight(p.BaseURL, "/") + endpoint
	if query != "" {
		u += "?" + query
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(encoded))
	if err != nil {
		return errors.New("create vercel request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := p.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("vercel request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return fmt.Errorf("vercel request returned status %d", response.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(out); err != nil {
		return errors.New("invalid vercel response")
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
