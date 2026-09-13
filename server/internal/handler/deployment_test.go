package handler

import (
	"encoding/json"
	"testing"
)

func TestDeploymentConfigRedactsNestedSecrets(t *testing.T) {
	got := deploymentConfig(json.RawMessage(`{"team_id":"team-1","environment_variables":{"API_KEY":"do-not-return"},"nested":[{"token":"also-do-not-return"}]}`))
	var value map[string]any
	if err := json.Unmarshal(got, &value); err != nil {
		t.Fatal(err)
	}
	if value["team_id"] != "team-1" {
		t.Fatalf("safe config lost non-sensitive value: %#v", value)
	}
	if value["environment_variables"].(map[string]any)["API_KEY"] != "[REDACTED]" {
		t.Fatalf("environment variable was not redacted: %#v", value)
	}
	if value["nested"].([]any)[0].(map[string]any)["token"] != "[REDACTED]" {
		t.Fatalf("nested token was not redacted: %#v", value)
	}
}
