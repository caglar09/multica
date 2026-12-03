package projectorchestration

import "testing"

func TestSealTaskEvidenceRequiresIndependentQAAndPassingGates(t *testing.T) {
	bundle := TaskEvidenceBundle{
		NodeID: "node-1", NodeKey: "feature", IssueID: "issue-1", PlanRevision: 1, SpecRevision: 1,
		RequirementIDs:   []string{"REQ-001"},
		DeveloperHandoff: DeveloperEvidence{AgentID: "dev", CommitSHA: "0123456789012345678901234567890123456789", ChangedFiles: []string{"apps/web/page.tsx"}},
		DeterministicGates: []DeterministicGateProof{
			{GateType: "unit_test", Status: "passed", RunnerEvidenceVerified: true},
		},
		IndependentQAVerdict: QAVerificationProof{ReviewerAgentID: "qa", Verdict: "approved", GoalAlignmentScore: 90, RequirementAttestations: []string{"REQ-001"}, CriteriaChecklist: []CriterionCheck{{Criterion: "page loads", Passed: true}}},
		GuardrailCheck: GuardrailVerification{Passed: true, BaseSHA: "1123456789012345678901234567890123456789",
			CommitSHA: "2123456789012345678901234567890123456789", ChangedFiles: []string{"apps/web/page.tsx"},
			DiffDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", PolicyDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},
	}
	if err := ValidateTaskEvidence(bundle); err != nil {
		t.Fatalf("valid evidence rejected: %v", err)
	}
	bundle.IndependentQAVerdict.ReviewerAgentID = "dev"
	if err := ValidateTaskEvidence(bundle); err == nil {
		t.Fatal("developer self-review was accepted")
	}
	bundle.IndependentQAVerdict.ReviewerAgentID = "qa"
	bundle.DeterministicGates[0].RunnerEvidenceVerified = false
	if err := ValidateTaskEvidence(bundle); err == nil {
		t.Fatal("unverified runner evidence was accepted")
	}
	bundle.DeterministicGates[0].RunnerEvidenceVerified = true
	bundle.IndependentQAVerdict.CriteriaChecklist[0].Passed = false
	if err := ValidateTaskEvidence(bundle); err == nil {
		t.Fatal("failed acceptance criterion was accepted")
	}
}

func TestRequiresHumanReviewByRiskAndDiff(t *testing.T) {
	if RequiresHumanReview(RiskLow, false, NodeImplementation, 3, 120) {
		t.Fatal("small low-risk implementation unexpectedly requires human review")
	}
	if !RequiresHumanReview(RiskLow, false, NodeImplementation, 4, 0) || !RequiresHumanReview(RiskLow, false, NodeMigration, 1, 1) {
		t.Fatal("large or migration change bypassed human review")
	}
}
