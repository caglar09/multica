package daemon

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestAddProjectGuardrailProofOverwritesAgentSuppliedProof(t *testing.T) {
	proof := projectorchestration.GuardrailVerification{
		Passed: true, Violations: []string{}, BaseSHA: strings.Repeat("a", 40), CommitSHA: strings.Repeat("b", 40),
		ChangedFiles: []string{"server/file.go"}, DiffDigest: strings.Repeat("c", 64), PolicyDigest: strings.Repeat("d", 64),
	}
	output, err := addProjectGuardrailProof(`{"summary":"done","guardrail_check":{"passed":false}}`, proof)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Summary   string                                     `json:"summary"`
		Guardrail projectorchestration.GuardrailVerification `json:"guardrail_check"`
	}
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Summary != "done" || !decoded.Guardrail.Passed || decoded.Guardrail.PolicyDigest != proof.PolicyDigest {
		t.Fatalf("daemon proof was not attached: %+v", decoded)
	}
}

func TestAddProjectGuardrailProofRequiresStructuredHandoff(t *testing.T) {
	proof := projectorchestration.GuardrailVerification{Passed: true, BaseSHA: "base", CommitSHA: "commit", DiffDigest: strings.Repeat("a", 64), PolicyDigest: strings.Repeat("b", 64)}
	if _, err := addProjectGuardrailProof("plain text", proof); err == nil {
		t.Fatal("expected non-object handoff rejection")
	}
	proof.Passed = false
	if _, err := addProjectGuardrailProof(`{"summary":"done"}`, proof); err == nil {
		t.Fatal("expected failed proof rejection")
	}
}
