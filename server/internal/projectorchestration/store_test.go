package projectorchestration

import (
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/util"
)

func TestRefreshReadyAllowsReviewOfVerificationWithCurrentReadyChangeSet(t *testing.T) {
	for _, testCase := range []struct {
		name              string
		dependencyType    string
		requiredArtifact  string
		successorKind     string
		handoffMode       string
		changeSetStatus   string
		qualityGateStatus string
		gateCommitSHA     string
		wantReady         bool
	}{
		{name: "current ready hard dependency", dependencyType: "hard", changeSetStatus: "ready", qualityGateStatus: "passed", wantReady: true},
		{name: "current ready artifact dependency", dependencyType: "artifact", requiredArtifact: "implementation_handoff", changeSetStatus: "ready", qualityGateStatus: "passed", wantReady: true},
		{name: "change set not ready", dependencyType: "hard", changeSetStatus: "changes_requested", qualityGateStatus: "passed"},
		{name: "quality gate not ready", dependencyType: "hard", changeSetStatus: "ready", qualityGateStatus: "failed"},
		{name: "quality gate commit mismatch", dependencyType: "hard", changeSetStatus: "ready", qualityGateStatus: "passed", gateCommitSHA: "different-commit"},
		{name: "missing current handoff", dependencyType: "hard", handoffMode: "missing", changeSetStatus: "ready", qualityGateStatus: "passed"},
		{name: "invalid current handoff", dependencyType: "hard", handoffMode: "invalid", changeSetStatus: "ready", qualityGateStatus: "passed"},
		{name: "artifact dependency requires different type", dependencyType: "artifact", requiredArtifact: "review", changeSetStatus: "ready", qualityGateStatus: "passed"},
		{name: "non-review successor", dependencyType: "hard", successorKind: "qa", changeSetStatus: "ready", qualityGateStatus: "passed"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newWave3ChangeFixtureWithApprovedSpecification(t)
			var nodeID string
			var specRevision int64
			if err := fixture.pool.QueryRow(fixture.ctx, `
				SELECT id::text, spec_revision
				FROM autonomous_project_plan_node
				WHERE plan_id=$1::uuid AND node_key='implementation'
			`, fixture.initialPlan.ID).Scan(&nodeID, &specRevision); err != nil {
				t.Fatalf("load implementation plan node: %v", err)
			}
			if _, err := fixture.pool.Exec(fixture.ctx, `
				UPDATE autonomous_project_plan_node SET status='verification'
				WHERE id=$1::uuid
			`, nodeID); err != nil {
				t.Fatalf("set implementation node to verification: %v", err)
			}
			if _, err := fixture.pool.Exec(fixture.ctx, `
				UPDATE autonomous_project_plan_edge
				SET dependency_type=$2, required_artifact_type=NULLIF($3,'')
				WHERE plan_id=$1::uuid AND from_node_key='implementation' AND to_node_key='review'
			`, fixture.initialPlan.ID, testCase.dependencyType, testCase.requiredArtifact); err != nil {
				t.Fatalf("set review dependency type: %v", err)
			}
			if _, err := fixture.pool.Exec(fixture.ctx, `
				UPDATE autonomous_project_plan
				SET plan_digest=autonomous_project_plan_digest(id), approved_at=now(), approved_by='wave3 fixture human'
				WHERE id=$1::uuid
			`, fixture.initialPlan.ID); err != nil {
				t.Fatalf("refresh mutated plan digest: %v", err)
			}

			base := testutil.New(fixture.pool, util.UUIDToString(fixture.workspaceID), fixture.userID)
			runtimeID := base.Runtime(t, "verification review test runtime")
			agentID := base.Agent(t, "verification review test agent", runtimeID)
			taskID := base.Task(t, agentID, testutil.Cols{
				"issue_id":   fixture.issueID,
				"runtime_id": runtimeID,
				"status":     "completed",
			})
			const commitSHA = "reviewable-verification-commit"
			const worktreePath = "/repo/.worktrees/reviewable-verification"
			handoff, err := json.Marshal(map[string]any{
				"task_id": taskID,
				"result":  map[string]any{"decisions": []string{"Keep the existing model"}},
			})
			if err != nil {
				t.Fatalf("encode implementation handoff: %v", err)
			}
			if testCase.handoffMode != "missing" {
				valid := testCase.handoffMode != "invalid"
				if _, err := fixture.pool.Exec(fixture.ctx, `
					INSERT INTO autonomous_project_artifact (
						workspace_id, project_id, plan_id, node_id, artifact_type, name,
						content, producer_agent_id, status, valid, artifact_revision
					) VALUES ($1,$2,$3,$4::uuid,'implementation_handoff','Implementation handoff',$5,$6::uuid,'active',$7,$8)
				`, fixture.workspaceID, fixture.projectID, fixture.initialPlan.ID, nodeID, handoff, agentID, valid, specRevision); err != nil {
					t.Fatalf("insert current implementation handoff: %v", err)
				}
			}
			if testCase.successorKind != "" {
				if _, err := fixture.pool.Exec(fixture.ctx, `
					UPDATE autonomous_project_plan_node SET kind=$2
					WHERE plan_id=$1::uuid AND node_key='review'
				`, fixture.initialPlan.ID, testCase.successorKind); err != nil {
					t.Fatalf("set successor node kind: %v", err)
				}
			}
			if _, err := fixture.pool.Exec(fixture.ctx, `
				INSERT INTO autonomous_project_change_set (
					workspace_id, project_id, plan_id, node_id, issue_id, source_task_id,
					source_agent_id, base_sha, branch_name, worktree_path, repo_path,
					changed_files, commit_sha, merge_status, ready_at
				) VALUES ($1,$2,$3,$4::uuid,$5::uuid,$6::uuid,$7::uuid,'base-sha',
				         'task/reviewable-verification',$8,'/repo','["model.go"]'::jsonb,
				         $9,$10,now())
			`, fixture.workspaceID, fixture.projectID, fixture.initialPlan.ID, nodeID, fixture.issueID,
				taskID, agentID, worktreePath, commitSHA, testCase.changeSetStatus); err != nil {
				t.Fatalf("insert implementation change set: %v", err)
			}
			gateCommitSHA := testCase.gateCommitSHA
			if gateCommitSHA == "" {
				gateCommitSHA = commitSHA
			}
			gateEvidence, err := json.Marshal(map[string]any{
				"policy_requirement": true,
				"source_task_id":     taskID,
				"runner_evidence": map[string]any{
					"task_id":       taskID,
					"commit_sha":    gateCommitSHA,
					"worktree_path": worktreePath,
					"exit_code":     0,
				},
			})
			if err != nil {
				t.Fatalf("encode gate evidence: %v", err)
			}
			if _, err := fixture.pool.Exec(fixture.ctx, `
				INSERT INTO autonomous_project_quality_gate_run (
					workspace_id, project_id, plan_id, node_id, gate_type, status,
					required, evidence, attempt, executed_command, exit_code,
					worktree_path, commit_sha, runner_type
				) VALUES ($1,$2,$3,$4::uuid,'unit_test',$5,TRUE,$6,1,'go test ./...',0,$7,$8,'daemon_oci')
			`, fixture.workspaceID, fixture.projectID, fixture.initialPlan.ID, nodeID,
				testCase.qualityGateStatus, gateEvidence, worktreePath, gateCommitSHA); err != nil {
				t.Fatalf("insert implementation quality gate: %v", err)
			}
			canStartReview, err := fixture.store.CanStartReviewFromVerification(
				fixture.ctx, fixture.workspaceID, fixture.projectID, mustProjectUUID(fixture.initialPlan.ID),
				wave3UUID(t, nodeID), "review",
			)
			if err != nil {
				t.Fatalf("check reviewable verification predecessor: %v", err)
			}
			if canStartReview != testCase.wantReady {
				t.Fatalf("CanStartReviewFromVerification() = %v, want %v", canStartReview, testCase.wantReady)
			}
			if testCase.successorKind != "" {
				if _, err := fixture.pool.Exec(fixture.ctx, `
					UPDATE autonomous_project_plan_node SET status='blocked'
					WHERE plan_id=$1::uuid AND node_key='review'
				`, fixture.initialPlan.ID); err != nil {
					t.Fatalf("block non-review successor: %v", err)
				}
				if _, err := fixture.pool.Exec(fixture.ctx, `
					UPDATE autonomous_project_plan SET status='blocked'
					WHERE id=$1::uuid
				`, fixture.initialPlan.ID); err != nil {
					t.Fatalf("block plan for non-review successor: %v", err)
				}
				resumed, err := fixture.store.ResumeBlockedNode(fixture.ctx, fixture.workspaceID, fixture.projectID, "review")
				if err != nil {
					t.Fatalf("resume non-review successor: %v", err)
				}
				if resumed {
					t.Fatal("ResumeBlockedNode() resumed a non-review successor")
				}
				return
			}

			if err := fixture.store.RefreshReady(fixture.ctx, fixture.workspaceID, fixture.projectID); err != nil {
				t.Fatalf("refresh ready plan nodes: %v", err)
			}
			var reviewStatus string
			if err := fixture.pool.QueryRow(fixture.ctx, `
				SELECT status FROM autonomous_project_plan_node
				WHERE plan_id=$1::uuid AND node_key='review'
			`, fixture.initialPlan.ID).Scan(&reviewStatus); err != nil {
				t.Fatalf("load review node status: %v", err)
			}
			if testCase.wantReady && reviewStatus != "ready" {
				t.Fatalf("review node status = %q, want ready", reviewStatus)
			}
			if !testCase.wantReady && reviewStatus != "pending" {
				t.Fatalf("review node status = %q, want pending", reviewStatus)
			}
			if _, err := fixture.pool.Exec(fixture.ctx, `
				UPDATE autonomous_project_plan_node SET status='blocked'
				WHERE plan_id=$1::uuid AND node_key='review'
			`, fixture.initialPlan.ID); err != nil {
				t.Fatalf("block review node before retry: %v", err)
			}
			resumed, err := fixture.store.ResumeBlockedNode(fixture.ctx, fixture.workspaceID, fixture.projectID, "review")
			if err != nil {
				t.Fatalf("resume blocked review node: %v", err)
			}
			if resumed != testCase.wantReady {
				t.Fatalf("ResumeBlockedNode() = %v, want %v", resumed, testCase.wantReady)
			}
		})
	}
}

func TestListReadyNodesResumesEpicWithExistingChildren(t *testing.T) {
	fixture := newWave3ChangeFixture(t)
	registerPlanApprovalLedgerCleanup(t, fixture)

	if _, err := fixture.pool.Exec(fixture.ctx, `
		UPDATE autonomous_project_plan_node
		SET is_epic=TRUE, status='ready'
		WHERE plan_id=$1::uuid AND node_key='implementation'
	`, fixture.initialPlan.ID); err != nil {
		t.Fatalf("mark implementation as ready Epic: %v", err)
	}
	if _, err := fixture.pool.Exec(fixture.ctx, `
		INSERT INTO autonomous_project_plan_node (
			plan_id, workspace_id, project_id, node_key, kind, title, status,
			risk_level, spec_revision, max_attempts, is_epic, parent_epic_key
		)
		SELECT plan_id, workspace_id, project_id, 'implementation-child', 'implementation',
		       'Implement the existing child task', 'ready', 'low', spec_revision, 3,
		       FALSE, node_key
		FROM autonomous_project_plan_node
		WHERE plan_id=$1::uuid AND node_key='implementation'
	`, fixture.initialPlan.ID); err != nil {
		t.Fatalf("insert existing Epic child: %v", err)
	}
	if _, err := fixture.pool.Exec(fixture.ctx, `
		UPDATE autonomous_project_plan
		SET plan_digest=autonomous_project_plan_digest(id)
		WHERE id=$1::uuid
	`, fixture.initialPlan.ID); err != nil {
		t.Fatalf("refresh approved plan digest: %v", err)
	}
	insertHumanSpecificationApproval(t, fixture)

	ready, err := fixture.store.ListReadyNodes(fixture.ctx, fixture.workspaceID, fixture.projectID, 20)
	if err != nil {
		t.Fatalf("list ready nodes with existing Epic child: %v", err)
	}
	if len(ready) != 1 || ready[0].Key != "implementation-child" || ready[0].IsEpic {
		t.Fatalf("ready nodes = %#v, want only implementation-child", ready)
	}
	var parentStatus string
	if err := fixture.pool.QueryRow(fixture.ctx, `
		SELECT status FROM autonomous_project_plan_node
		WHERE plan_id=$1::uuid AND node_key='implementation'
	`, fixture.initialPlan.ID).Scan(&parentStatus); err != nil {
		t.Fatalf("load Epic status after refresh: %v", err)
	}
	if parentStatus != "running" {
		t.Fatalf("Epic status = %q, want running while child is incomplete", parentStatus)
	}

	if _, err := fixture.pool.Exec(fixture.ctx, `
		UPDATE autonomous_project_plan_node
		SET evidence_gate_enforced=FALSE
		WHERE plan_id=$1::uuid AND node_key IN ('implementation', 'implementation-child')
	`, fixture.initialPlan.ID); err != nil {
		t.Fatalf("disable unrelated evidence gates for state-transition assertions: %v", err)
	}
	if _, err := fixture.pool.Exec(fixture.ctx, `
		UPDATE autonomous_project_plan_node
		SET evidence_gate_enforced=FALSE, status='completed', completed_at=now()
		WHERE plan_id=$1::uuid AND node_key='implementation-child'
	`, fixture.initialPlan.ID); err != nil {
		t.Fatalf("complete existing Epic child: %v", err)
	}
	ready, err = fixture.store.ListReadyNodes(fixture.ctx, fixture.workspaceID, fixture.projectID, 20)
	if err != nil {
		t.Fatalf("list ready nodes after Epic child completes: %v", err)
	}
	if len(ready) != 1 || ready[0].Key != "review" {
		t.Fatalf("ready nodes after child completion = %#v, want only review", ready)
	}
	if err := fixture.pool.QueryRow(fixture.ctx, `
		SELECT status FROM autonomous_project_plan_node
		WHERE plan_id=$1::uuid AND node_key='implementation'
	`, fixture.initialPlan.ID).Scan(&parentStatus); err != nil {
		t.Fatalf("load completed Epic status: %v", err)
	}
	if parentStatus != "completed" {
		t.Fatalf("Epic status after child completion = %q, want completed", parentStatus)
	}
}

func TestAutonomousProjectPlanExecutablePredicateGatesProjectionAndBinding(t *testing.T) {
	testCases := []struct {
		name   string
		mutate func(t *testing.T, fixture wave3ChangeFixture)
	}{
		{
			name: "blocked status",
			mutate: func(t *testing.T, fixture wave3ChangeFixture) {
				if _, err := fixture.pool.Exec(fixture.ctx, `UPDATE autonomous_project_plan SET status='blocked' WHERE id=$1::uuid`, fixture.initialPlan.ID); err != nil {
					t.Fatalf("block plan: %v", err)
				}
			},
		},
		{
			name: "missing approval",
			mutate: func(t *testing.T, fixture wave3ChangeFixture) {
				if _, err := fixture.pool.Exec(fixture.ctx, `UPDATE autonomous_project_plan SET approved_at=NULL, approved_by=NULL WHERE id=$1::uuid`, fixture.initialPlan.ID); err != nil {
					t.Fatalf("clear plan approval: %v", err)
				}
			},
		},
		{
			name: "stale digest",
			mutate: func(t *testing.T, fixture wave3ChangeFixture) {
				if _, err := fixture.pool.Exec(fixture.ctx, `UPDATE autonomous_project_plan_node SET description=COALESCE(description,'') || ' changed' WHERE plan_id=$1::uuid AND node_key='implementation'`, fixture.initialPlan.ID); err != nil {
					t.Fatalf("change plan after approval: %v", err)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newWave3ChangeFixtureWithApprovedSpecification(t)
			var executable bool
			if err := fixture.pool.QueryRow(fixture.ctx, `SELECT autonomous_project_plan_executable($1::uuid)`, fixture.initialPlan.ID).Scan(&executable); err != nil {
				t.Fatalf("check approved plan executable predicate: %v", err)
			}
			if !executable {
				t.Fatal("fresh approved plan did not satisfy the executable predicate")
			}

			testCase.mutate(t, fixture)
			if err := fixture.pool.QueryRow(fixture.ctx, `SELECT autonomous_project_plan_executable($1::uuid)`, fixture.initialPlan.ID).Scan(&executable); err != nil {
				t.Fatalf("check invalidated plan executable predicate: %v", err)
			}
			if executable {
				t.Fatal("blocked, unapproved, or stale plan satisfied the executable predicate")
			}

			planned, err := fixture.store.ListPlanNodes(fixture.ctx, fixture.workspaceID, fixture.projectID, 20)
			if err != nil {
				t.Fatalf("list plan nodes for non-executable plan: %v", err)
			}
			if len(planned) != 0 {
				t.Fatalf("planned nodes for non-executable plan = %d, want 0", len(planned))
			}
			ready, err := fixture.store.ListReadyNodes(fixture.ctx, fixture.workspaceID, fixture.projectID, 20)
			if err != nil {
				t.Fatalf("list ready nodes for non-executable plan: %v", err)
			}
			if len(ready) != 0 {
				t.Fatalf("ready nodes for non-executable plan = %d, want 0", len(ready))
			}
			issueID := wave3UUID(t, fixture.issueID)
			if err := fixture.store.BindNodeIssue(
				fixture.ctx, fixture.workspaceID, fixture.projectID, "implementation", issueID, "", pgtype.UUID{},
			); err == nil {
				t.Fatal("node issue binding succeeded for non-executable plan")
			}
		})
	}
}
