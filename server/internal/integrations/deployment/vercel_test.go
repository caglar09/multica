package deployment

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	core "github.com/multica-ai/multica/server/internal/deployment"
)

func TestVercelProviderValidatesTeamAndListsScopedProjects(t *testing.T) {
	var projectQuery url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatalf("authorization = %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/v2/teams":
			json.NewEncoder(w).Encode(map[string]any{"teams": []any{map[string]any{"id": "team_123", "name": "Acme", "slug": "acme"}}})
		case "/v9/projects":
			projectQuery = r.URL.Query()
			json.NewEncoder(w).Encode(map[string]any{"projects": []any{map[string]any{"id": "prj_1", "name": "web", "framework": "nextjs", "link": map[string]any{"productionBranch": "main"}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	provider := NewVercelProvider(server.URL)
	creds := core.ConnectionCredentials{Config: json.RawMessage(`{"team_id":"team_123"}`), RawSecret: []byte("test-token")}
	info, err := provider.ValidateConnection(context.Background(), creds)
	if err != nil {
		t.Fatalf("ValidateConnection: %v", err)
	}
	if info.ScopeID != "team_123" || info.ScopeName != "Acme" {
		t.Fatalf("scope info = %+v", info)
	}
	targets, err := provider.ListTargets(context.Background(), core.ProviderConnection{Config: creds.Config}, creds)
	if err != nil {
		t.Fatalf("ListTargets: %v", err)
	}
	if len(targets) != 1 || targets[0].ExternalID != "prj_1" || targets[0].DefaultBranch != "main" {
		t.Fatalf("targets = %+v", targets)
	}
	if projectQuery.Get("teamId") != "team_123" {
		t.Fatalf("teamId query = %q", projectQuery.Get("teamId"))
	}
}

func TestVercelProviderCreateRequiresConfirmationAndValidConfig(t *testing.T) {
	var createCalled bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/user":
			json.NewEncoder(w).Encode(map[string]any{"user": map[string]string{"id": "user_1", "username": "owner", "name": "Owner"}})
		case "/v10/projects":
			createCalled = true
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if body["name"] != "my-app" || body["framework"] != "nextjs" || body["rootDirectory"] != "apps/web" || body["buildCommand"] != "pnpm build" {
				t.Fatalf("create body = %#v", body)
			}
			json.NewEncoder(w).Encode(map[string]any{"id": "prj_new", "name": "my-app", "framework": "nextjs"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider := NewVercelProvider(server.URL)
	conn := core.ProviderConnection{}
	creds := core.ConnectionCredentials{RawSecret: []byte("test-token")}

	_, err := provider.CreateTarget(context.Background(), conn, creds, core.CreateTargetRequest{Name: "my-app"})
	if err != ErrVercelConfirmationRequired || createCalled {
		t.Fatalf("unconfirmed create err=%v called=%v", err, createCalled)
	}
	_, err = provider.CreateTarget(context.Background(), conn, creds, core.CreateTargetRequest{Name: "my app", Confirmed: true})
	if err != ErrVercelProjectName || createCalled {
		t.Fatalf("invalid-name create err=%v called=%v", err, createCalled)
	}
	_, err = provider.CreateTarget(context.Background(), conn, creds, core.CreateTargetRequest{Name: "my-app", Confirmed: true, Config: json.RawMessage(`{"rootDirectory":"../secret"}`)})
	if !strings.Contains(err.Error(), ErrVercelTargetConfig.Error()) || createCalled {
		t.Fatalf("invalid-config create err=%v called=%v", err, createCalled)
	}
	target, err := provider.CreateTarget(context.Background(), conn, creds, core.CreateTargetRequest{
		Name: "my-app", Confirmed: true, Framework: "nextjs", RootDirectory: "apps/web", BuildCommand: "pnpm build",
	})
	if err != nil || target.ExternalID != "prj_new" || !createCalled {
		t.Fatalf("created target=%+v err=%v called=%v", target, err, createCalled)
	}
}
