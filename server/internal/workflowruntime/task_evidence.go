package workflowruntime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/util"
)

type implementationArtifactPayload struct {
	TaskID         string                                      `json:"task_id"`
	AgentID        string                                      `json:"agent_id"`
	IssueID        string                                      `json:"issue_id"`
	SpecRevision   int64                                       `json:"spec_revision"`
	Result         json.RawMessage                             `json:"result"`
	GuardrailCheck *projectorchestration.GuardrailVerification `json:"guardrail_check"`
}

// sealReviewedTaskEvidence builds a deliverable bundle only from persisted
// implementation, reviewer, and deterministic-runner records. Missing or
// stale proof leaves the candidate out of the merge queue.
func (r *Runtime) sealReviewedTaskEvidence(ctx context.Context, candidate projectorchestration.MergeReviewCandidate, reviewTaskID pgtype.UUID) (bool, error) {
	if r == nil || r.pool == nil || !reviewTaskID.Valid {
		return false, errors.New("task evidence runtime or reviewer identity is missing")
	}
	var nodeStatus, nodeKey string
	var evidenceDigest string
	var humanReviewRequired, evidenceGateEnforced bool
	var planRevision, specRevision int64
	err := r.pool.QueryRow(ctx, `
		SELECT n.status, n.node_key, COALESCE(n.evidence_digest,''),
		       n.human_review_required, n.evidence_gate_enforced, p.revision, sr.revision
		FROM autonomous_project_plan_node n
	JOIN autonomous_project_plan p ON p.id=n.plan_id
	JOIN autonomous_project_specification_revision sr ON sr.id=p.specification_revision_id
	WHERE n.id=$1 AND n.workspace_id=$2 AND n.project_id=$3 AND n.materialized_issue_id=$4
	`, candidate.NodeID, candidate.WorkspaceID, candidate.ProjectID, candidate.IssueID).Scan(
		&nodeStatus, &nodeKey, &evidenceDigest, &humanReviewRequired, &evidenceGateEnforced, &planRevision, &specRevision,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load reviewed task evidence target: %w", err)
	}
	if !evidenceGateEnforced {
		return true, nil
	}
	if evidenceDigest != "" {
		var digestCurrent, approved bool
		if err := r.pool.QueryRow(ctx, `
			SELECT evidence_digest=autonomous_project_node_evidence_digest(id),
			       autonomous_project_node_has_deliverable_approval(id)
			FROM autonomous_project_plan_node WHERE id=$1
		`, candidate.NodeID).Scan(&digestCurrent, &approved); err != nil {
			return false, fmt.Errorf("verify existing task evidence seal: %w", err)
		}
		return digestCurrent && approved && (!humanReviewRequired || nodeStatus == "ready"), nil
	}
	if nodeStatus != "running" && nodeStatus != "verification" {
		return false, nil
	}

	var implementationRaw []byte
	err = r.pool.QueryRow(ctx, `
		SELECT content FROM autonomous_project_artifact
		WHERE workspace_id=$1 AND project_id=$2 AND plan_id=$3 AND node_id=$4
		  AND artifact_type='implementation_handoff' AND status='active' AND valid=TRUE
		  AND artifact_revision=$5 AND content->>'task_id'=$6
		ORDER BY created_at DESC, id DESC LIMIT 1
	`, candidate.WorkspaceID, candidate.ProjectID, candidate.PlanID, candidate.NodeID,
		candidate.SpecRevision, util.UUIDToString(candidate.SourceTaskID)).Scan(&implementationRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load implementation evidence: %w", err)
	}
	var implementation implementationArtifactPayload
	if err := json.Unmarshal(implementationRaw, &implementation); err != nil || len(implementation.Result) == 0 || implementation.GuardrailCheck == nil || !implementation.GuardrailCheck.Passed {
		return false, nil
	}
	var handoff implementationHandoffOutput
	if err := json.Unmarshal(implementation.Result, &handoff); err != nil {
		return false, nil
	}
	if implementation.TaskID != util.UUIDToString(candidate.SourceTaskID) ||
		implementation.IssueID != util.UUIDToString(candidate.IssueID) ||
		implementation.AgentID == "" || implementation.SpecRevision != specRevision ||
		!strings.EqualFold(handoff.CommitSHA, candidate.CommitSHA) || len(handoff.ChangedFiles) == 0 {
		return false, nil
	}
	if len(handoff.Diff) > 64*1024 {
		return false, nil
	}
	verdict, err := parseReviewVerdict(candidate.ReviewResult)
	if err != nil || verdict.Verdict != "approved" || verdict.GoalAlignmentScore == nil {
		return false, nil
	}
	var reviewerAgentID string
	if err := r.pool.QueryRow(ctx, `SELECT agent_id::text FROM agent_task_queue WHERE id=$1 AND status='completed'`, reviewTaskID).Scan(&reviewerAgentID); err != nil {
		return false, nil
	}

	var requirementJSON, criteriaJSON []byte
	if err := r.pool.QueryRow(ctx, `
		SELECT requirement_ids, acceptance_criteria FROM autonomous_project_plan_node
		WHERE id=$1 AND workspace_id=$2 AND project_id=$3
	`, candidate.NodeID, candidate.WorkspaceID, candidate.ProjectID).Scan(&requirementJSON, &criteriaJSON); err != nil {
		return false, fmt.Errorf("load canonical task requirements: %w", err)
	}
	var requirementIDs []string
	var criteria []string
	if json.Unmarshal(requirementJSON, &requirementIDs) != nil || json.Unmarshal(criteriaJSON, &criteria) != nil ||
		!sameEvidenceStringSet(requirementIDs, verdict.RequirementAttestations) || !sameCriteria(criteria, verdict.CriteriaChecklist) {
		return false, nil
	}

	gates, ready, err := r.loadVerifiedTaskGates(ctx, candidate)
	if err != nil || !ready {
		return false, err
	}
	diffLines := strings.Count(handoff.Diff, "\n")
	bundle := projectorchestration.TaskEvidenceBundle{
		NodeID: util.UUIDToString(candidate.NodeID), NodeKey: nodeKey, IssueID: util.UUIDToString(candidate.IssueID),
		PlanRevision: planRevision, SpecRevision: specRevision, RequirementIDs: requirementIDs,
		DeveloperHandoff: projectorchestration.DeveloperEvidence{
			AgentID: implementation.AgentID, CommitSHA: strings.ToLower(handoff.CommitSHA), WorktreeBranch: candidate.BranchName,
			ChangedFiles: handoff.ChangedFiles, DiffLines: diffLines, DiffStat: fmt.Sprintf("%d files, %d lines", len(handoff.ChangedFiles), diffLines),
			DiffPatch: handoff.Diff, Summary: handoff.Summary,
		}, DeterministicGates: gates,
		IndependentQAVerdict: projectorchestration.QAVerificationProof{
			ReviewerAgentID: reviewerAgentID, Verdict: verdict.Verdict, GoalAlignmentScore: *verdict.GoalAlignmentScore,
			RequirementAttestations: verdict.RequirementAttestations, CriteriaChecklist: verdict.CriteriaChecklist,
		},
		GuardrailCheck: *implementation.GuardrailCheck,
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin task evidence seal: %w", err)
	}
	defer tx.Rollback(ctx)
	_, requiresHuman, err := projectorchestration.RecordTaskEvidenceTx(ctx, tx, candidate.WorkspaceID, candidate.ProjectID, candidate.NodeID, bundle)
	if err != nil {
		return false, fmt.Errorf("validate and seal task evidence: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit task evidence seal: %w", err)
	}
	return !requiresHuman, nil
}

func (r *Runtime) loadVerifiedTaskGates(ctx context.Context, candidate projectorchestration.MergeReviewCandidate) ([]projectorchestration.DeterministicGateProof, bool, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (gate_type) gate_type, status, COALESCE(executed_command,''),
		       COALESCE(exit_code,-1), COALESCE(worktree_path,''), COALESCE(commit_sha,''),
		       COALESCE(runner_type,''), evidence
		FROM autonomous_project_quality_gate_run
		WHERE workspace_id=$1 AND project_id=$2 AND plan_id=$3 AND node_id=$4
		  AND required=TRUE AND evidence->>'policy_requirement'='true'
		  AND evidence->>'deterministic'='true'
		ORDER BY gate_type, updated_at DESC, id DESC
	`, candidate.WorkspaceID, candidate.ProjectID, candidate.PlanID, candidate.NodeID)
	if err != nil {
		return nil, false, fmt.Errorf("load deterministic task quality gates: %w", err)
	}
	defer rows.Close()
	gates := make([]projectorchestration.DeterministicGateProof, 0)
	unitTestPassed := false
	for rows.Next() {
		var gateType, status, command, worktree, commit, runner string
		var exitCode int
		var evidenceRaw []byte
		if err := rows.Scan(&gateType, &status, &command, &exitCode, &worktree, &commit, &runner, &evidenceRaw); err != nil {
			return nil, false, fmt.Errorf("scan deterministic task gate: %w", err)
		}
		if status != "passed" || exitCode != 0 || command == "" ||
			worktree != candidate.WorktreePath || !strings.EqualFold(commit, candidate.CommitSHA) ||
			(runner != "daemon_oci" && runner != "webhook_oci") {
			return nil, false, nil
		}
		var evidence struct {
			Runner json.RawMessage `json:"runner_evidence"`
		}
		if json.Unmarshal(evidenceRaw, &evidence) != nil || len(evidence.Runner) == 0 {
			return nil, false, nil
		}
		var proof struct {
			TaskID                    string `json:"task_id"`
			GateType                  string `json:"gate_type"`
			CommitSHA                 string `json:"commit_sha"`
			WorktreePath              string `json:"worktree_path"`
			ExecutedCommand           string `json:"executed_command"`
			RunnerType                string `json:"runner_type"`
			ArtifactDigest            string `json:"artifact_digest"`
			ExitCode                  int    `json:"exit_code"`
			DurationMs                int64  `json:"duration_ms"`
			Stdout                    string `json:"stdout"`
			Stderr                    string `json:"stderr"`
			RemoteAttestationVerified bool   `json:"remote_attestation_verified"`
		}
		if json.Unmarshal(evidence.Runner, &proof) != nil ||
			proof.TaskID != util.UUIDToString(candidate.SourceTaskID) || proof.GateType != gateType ||
			!strings.EqualFold(proof.CommitSHA, candidate.CommitSHA) || proof.WorktreePath != candidate.WorktreePath ||
			proof.ExecutedCommand != command || proof.RunnerType != runner || proof.ExitCode != 0 ||
			len(proof.ArtifactDigest) != sha256.Size*2 || !isHexDigest(proof.ArtifactDigest) ||
			(runner == "webhook_oci" && !proof.RemoteAttestationVerified) {
			return nil, false, nil
		}
		gates = append(gates, projectorchestration.DeterministicGateProof{
			GateType: gateType, RunnerType: runner, ExecutedCommand: command, Status: status,
			ExitCode: exitCode, DurationMs: proof.DurationMs,
			StdoutExcerpt: truncateEvidence(proof.Stdout, 512), StderrExcerpt: truncateEvidence(proof.Stderr, 512),
			RunnerEvidenceVerified: true,
		})
		unitTestPassed = unitTestPassed || gateType == "unit_test"
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("iterate deterministic task quality gates: %w", err)
	}
	return gates, unitTestPassed, nil
}

func sameEvidenceStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	set := make(map[string]int, len(left))
	for _, value := range left {
		set[value]++
	}
	for _, value := range right {
		set[value]--
	}
	for _, count := range set {
		if count != 0 {
			return false
		}
	}
	return true
}

func sameCriteria(canonical []string, checks []projectorchestration.CriterionCheck) bool {
	if len(canonical) == 0 || len(canonical) != len(checks) {
		return false
	}
	left := append([]string(nil), canonical...)
	right := make([]string, 0, len(checks))
	for _, check := range checks {
		if !check.Passed {
			return false
		}
		right = append(right, check.Criterion)
	}
	return sameEvidenceStringSet(left, right)
}

func isHexDigest(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func truncateEvidence(value string, max int) string {
	if len(value) > max {
		return value[:max]
	}
	return value
}
