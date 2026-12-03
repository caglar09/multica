package workflowruntime

import (
	"encoding/json"
	"testing"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestEpicMemoryCheckpointCandidateRequiresBoundedCompletedEvidence(t *testing.T) {
	validContent, err := json.Marshal(map[string]any{
		"summary":              "The completed Epic established the service boundary.",
		"completed_node_keys":  []string{"api", "storage"},
		"decisions":            []string{"Use the existing service layer."},
		"architecture_choices": []string{"Keep storage behind the repository interface."},
		"open_risks":           []string{},
	})
	if err != nil {
		t.Fatal(err)
	}
	valid := projectorchestration.MemoryCandidate{
		CanonicalKey: "epic-checkpoint.foundation", Type: "memory_checkpoint",
		Subject: "Foundation Epic checkpoint", Content: validContent,
		Confidence: 0.9, Importance: 0.9,
	}
	wantNodes := []string{"api", "storage"}
	if err := validateEpicCheckpointCandidate(valid, "foundation", wantNodes); err != nil {
		t.Fatalf("valid checkpoint rejected: %v", err)
	}

	tests := []struct {
		name   string
		change func(*projectorchestration.MemoryCandidate)
	}{
		{name: "wrong type", change: func(c *projectorchestration.MemoryCandidate) { c.Type = "lesson" }},
		{name: "wrong epic binding", change: func(c *projectorchestration.MemoryCandidate) { c.CanonicalKey = "epic-checkpoint.other" }},
		{name: "missing summary", change: func(c *projectorchestration.MemoryCandidate) {
			c.Content = json.RawMessage(`{"completed_node_keys":["api"]}`)
		}},
		{name: "missing completed nodes", change: func(c *projectorchestration.MemoryCandidate) { c.Content = json.RawMessage(`{"summary":"summary"}`) }},
		{name: "unbound completed node", change: func(c *projectorchestration.MemoryCandidate) {
			c.Content = json.RawMessage(`{"summary":"summary","completed_node_keys":["api","storage","invented"]}`)
		}},
		{name: "omitted completed node", change: func(c *projectorchestration.MemoryCandidate) {
			c.Content = json.RawMessage(`{"summary":"summary","completed_node_keys":["api"]}`)
		}},
		{name: "oversized summary", change: func(c *projectorchestration.MemoryCandidate) {
			c.Content, _ = json.Marshal(map[string]any{"summary": string(make([]byte, 1601)), "completed_node_keys": []string{"api"}})
		}},
		{name: "low confidence", change: func(c *projectorchestration.MemoryCandidate) { c.Confidence = 0.69 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := valid
			test.change(&candidate)
			if err := validateEpicCheckpointCandidate(candidate, "foundation", wantNodes); err == nil {
				t.Fatal("invalid checkpoint was accepted")
			}
		})
	}
}

func TestDeterministicEpicCheckpointUsesOnlyCompletedNodeEvidence(t *testing.T) {
	evidence := epicCheckpointEvidence{
		EpicKey: "foundation", EpicTitle: "Foundation",
		CompletedNodes: []epicCheckpointNodeEvidence{
			{NodeKey: "api", Implementation: json.RawMessage(`{"decisions":["Use REST"],"architecture_choices":["Keep API stateless"],"risks":["Rate limiting"]}`)},
			{NodeKey: "storage", Implementation: json.RawMessage(`{"decisions":["Use REST","Use migrations"],"architecture_choices":["Keep API stateless"]}`)},
		},
	}
	candidate := deterministicEpicCheckpointCandidate(evidence)
	if err := validateEpicCheckpointCandidate(candidate, evidence.EpicKey, epicCheckpointNodeKeys(evidence.CompletedNodes)); err != nil {
		t.Fatalf("deterministic checkpoint is invalid: %v", err)
	}
	var content struct {
		Completed []string `json:"completed_node_keys"`
		Decisions []string `json:"decisions"`
		Risks     []string `json:"open_risks"`
	}
	if err := json.Unmarshal(candidate.Content, &content); err != nil {
		t.Fatal(err)
	}
	if len(content.Completed) != 2 || content.Completed[0] != "api" || content.Completed[1] != "storage" {
		t.Fatalf("checkpoint completed nodes = %#v", content.Completed)
	}
	if len(content.Decisions) != 2 || content.Decisions[0] != "Use REST" || content.Decisions[1] != "Use migrations" {
		t.Fatalf("checkpoint decisions = %#v, want deduplicated evidence", content.Decisions)
	}
	if len(content.Risks) != 1 || content.Risks[0] != "Rate limiting" {
		t.Fatalf("checkpoint risks = %#v", content.Risks)
	}
}
