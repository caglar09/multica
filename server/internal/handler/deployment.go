package handler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	deployment "github.com/multica-ai/multica/server/internal/deployment"
	providers "github.com/multica-ai/multica/server/internal/integrations/deployment"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

// These response types are intentionally separate from the persistence models.
// In particular, SecretRef is ciphertext custody metadata, not an API field.
type deploymentConnectionResponse struct {
	ID             string                   `json:"id"`
	WorkspaceID    string                   `json:"workspace_id"`
	Provider       string                   `json:"provider"`
	Name           string                   `json:"name"`
	Enabled        bool                     `json:"enabled"`
	HasCredentials bool                     `json:"has_credentials"`
	Capabilities   deployment.CapabilitySet `json:"capabilities,omitempty"`
	Config         json.RawMessage          `json:"config"`
	CreatedAt      string                   `json:"created_at"`
	UpdatedAt      string                   `json:"updated_at"`
}

type deploymentTargetResponse struct {
	ID           string                   `json:"id"`
	WorkspaceID  string                   `json:"workspace_id"`
	ProjectID    string                   `json:"project_id,omitempty"`
	ConnectionID string                   `json:"connection_id"`
	Name         string                   `json:"name"`
	Environment  string                   `json:"environment"`
	ExternalID   *string                  `json:"external_id,omitempty"`
	Config       json.RawMessage          `json:"config"`
	Capabilities deployment.CapabilitySet `json:"capabilities,omitempty"`
	CreatedAt    string                   `json:"created_at"`
	UpdatedAt    string                   `json:"updated_at"`
}

type deploymentConnectionRequest struct {
	Provider    string          `json:"provider"`
	Name        string          `json:"name"`
	Credentials json.RawMessage `json:"credentials"`
	Token       json.RawMessage `json:"token"`
	AccessToken json.RawMessage `json:"access_token"`
	Config      json.RawMessage `json:"config"`
	Enabled     *bool           `json:"enabled"`
}

type deploymentTargetRequest struct {
	ProjectID     string          `json:"project_id"`
	ConnectionID  string          `json:"connection_id"`
	Name          string          `json:"name"`
	Environment   string          `json:"environment"`
	Repository    string          `json:"repository"`
	Framework     string          `json:"framework"`
	RootDirectory string          `json:"root_directory"`
	BuildCommand  string          `json:"build_command"`
	Confirmed     bool            `json:"confirmed"`
	Confirm       bool            `json:"confirm"`
	ExternalID    *string         `json:"external_id"`
	Config        json.RawMessage `json:"config"`
}

type deploymentTargetPatch struct {
	ProjectID   *string          `json:"project_id"`
	Name        *string          `json:"name"`
	Environment *string          `json:"environment"`
	ExternalID  *string          `json:"external_id"`
	Config      *json.RawMessage `json:"config"`
}

type deploymentActionRequest struct {
	Action            string `json:"action"`
	GitRef            string `json:"git_ref"`
	CommitSHA         string `json:"commit_sha"`
	CommitMessage     string `json:"commit_message"`
	Environment       string `json:"environment"`
	ApprovalReference string `json:"approval_reference"`
	Confirmed         bool   `json:"confirmed"`
	Confirm           bool   `json:"confirm"`
}

type deploymentPromotionRequest struct {
	CandidateOperationID string `json:"candidate_operation_id"`
	ApprovalReference    string `json:"approval_reference"`
}

type deploymentRollbackRequest struct {
	TargetOperationID string `json:"target_operation_id"`
	ApprovalReference string `json:"approval_reference"`
}

func (h *Handler) deploymentRegistry() *providers.Registry {
	if h.DeploymentProviders == nil {
		return providers.NewRegistry()
	}
	return h.DeploymentProviders
}

func (h *Handler) deploymentRepository() deployment.Repository {
	return h.DeploymentRepository
}

func (h *Handler) deploymentWorkspace(w http.ResponseWriter, r *http.Request, admin bool) (string, bool) {
	workspaceID := workspaceIDFromURL(r, "id")
	if _, ok := parseUUIDOrBadRequest(w, workspaceID, "workspace id"); !ok {
		return "", false
	}
	if admin {
		if _, ok := h.requireWorkspaceRole(w, r, workspaceID, "workspace not found", "owner", "admin"); !ok {
			return "", false
		}
	} else if _, ok := h.workspaceMember(w, r, workspaceID); !ok {
		return "", false
	}
	return workspaceID, true
}

func decodeDeploymentJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := decoder.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

func deploymentConfig(value json.RawMessage) json.RawMessage {
	if len(value) == 0 {
		return json.RawMessage(`{}`)
	}
	var v any
	if json.Unmarshal(value, &v) != nil {
		return json.RawMessage(`{}`)
	}
	return redactDeploymentJSON(v)
}

func redactDeploymentJSON(v any) json.RawMessage {
	var redact func(any) any
	redact = func(value any) any {
		switch x := value.(type) {
		case map[string]any:
			out := make(map[string]any, len(x))
			for key, item := range x {
				lower := strings.ToLower(key)
				if slicesContainSensitive(lower) {
					out[key] = "[REDACTED]"
				} else {
					out[key] = redact(item)
				}
			}
			return out
		case []any:
			for i := range x {
				x[i] = redact(x[i])
			}
		}
		return value
	}
	return mustJSON(redact(v))
}

func slicesContainSensitive(key string) bool {
	for _, name := range deployment.SensitiveKeyNames {
		if strings.Contains(key, name) {
			return true
		}
	}
	return false
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return json.RawMessage(b)
}

func (h *Handler) deploymentConnectionResponse(c deployment.ProviderConnection) deploymentConnectionResponse {
	result := deploymentConnectionResponse{
		ID: c.ID.String(), WorkspaceID: c.WorkspaceID.String(), Provider: c.Provider, Name: c.Name,
		Enabled: c.Enabled, HasCredentials: c.SecretRef != nil, Config: deploymentConfig(c.Config),
		CreatedAt: c.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999Z07:00"), UpdatedAt: c.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999Z07:00"),
	}
	if p, err := h.deploymentRegistry().Get(c.Provider); err == nil {
		result.Capabilities = p.Capabilities()
	}
	return result
}

func (h *Handler) deploymentTargetResponse(t deployment.Target) deploymentTargetResponse {
	projectID := ""
	var cfg map[string]any
	if json.Unmarshal(t.Config, &cfg) == nil {
		if value, ok := cfg["project_id"].(string); ok {
			projectID = value
		}
	}
	result := deploymentTargetResponse{
		ID: t.ID.String(), WorkspaceID: t.WorkspaceID.String(), ProjectID: projectID,
		ConnectionID: t.ConnectionID.String(), Name: t.Name, Environment: t.Environment,
		ExternalID: t.ExternalID, Config: deploymentConfig(t.Config),
		CreatedAt: t.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999Z07:00"), UpdatedAt: t.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999Z07:00"),
	}
	return result
}

func (h *Handler) sealDeploymentSecret(secret []byte) ([]byte, error) {
	if h.DeploymentKeyRing != nil {
		return h.DeploymentKeyRing.Seal(secret)
	}
	if h.DeploymentSecretBox != nil {
		return h.DeploymentSecretBox.SealVersioned(1, secret)
	}
	return nil, errors.New("deployment credentials are not configured")
}

func (h *Handler) openDeploymentSecret(b []byte) ([]byte, error) {
	if h.DeploymentKeyRing != nil {
		return h.DeploymentKeyRing.Open(b)
	}
	if h.DeploymentSecretBox != nil {
		return h.DeploymentSecretBox.Open(b)
	}
	return nil, errors.New("deployment credentials are not configured")
}

func (h *Handler) deploymentCredentials(c deployment.ProviderConnection) (deployment.ConnectionCredentials, error) {
	if c.SecretRef == nil || strings.TrimSpace(*c.SecretRef) == "" {
		return deployment.ConnectionCredentials{}, errors.New("deployment credentials are missing")
	}
	if h.DeploymentSecretBox == nil && h.DeploymentKeyRing == nil {
		return deployment.ConnectionCredentials{}, errors.New("deployment credentials are not configured")
	}
	b, err := base64.StdEncoding.DecodeString(*c.SecretRef)
	if err != nil {
		return deployment.ConnectionCredentials{}, errors.New("stored deployment credentials are invalid")
	}
	secret, err := h.openDeploymentSecret(b)
	if err != nil {
		return deployment.ConnectionCredentials{}, errors.New("stored deployment credentials could not be opened")
	}
	return deployment.ConnectionCredentials{SecretRef: *c.SecretRef, Config: c.Config, RawSecret: secret}, nil
}

func (h *Handler) loadDeploymentConnection(w http.ResponseWriter, r *http.Request, workspaceID, id string) (deployment.ProviderConnection, bool) {
	if _, ok := parseUUIDOrBadRequest(w, id, "connection id"); !ok {
		return deployment.ProviderConnection{}, false
	}
	c, err := h.deploymentRepository().GetProviderConnection(r.Context(), workspaceID, id)
	if errors.Is(err, deployment.ErrNotFound) {
		writeError(w, http.StatusNotFound, "deployment connection not found")
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load deployment connection")
	}
	return c, err == nil
}

func (h *Handler) loadDeploymentTarget(w http.ResponseWriter, r *http.Request, workspaceID, id string) (deployment.Target, bool) {
	if _, ok := parseUUIDOrBadRequest(w, id, "target id"); !ok {
		return deployment.Target{}, false
	}
	t, err := h.deploymentRepository().GetTarget(r.Context(), workspaceID, id)
	if errors.Is(err, deployment.ErrNotFound) {
		writeError(w, http.StatusNotFound, "deployment target not found")
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load deployment target")
	}
	return t, err == nil
}

func (h *Handler) ensureProject(w http.ResponseWriter, r *http.Request, workspaceID, projectID string) bool {
	if projectID == "" {
		return true
	}
	projectUUID, ok := parseUUIDOrBadRequest(w, projectID, "project id")
	if !ok {
		return false
	}
	if h.Queries == nil {
		writeError(w, http.StatusInternalServerError, "failed to validate project")
		return false
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectUUID, WorkspaceID: parseUUID(workspaceID)}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return false
	}
	return true
}

func deploymentSecret(req deploymentConnectionRequest) ([]byte, bool) {
	if len(req.Credentials) != 0 && string(req.Credentials) != "null" {
		var value any
		if json.Unmarshal(req.Credentials, &value) == nil {
			return append([]byte(nil), req.Credentials...), true
		}
	}
	for _, raw := range []json.RawMessage{req.Token, req.AccessToken} {
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) == nil {
			value = strings.TrimSpace(value)
			return []byte(value), value != ""
		}
		return append([]byte(nil), raw...), true
	}
	return nil, false
}

func (h *Handler) ListDeploymentConnections(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	rows, err := h.deploymentRepository().ListProviderConnections(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list deployment connections")
		return
	}
	out := make([]deploymentConnectionResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, h.deploymentConnectionResponse(row))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) CreateDeploymentConnection(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	var req deploymentConnectionRequest
	if !decodeDeploymentJSON(w, r, &req) {
		return
	}
	providerKind := strings.TrimSpace(req.Provider)
	name := strings.TrimSpace(req.Name)
	if providerKind == "" || name == "" {
		writeError(w, http.StatusBadRequest, "provider and name are required")
		return
	}
	p, err := h.deploymentRegistry().Get(providerKind)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unsupported deployment provider")
		return
	}
	secret, hasSecret := deploymentSecret(req)
	if !hasSecret {
		writeError(w, http.StatusBadRequest, "credentials are required")
		return
	}
	if h.DeploymentSecretBox == nil && h.DeploymentKeyRing == nil {
		writeError(w, http.StatusServiceUnavailable, "deployment credentials are not configured")
		return
	}
	creds := deployment.ConnectionCredentials{Config: req.Config, RawSecret: secret}
	defer deployment.ScrubBytes(secret)
	if _, err := p.ValidateConnection(r.Context(), creds); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "provider credentials could not be validated")
		return
	}
	sealed, err := h.sealDeploymentSecret(secret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store deployment credentials")
		return
	}
	secretRef := base64.StdEncoding.EncodeToString(sealed)
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	config := req.Config
	if len(config) == 0 {
		config = json.RawMessage(`{}`)
	}
	c, err := h.deploymentRepository().CreateProviderConnection(r.Context(), deployment.CreateProviderConnectionInput{ID: uuid.New(), WorkspaceID: uuid.MustParse(workspaceID), Provider: providerKind, Name: name, SecretRef: &secretRef, Config: config, Enabled: enabled})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create deployment connection")
		return
	}
	writeJSON(w, http.StatusCreated, h.deploymentConnectionResponse(c))
}

func (h *Handler) GetDeploymentConnection(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	c, ok := h.loadDeploymentConnection(w, r, workspaceID, chi.URLParam(r, "connectionId"))
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, h.deploymentConnectionResponse(c))
}

func (h *Handler) ValidateDeploymentConnection(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	c, ok := h.loadDeploymentConnection(w, r, workspaceID, chi.URLParam(r, "connectionId"))
	if !ok {
		return
	}
	p, err := h.deploymentRegistry().Get(c.Provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unsupported deployment provider")
		return
	}
	creds, err := h.deploymentCredentials(c)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "deployment credentials are unavailable")
		return
	}
	defer deployment.ScrubBytes(creds.RawSecret)
	info, err := p.ValidateConnection(r.Context(), creds)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "provider credentials could not be validated")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connection": h.deploymentConnectionResponse(c), "account_id": info.AccountID, "scope_id": info.ScopeID, "scope_name": info.ScopeName, "display_name": info.DisplayName})
}

func (h *Handler) DeleteDeploymentConnection(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	if _, ok := h.loadDeploymentConnection(w, r, workspaceID, chi.URLParam(r, "connectionId")); !ok {
		return
	}
	if err := h.deploymentRepository().DeleteProviderConnection(r.Context(), workspaceID, chi.URLParam(r, "connectionId")); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete deployment connection")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ListDeploymentProviderTargets(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	connectionID := chi.URLParam(r, "connectionId")
	c, ok := h.loadDeploymentConnection(w, r, workspaceID, connectionID)
	if !ok {
		return
	}
	p, err := h.deploymentRegistry().Get(c.Provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unsupported deployment provider")
		return
	}
	if !p.Capabilities().TargetDiscovery {
		writeError(w, http.StatusUnprocessableEntity, "provider does not support target discovery")
		return
	}
	creds, err := h.deploymentCredentials(c)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "deployment credentials are unavailable")
		return
	}
	defer deployment.ScrubBytes(creds.RawSecret)
	targets, err := p.ListTargets(r.Context(), c, creds)
	if err != nil {
		writeError(w, http.StatusBadGateway, "provider target discovery failed")
		return
	}
	// Keep the generic external_id while also exposing the conventional id
	// expected by existing provider-project clients.
	out := make([]map[string]any, 0, len(targets))
	for _, target := range targets {
		out = append(out, map[string]any{
			"id": target.ExternalID, "external_id": target.ExternalID, "name": target.Name,
			"environment": target.Environment, "default_branch": target.DefaultBranch,
			"web_url": target.WebURL, "metadata": deploymentConfig(target.Metadata),
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) CreateDeploymentProviderTarget(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	connectionID := chi.URLParam(r, "connectionId")
	c, ok := h.loadDeploymentConnection(w, r, workspaceID, connectionID)
	if !ok {
		return
	}
	p, err := h.deploymentRegistry().Get(c.Provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unsupported deployment provider")
		return
	}
	if !p.Capabilities().TargetCreate {
		writeError(w, http.StatusUnprocessableEntity, "provider does not support target creation")
		return
	}
	var input deploymentTargetRequest
	if !decodeDeploymentJSON(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	creds, err := h.deploymentCredentials(c)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "deployment credentials are unavailable")
		return
	}
	defer deployment.ScrubBytes(creds.RawSecret)
	remote, err := p.CreateTarget(r.Context(), c, creds, deployment.CreateTargetRequest{
		Name: input.Name, Environment: input.Environment, Repository: input.Repository,
		Framework: input.Framework, RootDirectory: input.RootDirectory, BuildCommand: input.BuildCommand,
		Confirmed: input.Confirmed || input.Confirm, Config: input.Config,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "provider target creation failed")
		return
	}
	config := input.Config
	if len(config) == 0 {
		config = json.RawMessage(`{}`)
	}
	target, err := h.deploymentRepository().CreateTarget(r.Context(), deployment.CreateTargetInput{ID: uuid.New(), WorkspaceID: uuid.MustParse(workspaceID), ConnectionID: c.ID, Name: input.Name, Environment: input.Environment, ExternalID: &remote.ExternalID, Config: config})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create deployment target")
		return
	}
	writeJSON(w, http.StatusCreated, h.deploymentTargetResponse(target))
}

func (h *Handler) ListDeploymentTargets(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, false)
	if !ok {
		return
	}
	targets, err := h.deploymentRepository().ListTargets(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list deployment targets")
		return
	}
	projectID := r.URL.Query().Get("project_id")
	out := make([]deploymentTargetResponse, 0, len(targets))
	for _, target := range targets {
		response := h.deploymentTargetResponse(target)
		if projectID == "" || response.ProjectID == projectID {
			out = append(out, response)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) GetDeploymentTarget(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, false)
	if !ok {
		return
	}
	target, ok := h.loadDeploymentTarget(w, r, workspaceID, chi.URLParam(r, "targetId"))
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, h.deploymentTargetResponse(target))
}

func (h *Handler) CreateDeploymentTarget(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, false)
	if !ok {
		return
	}
	var req deploymentTargetRequest
	if !decodeDeploymentJSON(w, r, &req) {
		return
	}
	if req.ConnectionID == "" || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Environment) == "" {
		writeError(w, http.StatusBadRequest, "connection_id, name, and environment are required")
		return
	}
	if !h.ensureProject(w, r, workspaceID, req.ProjectID) {
		return
	}
	c, ok := h.loadDeploymentConnection(w, r, workspaceID, req.ConnectionID)
	if !ok {
		return
	}
	if provider, err := h.deploymentRegistry().Get(c.Provider); err == nil {
		if validator, ok := provider.(interface {
			ValidateTargetConfig(deployment.CreateTargetRequest) error
		}); ok {
			if err := validator.ValidateTargetConfig(deployment.CreateTargetRequest{Config: req.Config}); err != nil {
				writeError(w, http.StatusBadRequest, "invalid deployment target configuration")
				return
			}
		}
	}
	config := req.Config
	if len(config) == 0 {
		config = json.RawMessage(`{}`)
	}
	if req.ProjectID != "" {
		var cfg map[string]any
		_ = json.Unmarshal(config, &cfg)
		if cfg == nil {
			cfg = map[string]any{}
		}
		cfg["project_id"] = req.ProjectID
		config = mustJSON(cfg)
	}
	target, err := h.deploymentRepository().CreateTarget(r.Context(), deployment.CreateTargetInput{ID: uuid.New(), WorkspaceID: uuid.MustParse(workspaceID), ConnectionID: c.ID, Name: req.Name, Environment: req.Environment, ExternalID: req.ExternalID, Config: config})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create deployment target")
		return
	}
	writeJSON(w, http.StatusCreated, h.deploymentTargetResponse(target))
}

func (h *Handler) UpdateDeploymentTarget(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, false)
	if !ok {
		return
	}
	target, ok := h.loadDeploymentTarget(w, r, workspaceID, chi.URLParam(r, "targetId"))
	if !ok {
		return
	}
	var req deploymentTargetPatch
	if !decodeDeploymentJSON(w, r, &req) {
		return
	}
	projectID := h.deploymentTargetResponse(target).ProjectID
	if req.ProjectID != nil {
		projectID = *req.ProjectID
	}
	if !h.ensureProject(w, r, workspaceID, projectID) {
		return
	}
	name, environment, config := target.Name, target.Environment, target.Config
	externalID := target.ExternalID
	if req.Name != nil {
		name = *req.Name
	}
	if req.Environment != nil {
		environment = *req.Environment
	}
	if req.Config != nil {
		config = *req.Config
	}
	if req.ExternalID != nil {
		externalID = req.ExternalID
	}
	if strings.TrimSpace(name) == "" || strings.TrimSpace(environment) == "" {
		writeError(w, http.StatusBadRequest, "name and environment are required")
		return
	}
	if req.ProjectID != nil {
		var cfg map[string]any
		_ = json.Unmarshal(config, &cfg)
		if cfg == nil {
			cfg = map[string]any{}
		}
		cfg["project_id"] = *req.ProjectID
		config = mustJSON(cfg)
	}
	updated, err := h.deploymentRepository().UpdateTarget(r.Context(), deployment.UpdateTargetInput{ID: target.ID, WorkspaceID: target.WorkspaceID, Name: name, Environment: environment, ExternalID: externalID, Config: config})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update deployment target")
		return
	}
	writeJSON(w, http.StatusOK, h.deploymentTargetResponse(updated))
}

func (h *Handler) DeleteDeploymentTarget(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	if _, ok := h.loadDeploymentTarget(w, r, workspaceID, chi.URLParam(r, "targetId")); !ok {
		return
	}
	if err := h.deploymentRepository().DeleteTarget(r.Context(), workspaceID, chi.URLParam(r, "targetId")); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete deployment target")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type deploymentOperationResponse struct {
	ID                  string                     `json:"id"`
	WorkspaceID         string                     `json:"workspace_id"`
	TargetID            string                     `json:"target_id"`
	Action              string                     `json:"action"`
	IdempotencyKey      string                     `json:"idempotency_key"`
	Status              deployment.OperationStatus `json:"status"`
	AttemptCount        int32                      `json:"attempt_count"`
	MaxAttempts         int32                      `json:"max_attempts"`
	ProviderOperationID *string                    `json:"provider_operation_id,omitempty"`
	Request             json.RawMessage            `json:"request"`
	Evidence            json.RawMessage            `json:"evidence"`
	LastError           *string                    `json:"last_error,omitempty"`
	CreatedAt           string                     `json:"created_at"`
	UpdatedAt           string                     `json:"updated_at"`
}

func (h *Handler) deploymentOperationResponse(o deployment.Operation) deploymentOperationResponse {
	return deploymentOperationResponse{
		ID: o.ID.String(), WorkspaceID: o.WorkspaceID.String(), TargetID: o.TargetID.String(), Action: o.Action,
		IdempotencyKey: o.IdempotencyKey, Status: o.Status, AttemptCount: o.AttemptCount, MaxAttempts: o.MaxAttempts,
		ProviderOperationID: o.ProviderOperationID, Request: deploymentConfig(o.Request), Evidence: deploymentConfig(o.Evidence),
		LastError: safeDeploymentError(o.LastError), CreatedAt: o.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999Z07:00"), UpdatedAt: o.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999Z07:00"),
	}
}

func safeDeploymentError(value *string) *string {
	if value == nil {
		return nil
	}
	// Provider errors are persisted after adapter redaction, but do not trust
	// historical rows at the API boundary.
	if slicesContainSensitive(strings.ToLower(*value)) {
		redacted := "provider operation failed"
		return &redacted
	}
	return value
}

func (h *Handler) deploymentProviderForTarget(w http.ResponseWriter, r *http.Request, workspaceID string, target deployment.Target) (deployment.ProviderConnection, deployment.Provider, bool) {
	connection, ok := h.loadDeploymentConnection(w, r, workspaceID, target.ConnectionID.String())
	if !ok {
		return deployment.ProviderConnection{}, nil, false
	}
	if !connection.Enabled {
		writeError(w, http.StatusConflict, "deployment connection is disabled")
		return deployment.ProviderConnection{}, nil, false
	}
	p, err := h.deploymentRegistry().Get(connection.Provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unsupported deployment provider")
		return deployment.ProviderConnection{}, nil, false
	}
	return connection, p, true
}

func (h *Handler) ListDeploymentOperations(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, false)
	if !ok {
		return
	}
	target, ok := h.loadDeploymentTarget(w, r, workspaceID, chi.URLParam(r, "targetId"))
	if !ok {
		return
	}
	rows, err := h.deploymentRepository().ListOperations(r.Context(), workspaceID, target.ID.String())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list deployments")
		return
	}
	out := make([]deploymentOperationResponse, 0, len(rows))
	for _, row := range rows {
		out = append(out, h.deploymentOperationResponse(row))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) GetDeploymentOperation(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, false)
	if !ok {
		return
	}
	op, err := h.deploymentRepository().GetOperation(r.Context(), workspaceID, chi.URLParam(r, "operationId"))
	if errors.Is(err, deployment.ErrNotFound) {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load deployment")
		return
	}
	writeJSON(w, http.StatusOK, h.deploymentOperationResponse(op))
}

func (h *Handler) TriggerDeployment(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, false)
	if !ok {
		return
	}
	target, ok := h.loadDeploymentTarget(w, r, workspaceID, chi.URLParam(r, "targetId"))
	if !ok {
		return
	}
	var req deploymentActionRequest
	if !decodeDeploymentJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.CommitSHA) == "" {
		writeError(w, http.StatusBadRequest, "commit_sha is required")
		return
	}
	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = "deploy"
	}
	if action != "deploy" {
		writeError(w, http.StatusBadRequest, "action must be deploy")
		return
	}
	environment := strings.TrimSpace(req.Environment)
	if environment == "" {
		environment = target.Environment
	}
	if environment == "production" {
		if _, ok := h.requireWorkspaceRole(w, r, workspaceID, "workspace not found", "owner", "admin"); !ok {
			return
		}
		if !req.Confirmed && !req.Confirm && strings.TrimSpace(req.ApprovalReference) == "" {
			writeError(w, http.StatusBadRequest, "production deployment requires confirmation")
			return
		}
	}
	connection, p, ok := h.deploymentProviderForTarget(w, r, workspaceID, target)
	if !ok {
		return
	}
	if !p.Capabilities().Trigger {
		writeError(w, http.StatusUnprocessableEntity, "provider does not support deployment triggers")
		return
	}
	requestBody := mustJSON(map[string]any{"git_ref": req.GitRef, "commit_sha": req.CommitSHA, "commit_message": req.CommitMessage, "environment": environment, "target_name": target.Name, "approval_reference": req.ApprovalReference})
	operation, _, err := h.deploymentRepository().CreateOperation(r.Context(), deployment.CreateOperationInput{ID: uuid.New(), WorkspaceID: target.WorkspaceID, TargetID: target.ID, Action: action, IdempotencyKey: r.Header.Get("Idempotency-Key"), SourceRevision: req.CommitSHA, Environment: environment, OperationKind: action, ApprovalReference: req.ApprovalReference, MaxAttempts: 3, Request: requestBody})
	_ = connection
	if err != nil {
		writeDeploymentRepositoryError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, h.deploymentOperationResponse(operation))
}

func writeDeploymentRepositoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, deployment.ErrNotFound):
		writeError(w, http.StatusNotFound, "deployment resource not found")
	case errors.Is(err, deployment.ErrIdempotencyKeyRequired), errors.Is(err, deployment.ErrEventDedupeKeyRequired):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, deployment.ErrRevisionConflict):
		writeError(w, http.StatusConflict, "deployment was modified; retry")
	default:
		writeError(w, http.StatusInternalServerError, "deployment operation failed")
	}
}

func (h *Handler) CancelDeployment(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, false)
	if !ok {
		return
	}
	op, err := h.deploymentRepository().GetOperation(r.Context(), workspaceID, chi.URLParam(r, "operationId"))
	if errors.Is(err, deployment.ErrNotFound) {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load deployment")
		return
	}
	target, ok := h.loadDeploymentTarget(w, r, workspaceID, op.TargetID.String())
	if !ok {
		return
	}
	if target.Environment == "production" {
		if _, ok := h.requireWorkspaceRole(w, r, workspaceID, "workspace not found", "owner", "admin"); !ok {
			return
		}
	}
	if op.Status.IsTerminal() {
		writeJSON(w, http.StatusOK, h.deploymentOperationResponse(op))
		return
	}
	_, p, ok := h.deploymentProviderForTarget(w, r, workspaceID, target)
	if !ok {
		return
	}
	if !p.Capabilities().Cancel {
		writeError(w, http.StatusUnprocessableEntity, "provider does not support deployment cancellation")
		return
	}
	op.Status = deployment.StatusCancelled
	updated, err := h.deploymentRepository().UpdateOperation(r.Context(), op, op.Revision)
	if err != nil {
		writeDeploymentRepositoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.deploymentOperationResponse(updated))
}

func (h *Handler) PromoteDeployment(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	target, ok := h.loadDeploymentTarget(w, r, workspaceID, chi.URLParam(r, "targetId"))
	if !ok {
		return
	}
	connection, p, ok := h.deploymentProviderForTarget(w, r, workspaceID, target)
	if !ok {
		return
	}
	if !p.Capabilities().Promote {
		writeError(w, http.StatusUnprocessableEntity, "provider does not support promotion")
		return
	}
	if _, ok := p.(deployment.PromotionProvider); !ok {
		writeError(w, http.StatusUnprocessableEntity, "provider does not support promotion")
		return
	}
	var req deploymentPromotionRequest
	if !decodeDeploymentJSON(w, r, &req) {
		return
	}
	candidate, err := h.deploymentRepository().GetOperation(r.Context(), workspaceID, req.CandidateOperationID)
	if err != nil || candidate.TargetID != target.ID || candidate.ProviderOperationID == nil {
		writeError(w, http.StatusBadRequest, "candidate deployment is invalid")
		return
	}
	if strings.TrimSpace(req.ApprovalReference) == "" {
		writeError(w, http.StatusBadRequest, "approval_reference is required")
		return
	}
	operation, _, err := h.deploymentRepository().CreateOperation(r.Context(), deployment.CreateOperationInput{ID: uuid.New(), WorkspaceID: target.WorkspaceID, TargetID: target.ID, Action: "promote", IdempotencyKey: r.Header.Get("Idempotency-Key"), SourceRevision: candidate.SourceRevision, Environment: "production", OperationKind: "promote", ApprovalReference: req.ApprovalReference, Request: mustJSON(map[string]any{"candidate_operation_id": candidate.ID.String(), "environment": "production", "approval_reference": req.ApprovalReference})})
	_ = connection
	if err != nil {
		writeDeploymentRepositoryError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, h.deploymentOperationResponse(operation))
}

func (h *Handler) RollbackDeployment(w http.ResponseWriter, r *http.Request) {
	workspaceID, ok := h.deploymentWorkspace(w, r, true)
	if !ok {
		return
	}
	target, ok := h.loadDeploymentTarget(w, r, workspaceID, chi.URLParam(r, "targetId"))
	if !ok {
		return
	}
	_, p, ok := h.deploymentProviderForTarget(w, r, workspaceID, target)
	if !ok {
		return
	}
	if !p.Capabilities().Rollback {
		writeError(w, http.StatusUnprocessableEntity, "provider does not support rollback")
		return
	}
	if _, ok := p.(deployment.RollbackProvider); !ok {
		writeError(w, http.StatusUnprocessableEntity, "provider does not support rollback")
		return
	}
	var req deploymentRollbackRequest
	if !decodeDeploymentJSON(w, r, &req) {
		return
	}
	candidate, err := h.deploymentRepository().GetOperation(r.Context(), workspaceID, req.TargetOperationID)
	if err != nil || candidate.TargetID != target.ID || candidate.ProviderOperationID == nil {
		writeError(w, http.StatusBadRequest, "rollback deployment is invalid")
		return
	}
	if strings.TrimSpace(req.ApprovalReference) == "" {
		writeError(w, http.StatusBadRequest, "approval_reference is required")
		return
	}
	operation, _, err := h.deploymentRepository().CreateOperation(r.Context(), deployment.CreateOperationInput{ID: uuid.New(), WorkspaceID: target.WorkspaceID, TargetID: target.ID, Action: "rollback", IdempotencyKey: r.Header.Get("Idempotency-Key"), SourceRevision: candidate.SourceRevision, Environment: "production", OperationKind: "rollback", ApprovalReference: req.ApprovalReference, Request: mustJSON(map[string]any{"target_operation_id": candidate.ID.String(), "environment": "production", "approval_reference": req.ApprovalReference})})
	if err != nil {
		writeDeploymentRepositoryError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, h.deploymentOperationResponse(operation))
}

// HandleDeploymentWebhook processes inbound deployment provider webhooks (e.g. Vercel).
// It verifies provider-specific cryptographic signatures (e.g. HMAC-SHA1 for Vercel)
// using constant-time comparison before mutating any database state.
// Invalid or missing signatures return 401 Unauthorized or 400 Bad Request immediately.
func (h *Handler) HandleDeploymentWebhook(w http.ResponseWriter, r *http.Request) {
	connectionID := chi.URLParam(r, "connectionId")
	if _, ok := parseUUIDOrBadRequest(w, connectionID, "connection id"); !ok {
		return
	}

	workspaceID := chi.URLParam(r, "workspaceId")
	if workspaceID == "" {
		workspaceID = r.URL.Query().Get("workspace_id")
	}

	// Capped body read (1 MiB DoS cap)
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}

	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id required for deployment webhook")
		return
	}

	conn, err := h.deploymentRepository().GetProviderConnection(r.Context(), workspaceID, connectionID)
	if err != nil {
		writeError(w, http.StatusNotFound, "deployment connection not found")
		return
	}

	if !conn.Enabled {
		writeError(w, http.StatusForbidden, "deployment connection is disabled")
		return
	}

	creds, err := h.deploymentCredentials(conn)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "deployment credentials are not configured")
		return
	}
	defer deployment.ScrubBytes(creds.RawSecret)

	p, err := h.deploymentRegistry().Get(conn.Provider)
	if err != nil {
		writeError(w, http.StatusBadRequest, "unsupported deployment provider")
		return
	}
	if !p.Capabilities().Webhook {
		writeError(w, http.StatusBadRequest, "provider does not support webhooks")
		return
	}

	// Verify signature strictly before ANY database state mutation
	_, err = p.ParseWebhook(r.Context(), deployment.WebhookRequest{
		Headers:       r.Header,
		RawBody:       body,
		SigningSecret: creds.RawSecret,
	})
	if err != nil {
		if errors.Is(err, deployment.ErrWebhookSignatureMissing) || errors.Is(err, deployment.ErrWebhookTimestampMalformed) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, deployment.ErrWebhookSignatureInvalid) || errors.Is(err, deployment.ErrWebhookTimestampExpired) {
			writeError(w, http.StatusUnauthorized, "invalid webhook signature")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	gateway := &deployment.EventGateway{
		Repository: h.deploymentRepository(),
		Providers:  h.deploymentRegistry(),
		Find: func(ctx context.Context, wsID, providerName, provOpID string) (deployment.Operation, error) {
			ops, err := h.deploymentRepository().ListOperations(ctx, wsID, "")
			if err != nil {
				return deployment.Operation{}, err
			}
			for _, op := range ops {
				if op.ProviderOperationID != nil && *op.ProviderOperationID == provOpID {
					return op, nil
				}
			}
			return deployment.Operation{}, deployment.ErrNotFound
		},
	}

	res, err := gateway.Handle(r.Context(), conn.WorkspaceID.String(), conn.Provider, creds.RawSecret, r.Header, body)
	if err != nil {
		if errors.Is(err, deployment.ErrNotFound) {
			writeJSON(w, http.StatusOK, map[string]any{"status": "ignored", "reason": "operation not found"})
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to process deployment event")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"applied":   res.Applied,
		"duplicate": res.Duplicate,
		"event_id":  res.Event.ID.String(),
	})
}

