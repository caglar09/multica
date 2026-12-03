package projectorchestration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestAdaptiveTaskEvidenceGateDBBacked(t *testing.T) {
	t.Run("low risk seals with system ledger and completes", func(t *testing.T) {
		fixture := newWave3ChangeFixtureWithApprovedSpecification(t)
		nodeID, planRevision, specRevision := startEvidenceGateNode(t, fixture)
		bundle := validEvidenceBundle(fixture, nodeID, planRevision, specRevision, 1)
		digest, requiresHuman := recordEvidenceFixture(t, fixture, nodeID, bundle)
		if requiresHuman {
			t.Fatal("small low-risk task unexpectedly required human review")
		}
		assertCompletionGate(t, fixture.ctx, fixture.pool, nodeID, true)
		var eventCount int
		if err := fixture.pool.QueryRow(fixture.ctx, `
			SELECT count(*) FROM autonomous_project_approval_event
			WHERE workspace_id=$1 AND project_id=$2 AND subject_type='task_deliverable'
			  AND subject_id=$3 AND subject_digest=$4 AND actor_type='system'
			  AND policy_ref='qa_verified_low_risk_auto_merge'
		`, fixture.workspaceID, fixture.projectID, nodeID.String(), digest).Scan(&eventCount); err != nil {
			t.Fatalf("query automatic approval ledger: %v", err)
		}
		if eventCount != 1 {
			t.Fatalf("automatic task approval rows = %d, want 1", eventCount)
		}
	})

	t.Run("large change waits for digest-bound human approval", func(t *testing.T) {
		fixture := newWave3ChangeFixtureWithApprovedSpecification(t)
		nodeID, planRevision, specRevision := startEvidenceGateNode(t, fixture)
		bundle := validEvidenceBundle(fixture, nodeID, planRevision, specRevision, 4)
		digest, requiresHuman := recordEvidenceFixture(t, fixture, nodeID, bundle)
		if !requiresHuman {
			t.Fatal("large change did not require human review")
		}
		assertCompletionGate(t, fixture.ctx, fixture.pool, nodeID, false)
		actorID := pgtype.UUID{Bytes: uuid.New(), Valid: true}
		var idempotencyKey string
		idempotencyKey = "task-deliverable:" + nodeID.String() + ":" + digest + ":approved"
		tx, err := fixture.pool.Begin(fixture.ctx)
		if err != nil {
			t.Fatalf("begin human deliverable approval: %v", err)
		}
		defer tx.Rollback(fixture.ctx)
		if err := RecordApprovalTx(fixture.ctx, tx, ApprovalEvent{
			WorkspaceID: fixture.workspaceID, ProjectID: fixture.projectID,
			IdempotencyKey: idempotencyKey, SubjectType: "task_deliverable", SubjectID: nodeID.String(),
			SubjectRevision: pgtype.Int8{Int64: planRevision, Valid: true}, SubjectDigest: digest,
			Decision: "approved", ActorType: "human", ActorID: actorID, ActorDisplay: actorID.String(),
			Rationale: "Reviewed current task evidence", SourceEndpoint: "/test/task-deliverable", Origin: "local",
		}); err != nil {
			t.Fatalf("record human approval: %v", err)
		}
		if err := tx.Commit(fixture.ctx); err != nil {
			t.Fatalf("commit human approval: %v", err)
		}
		assertCompletionGate(t, fixture.ctx, fixture.pool, nodeID, true)
	})
}

func startEvidenceGateNode(t *testing.T, fixture wave3ChangeFixture) (pgtype.UUID, int64, int64) {
	t.Helper()
	var nodeID pgtype.UUID
	var planRevision, specRevision int64
	if err := fixture.pool.QueryRow(fixture.ctx, `
		SELECT n.id, p.revision, r.revision
		FROM autonomous_project_plan_node n
		JOIN autonomous_project_plan p ON p.id=n.plan_id
		JOIN autonomous_project_specification_revision r ON r.id=p.specification_revision_id
		WHERE p.id=$1::uuid AND n.node_key='implementation'
	`, fixture.initialPlan.ID).Scan(&nodeID, &planRevision, &specRevision); err != nil {
		t.Fatalf("load evidence gate node: %v", err)
	}
	if _, err := fixture.pool.Exec(fixture.ctx, `
		UPDATE autonomous_project_plan_node SET status='running'
		WHERE id=$1 AND evidence_gate_enforced=TRUE
	`, nodeID); err != nil {
		t.Fatalf("start evidence-gated task: %v", err)
	}
	return nodeID, planRevision, specRevision
}

func validEvidenceBundle(fixture wave3ChangeFixture, nodeID pgtype.UUID, planRevision, specRevision int64, changedFiles int) TaskEvidenceBundle {
	files := make([]string, changedFiles)
	for i := range files {
		files[i] = "packages/core/file-" + string(rune('a'+i)) + ".ts"
	}
	commitSHA := "0123456789012345678901234567890123456789"
	diff := "+verified evidence"
	diffDigest := sha256.Sum256([]byte(diff))
	policyDigest := sha256.Sum256([]byte("approved project write policy"))
	return TaskEvidenceBundle{
		NodeID: nodeID.String(), NodeKey: "implementation", IssueID: fixture.issueID,
		PlanRevision: planRevision, SpecRevision: specRevision, RequirementIDs: []string{"REQ-1"},
		DeveloperHandoff: DeveloperEvidence{
			AgentID: uuid.NewString(), CommitSHA: commitSHA,
			WorktreeBranch: "task/evidence", ChangedFiles: files, DiffLines: 5, DiffStat: "small test diff",
			DiffPatch: diff, Summary: "Implement the requested capability",
		},
		DeterministicGates: []DeterministicGateProof{{
			GateType: "unit_test", RunnerType: "daemon_oci", ExecutedCommand: "go test ./internal/example",
			Status: "passed", ExitCode: 0, DurationMs: 10, RunnerEvidenceVerified: true,
		}},
		IndependentQAVerdict: QAVerificationProof{
			ReviewerAgentID: uuid.NewString(), Verdict: "approved", GoalAlignmentScore: 90,
			RequirementAttestations: []string{"REQ-1"},
			CriteriaChecklist:       []CriterionCheck{{Criterion: "The capability works", Passed: true, ProofRef: "independent test review"}},
		},
		GuardrailCheck: GuardrailVerification{
			Passed: true, Violations: []string{},
			BaseSHA: "1111111111111111111111111111111111111111", CommitSHA: commitSHA,
			ChangedFiles: append([]string(nil), files...), DiffDigest: hex.EncodeToString(diffDigest[:]),
			PolicyDigest: hex.EncodeToString(policyDigest[:]),
		},
	}
}

func recordEvidenceFixture(t *testing.T, fixture wave3ChangeFixture, nodeID pgtype.UUID, bundle TaskEvidenceBundle) (string, bool) {
	t.Helper()
	tx, err := fixture.pool.Begin(fixture.ctx)
	if err != nil {
		t.Fatalf("begin task evidence seal: %v", err)
	}
	defer tx.Rollback(fixture.ctx)
	digest, requiresHuman, err := RecordTaskEvidenceTx(fixture.ctx, tx, fixture.workspaceID, fixture.projectID, nodeID, bundle)
	if err != nil {
		t.Fatalf("record task evidence: %v", err)
	}
	if err := tx.Commit(fixture.ctx); err != nil {
		t.Fatalf("commit task evidence seal: %v", err)
	}
	return digest, requiresHuman
}

func assertCompletionGate(t *testing.T, ctx context.Context, pool interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, nodeID pgtype.UUID, wantAllowed bool) {
	t.Helper()
	_, err := pool.Exec(ctx, `UPDATE autonomous_project_plan_node SET status='completed' WHERE id=$1`, nodeID)
	if (err == nil) != wantAllowed {
		t.Fatalf("complete gated node allowed=%v, err=%v; want allowed=%v", err == nil, err, wantAllowed)
	}
}
