package workflowruntime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestGoalDriftSchedulerPersistsFirstAuditPendingAndBlocksProgress(t *testing.T) {
	fixture := newAutonomousDeploymentBridgeFixture(t)
	ctx := fixture.ctx
	store := projectorchestration.NewStore(fixture.pool)
	spec := projectorchestration.ProjectSpecification{
		Goal: "Deliver the verified project", Summary: "Goal drift scheduler integration fixture.",
		Requirements: []projectorchestration.SpecificationRequirement{{
			ID: "REQ-DRIFT-1", Text: "Keep completed work aligned with the approved goal.",
			Rationale: "Prevent scope drift.", Source: "approved brief",
		}},
		DefinitionOfDone: []string{"All planned work is audited against the approved goal."},
	}
	specRevision, err := store.CreateSpecificationRevision(ctx, fixture.workspaceID, fixture.projectID,
		"project_bootstrap", "goal-drift-"+uuid.NewString(), spec, true)
	if err != nil {
		t.Fatalf("create canonical goal specification: %v", err)
	}
	planDigest := strings.Repeat("d", 64)
	if _, err := fixture.pool.Exec(ctx, `
		UPDATE autonomous_project_plan SET specification_revision_id=$2,plan_digest=$3,status='active' WHERE id=$1
	`, fixture.planID, d2ParseUUID(t, specRevision.ID), planDigest); err != nil {
		t.Fatalf("bind active plan to canonical goal: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `UPDATE autonomous_project_plan_node SET status='completed' WHERE id=$1`, fixture.nodeID); err != nil {
		t.Fatalf("complete existing plan node: %v", err)
	}
	for index := 2; index <= 8; index++ {
		if _, err := fixture.pool.Exec(ctx, `
			INSERT INTO autonomous_project_plan_node (plan_id,workspace_id,project_id,node_key,kind,title,status,risk_level,max_attempts)
			VALUES ($1,$2,$3,$4,'product',$5,'completed','low',1)
		`, fixture.planID, fixture.workspaceID, fixture.projectID, fmt.Sprintf("milestone-%d", index), fmt.Sprintf("Completed milestone %d", index)); err != nil {
			t.Fatalf("insert completed plan node %d: %v", index, err)
		}
	}
	runtime := &Runtime{pool: fixture.pool}
	blocked, err := runtime.enqueueGoalDriftAuditCheckpoints(ctx, fixture.workspaceID, fixture.projectID)
	if err != nil {
		t.Fatalf("enqueue reached goal drift audits: %v", err)
	}
	if !blocked {
		t.Fatal("scheduler did not wait for the first persisted audit to complete")
	}
	rows, err := fixture.pool.Query(ctx, `
		SELECT payload->>'checkpoint_percent',status
		FROM autonomous_control_plane_job
		WHERE workspace_id=$1 AND project_id=$2 AND job_type=$3
		ORDER BY (payload->>'checkpoint_percent')::int
	`, fixture.workspaceID, fixture.projectID, controlPlaneJobGoalDriftAudit)
	if err != nil {
		t.Fatalf("read persisted goal drift jobs: %v", err)
	}
	defer rows.Close()
	// Audits are serial per project: only the first reached checkpoint may be
	// pending. Later checkpoints are created after the current audit completes.
	want := []string{"25"}
	index := 0
	for rows.Next() {
		var checkpoint, status string
		if err := rows.Scan(&checkpoint, &status); err != nil {
			t.Fatal(err)
		}
		if index >= len(want) || checkpoint != want[index] || status != "pending" {
			t.Fatalf("persisted audit %d = checkpoint %q status %q", index, checkpoint, status)
		}
		index++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if index != len(want) {
		t.Fatalf("persisted goal drift jobs = %d, want checkpoints %v", index, want)
	}
	var completedAuditCount int
	if err := fixture.pool.QueryRow(ctx, `
		SELECT count(*) FROM autonomous_project_artifact
		WHERE workspace_id=$1 AND project_id=$2 AND artifact_type='review'
		  AND content->>'goal_drift_audit'='true'
	`, fixture.workspaceID, fixture.projectID).Scan(&completedAuditCount); err != nil {
		t.Fatalf("verify no unaudited completion receipt: %v", err)
	}
	if completedAuditCount != 0 {
		t.Fatalf("scheduler fabricated %d completed audit artifacts", completedAuditCount)
	}
}
