package workflowruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/testutil"
)

// This exercises the production quality-gate and evidence producers against
// persisted task, review, runner, and change-set records. The test-created
// runner returns deterministic OCI-shaped evidence; it never starts a real OCI
// container or agent process.
func TestReviewedTaskEvidenceProducerSealsPersistedQAEvidence(t *testing.T) {
	fixture := newAutonomousDeploymentBridgeFixture(t)
	ctx := fixture.ctx
	store := projectorchestration.NewStore(fixture.pool)
	fixtures := testutil.New(fixture.pool, fixture.workspaceIDText, fixture.ownerID)

	spec := projectorchestration.ProjectSpecification{
		Goal: "Deliver one reviewed low-risk change", Summary: "Evidence producer integration fixture.",
		Requirements: []projectorchestration.SpecificationRequirement{{
			ID: "REQ-EVIDENCE-1", Text: "Implement the requested change.",
			Rationale: "The approved project scope requires this behavior.", Source: "approved brief",
		}}, DefinitionOfDone: []string{"An independent reviewer verifies the acceptance criterion."},
	}
	specRevision, err := store.CreateSpecificationRevision(ctx, fixture.workspaceID, fixture.projectID,
		"project_bootstrap", "evidence-producer-"+uuid.NewString(), spec, true)
	if err != nil {
		t.Fatalf("create specification revision: %v", err)
	}
	recordLocalSpecificationApprovalForRuntimeFixture(t, fixture, d2ParseUUID(t, specRevision.ID), specRevision.Revision)
	plan, err := store.PersistPlan(ctx, fixture.workspaceID, fixture.projectID, "evidence-producer-"+uuid.NewString(), "test", "", projectorchestration.Plan{
		Version: projectorchestration.CurrentPlanVersion, Goal: spec.Goal,
		Specification: spec.LegacySpecification(), SpecificationRevisionID: specRevision.ID,
		Policy: projectorchestration.DefaultPolicy(),
		Nodes: []projectorchestration.NodeSpec{
			{Key: "implement", Kind: projectorchestration.NodeImplementation, Title: "Implement change", RequirementIDs: []string{"REQ-EVIDENCE-1"}, AcceptanceCriteria: []string{"The requested behavior is implemented."}, Risk: projectorchestration.RiskLow, MaxAttempts: 1},
			{Key: "review", Kind: projectorchestration.NodeReview, Title: "Review change", RequirementIDs: []string{"REQ-EVIDENCE-1"}, AcceptanceCriteria: []string{"The requested behavior is implemented."}, Risk: projectorchestration.RiskLow, MaxAttempts: 1},
		},
		Edges: []projectorchestration.EdgeSpec{{From: "implement", To: "review", Type: projectorchestration.DependencyHard}},
	})
	if err != nil {
		t.Fatalf("persist plan: %v", err)
	}
	if plan.Status != "active" {
		approveCurrentProjectPlan(t, fixture.pool, ctx, fixture.workspaceID, fixture.projectID,
			d2ParseUUID(t, fixture.ownerID), fixture.ownerID, plan.PlanDigest)
	}
	var planID, implementationNodeID, reviewNodeID pgtype.UUID
	if err := fixture.pool.QueryRow(ctx, `SELECT id FROM autonomous_project_plan WHERE project_id=$1 AND revision=$2`, fixture.projectID, plan.Revision).Scan(&planID); err != nil {
		t.Fatalf("load plan ID: %v", err)
	}
	if err := fixture.pool.QueryRow(ctx, `SELECT id FROM autonomous_project_plan_node WHERE plan_id=$1 AND node_key='implement'`, planID).Scan(&implementationNodeID); err != nil {
		t.Fatalf("load implementation node: %v", err)
	}
	if err := fixture.pool.QueryRow(ctx, `SELECT id FROM autonomous_project_plan_node WHERE plan_id=$1 AND node_key='review'`, planID).Scan(&reviewNodeID); err != nil {
		t.Fatalf("load review node: %v", err)
	}

	runtimeID := fixtures.Runtime(t, "Evidence producer test runtime")
	fixtures.Cleanup(t, "DELETE FROM agent_runtime WHERE id=$1", d2ParseUUID(t, runtimeID))
	developerAgent := fixtures.Agent(t, "Evidence producer developer", runtimeID)
	reviewerAgent := fixtures.Agent(t, "Evidence producer independent reviewer", runtimeID)
	issueIDText := fixtures.Issue(t, "Evidence producer implementation", testutil.Cols{"project_id": fixture.projectIDText})
	reviewIssueIDText := fixtures.Issue(t, "Evidence producer review", testutil.Cols{"project_id": fixture.projectIDText})
	implementationTaskText := fixtures.Task(t, developerAgent, testutil.Cols{"issue_id": issueIDText, "runtime_id": runtimeID, "status": "completed"})
	reviewTaskText := fixtures.Task(t, reviewerAgent, testutil.Cols{"issue_id": reviewIssueIDText, "runtime_id": runtimeID, "status": "completed"})
	issueID, reviewIssueID := d2ParseUUID(t, issueIDText), d2ParseUUID(t, reviewIssueIDText)
	implementationTaskID, reviewTaskID := d2ParseUUID(t, implementationTaskText), d2ParseUUID(t, reviewTaskText)
	fixtures.Cleanup(t, "DELETE FROM agent_task_queue WHERE id=$1", implementationTaskID)
	fixtures.Cleanup(t, "DELETE FROM agent_task_queue WHERE id=$1", reviewTaskID)
	fixtures.Cleanup(t, "DELETE FROM issue WHERE id=$1", issueID)
	fixtures.Cleanup(t, "DELETE FROM issue WHERE id=$1", reviewIssueID)

	repo, worktree, _, baseSHA := newScenarioGitWorktrees(t)
	commitSHA := scenarioGit(t, worktree, "rev-parse", "HEAD")
	changedFiles := []string{"scenario.go"}
	diff := "+ implement the requested behavior\n"
	diffDigest := sha256.Sum256([]byte(diff))
	policyDigest := sha256.Sum256([]byte("approved write boundary"))
	guardrail := projectorchestration.GuardrailVerification{
		Passed: true, Violations: []string{}, BaseSHA: baseSHA, CommitSHA: commitSHA,
		ChangedFiles: changedFiles, DiffDigest: hex.EncodeToString(diffDigest[:]),
		PolicyDigest: hex.EncodeToString(policyDigest[:]),
	}
	handoff, _ := json.Marshal(map[string]any{
		"task_id": implementationTaskText, "agent_id": developerAgent, "issue_id": issueIDText,
		"spec_revision":   specRevision.Revision,
		"result":          map[string]any{"summary": "Implemented the requested behavior.", "changed_files": changedFiles, "commit_sha": commitSHA, "diff": diff},
		"guardrail_check": guardrail,
	})
	reviewResult, _ := json.Marshal(map[string]any{
		"verdict": "approved", "summary": "Independent review passed.", "goal_alignment_score": 95,
		"goal_alignment_rationale":      "The implementation directly satisfies the approved scope.",
		"requirement_attestations":      []string{"REQ-EVIDENCE-1"},
		"acceptance_criteria_checklist": []map[string]any{{"criterion": "The requested behavior is implemented.", "passed": true, "proof_ref": "reviewed patch"}},
		"findings":                      []any{},
	})
	for _, artifact := range []struct {
		nodeID pgtype.UUID
		kind   string
		body   []byte
	}{
		{implementationNodeID, "implementation_handoff", handoff},
		{reviewNodeID, "review", mustJSON(t, func() []byte {
			encoded, err := json.Marshal(map[string]any{"task_id": reviewTaskText, "result": json.RawMessage(reviewResult)})
			if err != nil {
				t.Fatalf("encode review artifact: %v", err)
			}
			return encoded
		}())},
	} {
		if _, err := fixture.pool.Exec(ctx, `
			INSERT INTO autonomous_project_artifact (workspace_id,project_id,plan_id,node_id,artifact_type,name,content,producer_agent_id,artifact_revision,status,valid)
			SELECT $1,$2,$3,$4,$5,$5,$6::jsonb,$7,n.spec_revision,'active',TRUE FROM autonomous_project_plan_node n WHERE n.id=$4
		`, fixture.workspaceID, fixture.projectID, planID, artifact.nodeID, artifact.kind, artifact.body, d2ParseUUID(t, developerAgent)); err != nil {
			t.Fatalf("persist %s artifact: %v", artifact.kind, err)
		}
	}
	if _, err := fixture.pool.Exec(ctx, `
		UPDATE autonomous_project_plan_node SET materialized_issue_id=$2,status='running',evidence_gate_enforced=TRUE WHERE id=$1
	`, implementationNodeID, issueID); err != nil {
		t.Fatalf("mark implementation as running: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `
		UPDATE autonomous_project_plan_node SET materialized_issue_id=$2,status='completed' WHERE id=$1
	`, reviewNodeID, reviewIssueID); err != nil {
		t.Fatalf("complete independent review node: %v", err)
	}
	gateEvidence, _ := json.Marshal(map[string]any{
		"policy_requirement": true, "deterministic": true,
	})
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO autonomous_project_quality_gate_run (workspace_id,project_id,plan_id,node_id,gate_type,status,required,evidence,executed_command,exit_code,worktree_path,commit_sha,runner_type)
		VALUES ($1,$2,$3,$4,'unit_test','pending',TRUE,$5::jsonb,NULL,NULL,NULL,NULL,NULL)
	`, fixture.workspaceID, fixture.projectID, planID, implementationNodeID, gateEvidence); err != nil {
		t.Fatalf("seed deterministic runner requirement: %v", err)
	}
	changeSetID := pgtype.UUID{Bytes: [16]byte(uuid.New()), Valid: true}
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO autonomous_project_change_set (id,workspace_id,project_id,plan_id,node_id,issue_id,source_task_id,source_agent_id,base_sha,branch_name,worktree_path,repo_path,commit_sha,integration_branch,merge_status,ready_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'task/evidence-producer',$10,$11,$12,'develop','ready',now())
	`, changeSetID, fixture.workspaceID, fixture.projectID, planID, implementationNodeID, issueID, implementationTaskID, d2ParseUUID(t, developerAgent), baseSHA, worktree, repo, commitSHA); err != nil {
		t.Fatalf("persist merge candidate: %v", err)
	}
	qualityRunner := &scenarioQualityGateRunner{}
	runtime := &Runtime{pool: fixture.pool, projectStore: store, qualityGateRunner: qualityRunner}
	qualityContext := nodeQualityContext{
		WorkspaceID: fixture.workspaceID, ProjectID: fixture.projectID, PlanID: planID,
		NodeID: implementationNodeID, IssueID: issueID, NodeKey: "implement",
		Kind: projectorchestration.NodeImplementation, Risk: projectorchestration.RiskLow,
		Policy: plan.Plan.Policy,
	}
	if err := runtime.runDeterministicGate(ctx, qualityContext, implementationTaskText, "unit_test", map[string]any{
		"result": map[string]any{"summary": "Implemented the requested behavior."},
	}); err != nil {
		t.Fatalf("run persisted task commit through deterministic quality adapter: %v", err)
	}
	if len(qualityRunner.commits) != 1 || qualityRunner.commits[0] != commitSHA {
		t.Fatalf("quality runner commits = %v, want the recorded task commit %s", qualityRunner.commits, commitSHA)
	}
	var gateStatus, gateCommit, gateRunner string
	var persistedGateEvidence []byte
	if err := fixture.pool.QueryRow(ctx, `
		SELECT status,commit_sha,runner_type,evidence
		FROM autonomous_project_quality_gate_run
		WHERE workspace_id=$1 AND project_id=$2 AND node_id=$3 AND gate_type='unit_test' AND required=TRUE
		ORDER BY created_at DESC LIMIT 1
	`, fixture.workspaceID, fixture.projectID, implementationNodeID).Scan(&gateStatus, &gateCommit, &gateRunner, &persistedGateEvidence); err != nil {
		t.Fatalf("load persisted deterministic quality result: %v", err)
	}
	if gateStatus != "passed" || gateCommit != commitSHA || gateRunner != "daemon_oci" || !json.Valid(persistedGateEvidence) {
		t.Fatalf("persisted deterministic quality result = status:%q commit:%q runner:%q", gateStatus, gateCommit, gateRunner)
	}
	candidates, err := store.ListMergeReviewCandidates(ctx, fixture.workspaceID, fixture.projectID)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("persisted QA records produce candidates=%d err=%v", len(candidates), err)
	}
	canQueue, err := runtime.sealReviewedTaskEvidence(ctx, candidates[0], reviewTaskID)
	if err != nil || !canQueue {
		t.Fatalf("persisted evidence producer: can_queue=%v err=%v", canQueue, err)
	}
	var evidenceDigest string
	var evidenceRaw []byte
	if err := fixture.pool.QueryRow(ctx, `SELECT evidence_digest,evidence_bundle FROM autonomous_project_plan_node WHERE id=$1`, implementationNodeID).Scan(&evidenceDigest, &evidenceRaw); err != nil {
		t.Fatalf("load sealed evidence: %v", err)
	}
	if evidenceDigest == "" || len(evidenceRaw) == 0 {
		t.Fatal("producer did not persist a sealed evidence bundle")
	}
	queued, err := store.EnqueueReviewedChangeSet(ctx, candidates[0], reviewTaskID)
	if err != nil || !queued {
		t.Fatalf("enqueue evidence-sealed candidate: queued=%v err=%v", queued, err)
	}
}
