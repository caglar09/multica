package projectorchestration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
)

func RecordTaskEvidenceTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID, nodeID pgtype.UUID, bundle TaskEvidenceBundle) (string, bool, error) {
	if tx == nil || !workspaceID.Valid || !projectID.Valid || !nodeID.Valid {
		return "", false, errors.New("task evidence requires a transaction and valid project node")
	}
	if err := ValidateTaskEvidence(bundle); err != nil {
		return "", false, err
	}
	bundleNodeID, err := util.ParseUUID(bundle.NodeID)
	if err != nil || !bundleNodeID.Valid || bundleNodeID != nodeID {
		return "", false, errors.New("task evidence node does not match its target")
	}
	bundleIssueID, err := util.ParseUUID(bundle.IssueID)
	if err != nil || !bundleIssueID.Valid {
		return "", false, errors.New("task evidence issue ID is invalid")
	}
	seen := make(map[string]bool, len(bundle.RequirementIDs))
	for _, id := range bundle.RequirementIDs {
		if id == "" || seen[id] {
			return "", false, errors.New("task evidence requirement IDs must be unique and non-empty")
		}
		seen[id] = true
	}
	encoded, err := json.Marshal(bundle)
	if err != nil {
		return "", false, fmt.Errorf("encode task evidence bundle: %w", err)
	}
	var nodeKey, nodeKind, risk, status string
	var isEpic bool
	var evidenceGateEnforced bool
	var planRevision, specRevision int64
	var materializedIssueID pgtype.UUID
	var requirementIDsJSON []byte
	err = tx.QueryRow(ctx, `
		SELECT n.node_key, n.kind, n.risk_level, n.is_epic, n.status, n.evidence_gate_enforced,
		       n.materialized_issue_id, n.requirement_ids, p.revision, r.revision
		FROM autonomous_project_plan_node n
		JOIN autonomous_project_plan p ON p.id = n.plan_id
		JOIN autonomous_project_specification_revision r ON r.id = p.specification_revision_id
		WHERE n.id = $1 AND n.workspace_id = $2 AND n.project_id = $3
		  AND p.status = 'active' AND p.approved_at IS NOT NULL
		  AND p.plan_digest = autonomous_project_plan_digest(p.id)
		FOR UPDATE OF n
	`, nodeID, workspaceID, projectID).Scan(
		&nodeKey, &nodeKind, &risk, &isEpic, &status, &evidenceGateEnforced, &materializedIssueID,
		&requirementIDsJSON, &planRevision, &specRevision,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, errors.New("task evidence target is not part of the current approved plan")
	}
	if err != nil {
		return "", false, fmt.Errorf("load task evidence target: %w", err)
	}
	if !evidenceGateEnforced {
		return "", false, errors.New("task evidence gate is disabled for migration-time in-flight work")
	}
	if status != "running" && status != "verification" {
		return "", false, errors.New("task evidence target is not awaiting verification")
	}
	if !materializedIssueID.Valid || materializedIssueID != bundleIssueID || bundle.NodeKey != nodeKey || bundle.PlanRevision != planRevision || bundle.SpecRevision != specRevision {
		return "", false, errors.New("task evidence does not match the current issue, plan, or specification revision")
	}
	var storedRequirementIDs []string
	if err := json.Unmarshal(requirementIDsJSON, &storedRequirementIDs); err != nil {
		return "", false, fmt.Errorf("decode task requirements: %w", err)
	}
	if !sameStringSet(storedRequirementIDs, bundle.RequirementIDs) {
		return "", false, errors.New("task evidence requirement IDs do not match the plan node")
	}
	requiresHuman := RequiresHumanReview(RiskLevel(risk), isEpic, NodeKind(nodeKind), len(bundle.DeveloperHandoff.ChangedFiles), bundle.DeveloperHandoff.DiffLines)
	tag, err := tx.Exec(ctx, `
		UPDATE autonomous_project_plan_node
		SET evidence_bundle = $4::jsonb, evidence_digest = NULL,
		    human_review_required = $5, updated_at = now()
		WHERE id = $1 AND workspace_id = $2 AND project_id = $3
		  AND status IN ('running', 'verification') AND evidence_digest IS NULL
	`, nodeID, workspaceID, projectID, encoded, requiresHuman)
	if err != nil {
		return "", false, fmt.Errorf("store task evidence bundle: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return "", false, errors.New("task evidence target changed during validation")
	}
	var digest string
	if err := tx.QueryRow(ctx, `SELECT autonomous_project_node_evidence_digest($1)`, nodeID).Scan(&digest); err != nil {
		return "", false, fmt.Errorf("calculate task evidence digest: %w", err)
	}
	status = "ready"
	if requiresHuman {
		status = "awaiting_human_review"
	}
	if _, err := tx.Exec(ctx, `
		UPDATE autonomous_project_plan_node
		SET evidence_digest = $2, status = $3, ready_at = CASE WHEN $3 = 'ready' THEN now() ELSE ready_at END,
		    updated_at = now()
		WHERE id = $1 AND workspace_id = $4 AND project_id = $5
	`, nodeID, digest, status, workspaceID, projectID); err != nil {
		return "", false, fmt.Errorf("seal task evidence: %w", err)
	}
	if !requiresHuman {
		policyRef := "qa_verified_low_risk_auto_merge"
		if err := RecordApprovalTx(ctx, tx, ApprovalEvent{
			WorkspaceID: workspaceID, ProjectID: projectID,
			IdempotencyKey: "task-deliverable:" + util.UUIDToString(nodeID) + ":" + digest + ":approved",
			SubjectType:    "task_deliverable", SubjectID: util.UUIDToString(nodeID),
			SubjectRevision: pgtype.Int8{Int64: planRevision, Valid: true}, SubjectDigest: digest,
			Decision: "approved", ActorType: "system", ActorDisplay: "Autonomous low-risk policy",
			PolicyRef: &policyRef, Rationale: "Independent QA and deterministic evidence passed the low-risk policy",
			SourceEndpoint: "workflowruntime.task_evidence", Origin: "local",
		}); err != nil {
			return "", false, fmt.Errorf("record low-risk task deliverable approval: %w", err)
		}
	}
	return digest, requiresHuman, nil
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	counts := make(map[string]int, len(a))
	for _, value := range a {
		counts[value]++
	}
	for _, value := range b {
		counts[value]--
	}
	for _, count := range counts {
		if count != 0 {
			return false
		}
	}
	return true
}
