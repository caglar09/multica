package daemon

import (
	"encoding/json"
	"errors"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func addProjectGuardrailProof(output string, proof projectorchestration.GuardrailVerification) (string, error) {
	if !proof.Passed || proof.BaseSHA == "" || proof.CommitSHA == "" || proof.DiffDigest == "" || proof.PolicyDigest == "" {
		return "", errors.New("successful guardrail proof must bind a commit diff")
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal([]byte(output), &payload); err != nil || payload == nil {
		return "", errors.New("project implementation handoff must be a JSON object")
	}
	proofRaw, err := json.Marshal(proof)
	if err != nil {
		return "", err
	}
	payload["guardrail_check"] = proofRaw
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
