package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/testutil"
)

func TestMergeQueueRequiresCurrentLinkedReviewAndUnitEvidence(t *testing.T) {
	if testPool == nil || testHandler == nil {
		t.Skip("database not available")
	}
	project := createProjectPermissionTestProject(t, "autonomous merge queue evidence project")
	ctx := context.Background()
	workspaceID, projectID := parseUUID(testWorkspaceID), parseUUID(project.ID)
	store := projectorchestration.NewStore(testPool)
	projectSpec := projectorchestration.ProjectSpecification{
		Goal: "Merge reviewed change", Summary: "Implement and review one change.",
		Requirements: []projectorchestration.SpecificationRequirement{{
			ID: "REQ-MERGE-1", Text: "Implement the reviewed change.",
			Rationale: "The project scope requires this implementation.", Source: "brief",
		}},
		DefinitionOfDone: []string{"Implementation is independently reviewed."},
	}
	specificationRevision, err := store.CreateSpecificationRevision(ctx, workspaceID, projectID,
		"project_bootstrap", "merge-queue-test-"+uuid.NewString(), projectSpec, true)
	if err != nil {
		t.Fatalf("create current specification revision: %v", err)
	}
	approveProjectSpecificationFixture(t, project.ID, specificationRevision)
	specificationRevisionID := parseUUID(specificationRevision.ID)
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		purgeApprovalEventsForProject(t, projectID)
		if _, err := testPool.Exec(cleanupCtx, `DELETE FROM autonomous_project_change_set WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID); err != nil {
			t.Errorf("clean project change sets: %v", err)
		}
		if err := store.CleanupProject(cleanupCtx, workspaceID, projectID); err != nil {
			t.Errorf("clean project orchestration rows: %v", err)
		}
		for _, statement := range []string{
			`DELETE FROM autonomous_project_specification_head WHERE workspace_id=$1 AND project_id=$2`,
			`DELETE FROM autonomous_project_specification_revision WHERE workspace_id=$1 AND project_id=$2`,
			`DELETE FROM autonomous_project_control WHERE workspace_id=$1 AND project_id=$2`,
		} {
			if _, err := testPool.Exec(cleanupCtx, statement, workspaceID, projectID); err != nil {
				t.Errorf("clean specification and control rows: %v", err)
			}
		}
	})

	plan, err := store.PersistPlan(ctx, workspaceID, projectID, "merge-queue-test", "test-planner", "",
		projectorchestration.Plan{
			Version:                 projectorchestration.CurrentPlanVersion,
			Goal:                    "Merge reviewed change",
			Specification:           projectSpec.LegacySpecification(),
			SpecificationRevisionID: specificationRevisionID.String(),
			Policy:                  projectorchestration.DefaultPolicy(),
			Nodes: []projectorchestration.NodeSpec{
				{Key: "arch", Kind: projectorchestration.NodeArchitecture, Title: "Architecture", Risk: projectorchestration.RiskLow, MaxAttempts: 2},
				{Key: "implement", Kind: projectorchestration.NodeImplementation, Title: "Implementation", RequirementIDs: []string{"REQ-MERGE-1"}, AcceptanceCriteria: []string{"Implement the reviewed change."}, Risk: projectorchestration.RiskLow, MaxAttempts: 2},
				{Key: "review", Kind: projectorchestration.NodeReview, Title: "Independent review", RequirementIDs: []string{"REQ-MERGE-1"}, AcceptanceCriteria: []string{"Independently review the change."}, Risk: projectorchestration.RiskLow, MaxAttempts: 2},
			},
			Edges: []projectorchestration.EdgeSpec{
				{From: "arch", To: "implement", Type: projectorchestration.DependencyHard},
				{From: "implement", To: "review", Type: projectorchestration.DependencyHard},
			},
		})
	if err != nil {
		t.Fatalf("persist merge queue plan: %v", err)
	}
	approveProjectPlanFixture(t, project.ID, plan)
	runtimeID := dbfx.Runtime(t, "merge queue evidence runtime")
	agentID := dbfx.Agent(t, "merge queue evidence agent", runtimeID)
	implementationIssueID := dbfx.Issue(t, "Merge queue implementation", testutil.Cols{"project_id": project.ID})
	reviewIssueID := dbfx.Issue(t, "Merge queue review", testutil.Cols{"project_id": project.ID})
	implementationTaskID := dbfx.Task(t, agentID, testutil.Cols{"issue_id": implementationIssueID, "runtime_id": runtimeID, "status": "completed"})
	reviewTaskID := dbfx.Task(t, agentID, testutil.Cols{"issue_id": reviewIssueID, "runtime_id": runtimeID, "status": "completed"})
	implementationIssue, reviewIssue := parseUUID(implementationIssueID), parseUUID(reviewIssueID)
	if _, err := testPool.Exec(ctx, `
		UPDATE autonomous_project_plan_node
		SET materialized_issue_id=CASE node_key WHEN 'implement' THEN $3::uuid ELSE $4::uuid END,
		    status='running'
		WHERE plan_id=$1 AND project_id=$2 AND node_key IN ('implement','review')
	`, parseUUID(plan.ID), projectID, implementationIssue, reviewIssue); err != nil {
		t.Fatalf("bind completed implementation and review nodes: %v", err)
	}
	commitSHA, worktreePath, repoPath := strings.Repeat("a", 40), "/tmp/task-worktree", "/tmp/repo"
	insertArtifact := func(nodeKey, artifactType string, content map[string]any) pgtype.UUID {
		t.Helper()
		encoded, err := json.Marshal(content)
		if err != nil {
			t.Fatal(err)
		}
		var artifactID pgtype.UUID
		if err := testPool.QueryRow(ctx, `
			INSERT INTO autonomous_project_artifact (
				workspace_id, project_id, plan_id, node_id, artifact_type, name,
				content, producer_agent_id, artifact_revision, status, valid
			)
			SELECT $1, $2, $3, n.id, $4, $5, $6::jsonb, $7, n.spec_revision, 'active', TRUE
			FROM autonomous_project_plan_node n
			WHERE n.plan_id=$3 AND n.project_id=$2 AND n.node_key=$8
			RETURNING id
		`, workspaceID, projectID, parseUUID(plan.ID), artifactType, artifactType, encoded,
			parseUUID(agentID), nodeKey).Scan(&artifactID); err != nil {
			t.Fatalf("insert %s artifact: %v", artifactType, err)
		}
		return artifactID
	}
	implementationHandoff := map[string]any{
		"task_id": implementationTaskID, "agent_id": agentID, "issue_id": implementationIssueID,
		"spec_revision": 1,
		"result": map[string]any{
			"summary": "Implement the reviewed change.", "changed_files": []string{"packages/core/feature.ts"},
			"commit_sha": commitSHA, "diff": "+ verified feature\n",
		},
		"guardrail_check": map[string]any{
			"passed": true, "violations": []string{}, "base_sha": strings.Repeat("b", 40),
			"commit_sha": commitSHA, "changed_files": []string{"packages/core/feature.ts"},
			"diff_digest": strings.Repeat("c", 64), "policy_digest": strings.Repeat("d", 64),
		},
	}
	insertArtifact("implement", "implementation_handoff", implementationHandoff)
	reviewResult := map[string]any{
		"verdict": "approved", "findings": []any{}, "summary": "No blocking findings.",
		"goal_alignment_score": 95, "requirement_attestations": []string{"REQ-MERGE-1"},
		"acceptance_criteria_checklist": []map[string]any{{"criterion": "Implement the reviewed change.", "passed": true, "proof_ref": "reviewed output"}},
	}
	reviewArtifactID := insertArtifact("review", "review", map[string]any{
		"task_id": reviewTaskID, "result": reviewResult,
	})
	unitEvidence, err := json.Marshal(map[string]any{
		"policy_requirement": true,
		"source_task_id":     implementationTaskID,
		"runner_evidence": map[string]any{
			"task_id": implementationTaskID, "commit_sha": commitSHA,
			"worktree_path": worktreePath, "exit_code": 0,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_quality_gate_run (
			workspace_id, project_id, plan_id, node_id, gate_type, status, required,
			evidence, executed_command, exit_code, worktree_path, commit_sha, runner_type
		)
		SELECT $1, $2, $3, n.id, 'unit_test', 'passed', TRUE, $4::jsonb,
		       'go test ./...', 0, $5, $6, 'daemon_oci'
		FROM autonomous_project_plan_node n
		WHERE n.plan_id=$3 AND n.project_id=$2 AND n.node_key='implement'
	`, workspaceID, projectID, parseUUID(plan.ID), unitEvidence, worktreePath, commitSHA); err != nil {
		t.Fatalf("insert current deterministic unit evidence: %v", err)
	}
	sealTaskEvidence := func(nodeKey, issueID, taskID, developerAgentID, reviewerAgentID, criterion string) {
		t.Helper()
		var nodeID pgtype.UUID
		var planRevision, specRevision int64
		if err := testPool.QueryRow(ctx, `
			SELECT n.id, p.revision, r.revision
			FROM autonomous_project_plan_node n
			JOIN autonomous_project_plan p ON p.id=n.plan_id
			JOIN autonomous_project_specification_revision r ON r.id=p.specification_revision_id
			WHERE n.plan_id=$1 AND n.node_key=$2
		`, parseUUID(plan.ID), nodeKey).Scan(&nodeID, &planRevision, &specRevision); err != nil {
			t.Fatalf("load %s evidence target: %v", nodeKey, err)
		}
		diff := "+ verified feature\n"
		diffDigest := sha256.Sum256([]byte(diff))
		policyDigest := sha256.Sum256([]byte("approved write boundary"))
		bundle := projectorchestration.TaskEvidenceBundle{
			NodeID: nodeID.String(), NodeKey: nodeKey, IssueID: issueID,
			PlanRevision: planRevision, SpecRevision: specRevision, RequirementIDs: []string{"REQ-MERGE-1"},
			DeveloperHandoff: projectorchestration.DeveloperEvidence{
				AgentID: developerAgentID, CommitSHA: commitSHA, WorktreeBranch: "task/merge-queue-test",
				ChangedFiles: []string{"packages/core/feature.ts"}, DiffLines: 1, DiffStat: "1 file, 1 line",
				DiffPatch: diff, Summary: "Implement the reviewed change.",
			},
			DeterministicGates: []projectorchestration.DeterministicGateProof{{
				GateType: "unit_test", RunnerType: "daemon_oci", ExecutedCommand: "go test ./...",
				Status: "passed", ExitCode: 0, DurationMs: 12, RunnerEvidenceVerified: true,
			}},
			IndependentQAVerdict: projectorchestration.QAVerificationProof{
				ReviewerAgentID: reviewerAgentID, Verdict: "approved", GoalAlignmentScore: 95,
				RequirementAttestations: []string{"REQ-MERGE-1"},
				CriteriaChecklist: []projectorchestration.CriterionCheck{{Criterion: criterion, Passed: true, ProofRef: "reviewed output"}},
			},
			GuardrailCheck: projectorchestration.GuardrailVerification{
				Passed: true, Violations: []string{}, BaseSHA: strings.Repeat("b", 40), CommitSHA: commitSHA,
				ChangedFiles: []string{"packages/core/feature.ts"}, DiffDigest: hex.EncodeToString(diffDigest[:]),
				PolicyDigest: hex.EncodeToString(policyDigest[:]),
			},
		}
		tx, err := testPool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin %s evidence seal: %v", nodeKey, err)
		}
		defer tx.Rollback(ctx)
		if _, requiresHuman, err := projectorchestration.RecordTaskEvidenceTx(ctx, tx, workspaceID, projectID, nodeID, bundle); err != nil || requiresHuman {
			t.Fatalf("seal %s task evidence: requires_human=%v err=%v", nodeKey, requiresHuman, err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("commit %s evidence seal: %v", nodeKey, err)
		}
		if _, err := testPool.Exec(ctx, `UPDATE autonomous_project_plan_node SET status='completed' WHERE id=$1`, nodeID); err != nil {
			t.Fatalf("complete evidence-sealed %s node: %v", nodeKey, err)
		}
	}
	sealTaskEvidence("implement", implementationIssueID, implementationTaskID, agentID, agentID+"-qa", "Implement the reviewed change.")
	sealTaskEvidence("review", reviewIssueID, reviewTaskID, agentID+"-review", agentID, "Independently review the change.")
	changeSetID := pgtype.UUID{Valid: true, Bytes: [16]byte{11}}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_change_set (
			id, workspace_id, project_id, plan_id, node_id, issue_id, source_task_id,
			source_agent_id, base_sha, branch_name, worktree_path, repo_path,
			commit_sha, merge_status, ready_at
		) SELECT $1, $2, $3, $4, n.id, $5, $6, $7, $8, 'task/merge-queue-test',
		         $9, $10, $11, 'ready', now()
		  FROM autonomous_project_plan_node n
		 WHERE n.plan_id=$4 AND n.project_id=$3 AND n.node_key='implement'
	`, changeSetID, workspaceID, projectID, parseUUID(plan.ID), implementationIssue,
		parseUUID(implementationTaskID), parseUUID(agentID), strings.Repeat("b", 40), worktreePath, repoPath, commitSHA); err != nil {
		t.Fatalf("insert reviewed change set: %v", err)
	}

	candidates, err := store.ListMergeReviewCandidates(ctx, workspaceID, projectID)
	if err != nil {
		t.Fatalf("list eligible merge candidates: %v", err)
	}
	if len(candidates) != 1 || candidates[0].ChangeSetID != changeSetID || candidates[0].ReviewArtifactID != reviewArtifactID {
		t.Fatalf("merge candidates = %+v, want the implementation linked to its completed review node", candidates)
	}
	candidate := candidates[0]
	rejectedReviewResult := map[string]any{
		"verdict": "changes_requested", "summary": "Blocking finding.",
		"findings": []any{map[string]any{"blocking": true}},
	}
	rejectedReviewJSON, err := json.Marshal(rejectedReviewResult)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `
		UPDATE autonomous_project_artifact
		SET content=jsonb_set(content, '{result}', $2::jsonb)
		WHERE id=$1
	`, reviewArtifactID, rejectedReviewJSON); err != nil {
		t.Fatalf("replace review with a newer requested change: %v", err)
	}
	rejectedCandidates, err := store.ListMergeReviewCandidates(ctx, workspaceID, projectID)
	if err != nil {
		t.Fatalf("list candidates after review changes: %v", err)
	}
	if len(rejectedCandidates) != 0 {
		t.Fatalf("non-approved review candidates = %+v, want none", rejectedCandidates)
	}
	candidate.ReviewResult = rejectedReviewJSON
	queued, err := store.EnqueueReviewedChangeSet(ctx, candidate, parseUUID(reviewTaskID))
	if err != nil || queued {
		t.Fatalf("enqueue changes-requested review = %v, error = %v", queued, err)
	}
	approvedReviewJSON, err := json.Marshal(reviewResult)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `
		UPDATE autonomous_project_artifact
		SET content=jsonb_set(content, '{result}', $2::jsonb)
		WHERE id=$1
	`, reviewArtifactID, approvedReviewJSON); err != nil {
		t.Fatalf("restore approved review artifact: %v", err)
	}
	queued, err = store.EnqueueReviewedChangeSet(ctx, candidates[0], parseUUID(reviewTaskID))
	if err != nil || !queued {
		t.Fatalf("enqueue explicitly approved current review = %v, error = %v", queued, err)
	}
	var mergeStatus string
	var approvedReviewTaskID pgtype.UUID
	var mergeEvidence []byte
	if err := testPool.QueryRow(ctx, `
		SELECT merge_status, approved_review_task_id, merge_evidence
		FROM autonomous_project_change_set WHERE id=$1
	`, changeSetID).Scan(&mergeStatus, &approvedReviewTaskID, &mergeEvidence); err != nil {
		t.Fatalf("read queued change set: %v", err)
	}
	var evidence map[string]any
	if err := json.Unmarshal(mergeEvidence, &evidence); err != nil {
		t.Fatalf("decode merge evidence: %v", err)
	}
	if mergeStatus != "queued" || approvedReviewTaskID.String() != reviewTaskID || evidence["approval_verdict"] != "approved" {
		t.Fatalf("queued change set status=%q review_task=%q evidence=%v", mergeStatus, approvedReviewTaskID.String(), evidence)
	}
	if _, err := testPool.Exec(ctx, `
		UPDATE autonomous_project_change_set
		SET merge_status='merging', merge_attempt=100,
		    merge_evidence=merge_evidence || '{"phase":"verifying"}'::jsonb
		WHERE id=$1
	`, changeSetID); err != nil {
		t.Fatalf("seed exhausted interrupted merge: %v", err)
	}
	result, err := projectorchestration.NewMergeQueue(store, projectorchestration.NewDaemonQualityGateRunner()).ProcessNext(ctx, workspaceID, projectID)
	if err != nil || result.Status != "integration_failed" {
		t.Fatalf("exhausted merge result=%+v, error=%v; want visible integration_failed", result, err)
	}
	var exhaustedStatus, lastError string
	var exhaustedEvidence []byte
	if err := testPool.QueryRow(ctx, `
		SELECT merge_status, last_error, merge_evidence
		FROM autonomous_project_change_set WHERE id=$1
	`, changeSetID).Scan(&exhaustedStatus, &lastError, &exhaustedEvidence); err != nil {
		t.Fatalf("read exhausted merge state: %v", err)
	}
	var terminalEvidence map[string]any
	if err := json.Unmarshal(exhaustedEvidence, &terminalEvidence); err != nil {
		t.Fatalf("decode exhausted merge evidence: %v", err)
	}
	if exhaustedStatus != "integration_failed" || !strings.Contains(lastError, "retry limit exhausted") || terminalEvidence["phase"] != "integration_failed" {
		t.Fatalf("exhausted merge status=%q last_error=%q evidence=%v", exhaustedStatus, lastError, terminalEvidence)
	}
}
