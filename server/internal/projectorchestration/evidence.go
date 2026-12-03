package projectorchestration

import (
	"errors"
	"fmt"
	"regexp"
)

type DeveloperEvidence struct {
	AgentID        string   `json:"agent_id"`
	CommitSHA      string   `json:"commit_sha"`
	WorktreeBranch string   `json:"worktree_branch"`
	ChangedFiles   []string `json:"changed_files"`
	DiffLines      int      `json:"diff_lines"`
	DiffStat       string   `json:"diff_stat"`
	DiffPatch      string   `json:"diff_patch,omitempty"`
	Summary        string   `json:"summary"`
}

type DeterministicGateProof struct {
	GateType               string `json:"gate_type"`
	RunnerType             string `json:"runner_type"`
	ExecutedCommand        string `json:"executed_command"`
	Status                 string `json:"status"`
	ExitCode               int    `json:"exit_code"`
	DurationMs             int64  `json:"duration_ms"`
	StdoutExcerpt          string `json:"stdout_excerpt,omitempty"`
	StderrExcerpt          string `json:"stderr_excerpt,omitempty"`
	RunnerEvidenceVerified bool   `json:"runner_evidence_verified"`
}

type CriterionCheck struct {
	Criterion string `json:"criterion"`
	Passed    bool   `json:"passed"`
	ProofRef  string `json:"proof_ref,omitempty"`
}

type QAVerificationProof struct {
	ReviewerAgentID         string           `json:"reviewer_agent_id"`
	Verdict                 string           `json:"verdict"`
	GoalAlignmentScore      int              `json:"goal_alignment_score"`
	RequirementAttestations []string         `json:"requirement_attestations"`
	CriteriaChecklist       []CriterionCheck `json:"criteria_checklist"`
	Screenshots             []string         `json:"screenshots,omitempty"`
	PlaywrightTraceRef      string           `json:"playwright_trace_ref,omitempty"`
}

type GuardrailVerification struct {
	Passed       bool     `json:"passed"`
	Violations   []string `json:"violations,omitempty"`
	BaseSHA      string   `json:"base_sha,omitempty"`
	CommitSHA    string   `json:"commit_sha,omitempty"`
	ChangedFiles []string `json:"changed_files,omitempty"`
	DiffDigest   string   `json:"diff_digest,omitempty"`
	PolicyDigest string   `json:"policy_digest,omitempty"`
}

type TaskEvidenceBundle struct {
	NodeID               string                   `json:"node_id"`
	NodeKey              string                   `json:"node_key"`
	IssueID              string                   `json:"issue_id"`
	PlanRevision         int64                    `json:"plan_revision"`
	SpecRevision         int64                    `json:"spec_revision"`
	RequirementIDs       []string                 `json:"requirement_ids"`
	DeveloperHandoff     DeveloperEvidence        `json:"developer_handoff"`
	DeterministicGates   []DeterministicGateProof `json:"deterministic_gates"`
	IndependentQAVerdict QAVerificationProof      `json:"independent_qa_verdict"`
	GuardrailCheck       GuardrailVerification    `json:"guardrail_check"`
	EvidenceDigest       string                   `json:"evidence_digest,omitempty"`
}

var commitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)
var evidenceSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func ValidateTaskEvidence(bundle TaskEvidenceBundle) error {
	if bundle.NodeID == "" || bundle.NodeKey == "" || bundle.IssueID == "" || bundle.PlanRevision <= 0 || bundle.SpecRevision <= 0 ||
		bundle.DeveloperHandoff.AgentID == "" || !commitSHA.MatchString(bundle.DeveloperHandoff.CommitSHA) ||
		len(bundle.DeveloperHandoff.ChangedFiles) == 0 || bundle.DeveloperHandoff.DiffLines < 0 || len(bundle.DeveloperHandoff.DiffPatch) > 64*1024 ||
		bundle.IndependentQAVerdict.ReviewerAgentID == "" || bundle.IndependentQAVerdict.ReviewerAgentID == bundle.DeveloperHandoff.AgentID ||
		bundle.IndependentQAVerdict.Verdict != "approved" || bundle.IndependentQAVerdict.GoalAlignmentScore < 80 || bundle.IndependentQAVerdict.GoalAlignmentScore > 100 ||
		!bundle.GuardrailCheck.Passed || !commitSHA.MatchString(bundle.GuardrailCheck.BaseSHA) || !commitSHA.MatchString(bundle.GuardrailCheck.CommitSHA) ||
		!evidenceSHA256.MatchString(bundle.GuardrailCheck.DiffDigest) || !evidenceSHA256.MatchString(bundle.GuardrailCheck.PolicyDigest) ||
		len(bundle.GuardrailCheck.ChangedFiles) == 0 || len(bundle.RequirementIDs) == 0 {
		return errors.New("task evidence bundle is incomplete or invalid")
	}
	if len(bundle.DeterministicGates) == 0 {
		return errors.New("task evidence bundle has no deterministic gates")
	}
	passedGates := make(map[string]bool, len(bundle.DeterministicGates))
	for _, gate := range bundle.DeterministicGates {
		if gate.GateType == "" || gate.Status != "passed" || gate.ExitCode != 0 || !gate.RunnerEvidenceVerified || gate.DurationMs < 0 {
			return fmt.Errorf("deterministic gate %q is not proven passed", gate.GateType)
		}
		passedGates[gate.GateType] = true
	}
	if !passedGates["unit_test"] {
		return errors.New("required deterministic gate \"unit_test\" is missing")
	}
	attested := make(map[string]bool, len(bundle.IndependentQAVerdict.RequirementAttestations))
	for _, id := range bundle.IndependentQAVerdict.RequirementAttestations {
		attested[id] = true
	}
	for _, id := range bundle.RequirementIDs {
		if !attested[id] {
			return fmt.Errorf("requirement %q has no independent QA attestation", id)
		}
	}
	if len(bundle.IndependentQAVerdict.CriteriaChecklist) == 0 {
		return errors.New("task evidence has no acceptance criteria checklist")
	}
	for _, criterion := range bundle.IndependentQAVerdict.CriteriaChecklist {
		if criterion.Criterion == "" || !criterion.Passed {
			return errors.New("task evidence includes an unverified acceptance criterion")
		}
	}
	return nil
}

func RequiresHumanReview(risk RiskLevel, isEpic bool, kind NodeKind, changedFiles, diffLines int) bool {
	return isEpic || risk != RiskLow || kind == NodeMigration || kind == NodeDeploy || changedFiles > 3 || diffLines > 120
}
