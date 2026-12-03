package workflowruntime

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestEpicMemoryCheckpointPersistsGovernedEvidenceForCompletedEpic(t *testing.T) {
	fixture := newAutonomousDeploymentBridgeFixture(t)
	ctx := fixture.ctx
	store := projectorchestration.NewStore(fixture.pool)
	spec := projectorchestration.ProjectSpecification{
		Goal: "Deliver a reliable project capability", Summary: "Checkpoint persistence integration fixture.",
		Requirements: []projectorchestration.SpecificationRequirement{{
			ID: "REQ-CHECKPOINT-1", Text: "Persist completed Epic decisions for later work.",
			Rationale: "Subsequent Epics need prior architectural context.", Source: "approved brief",
		}},
		DefinitionOfDone: []string{"The checkpoint contains evidence from all completed Epic nodes."},
	}
	specRevision, err := store.CreateSpecificationRevision(ctx, fixture.workspaceID, fixture.projectID,
		"project_bootstrap", "checkpoint-"+uuid.NewString(), spec, true)
	if err != nil {
		t.Fatalf("create specification revision: %v", err)
	}
	planID := pgtype.UUID{Bytes: [16]byte(uuid.New()), Valid: true}
	planDigest := strings.Repeat("a", 64)
	specificationJSON, err := json.Marshal(spec.LegacySpecification())
	if err != nil {
		t.Fatal(err)
	}
	policyJSON, err := json.Marshal(projectorchestration.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO autonomous_project_plan (id,workspace_id,project_id,revision,source_revision,planner_name,goal,specification,policy,status,specification_revision_id,plan_digest)
		VALUES ($1,$2,$3,2,$4,'checkpoint-test',$5,$6::jsonb,$7::jsonb,'active',$8,$9)
	`, planID, fixture.workspaceID, fixture.projectID, "checkpoint-"+uuid.NewString(), spec.Goal,
		specificationJSON, policyJSON, d2ParseUUID(t, specRevision.ID), planDigest); err != nil {
		t.Fatalf("insert active plan fixture: %v", err)
	}
	for _, node := range []struct {
		key, kind, title, parent string
		epic                     bool
	}{
		{"foundation", "product", "Foundation", "", true},
		{"storage", "product", "Storage boundary", "foundation", false},
		{"review", "review", "Review storage boundary", "foundation", false},
	} {
		if _, err := fixture.pool.Exec(ctx, `
			INSERT INTO autonomous_project_plan_node (plan_id,workspace_id,project_id,node_key,kind,title,status,requirement_ids,acceptance_criteria,is_epic,parent_epic_key,risk_level,max_attempts)
			VALUES ($1,$2,$3,$4,$5,$6,'pending','["REQ-CHECKPOINT-1"]'::jsonb,'["The boundary is verified."]'::jsonb,$7,NULLIF($8,''),'low',1)
		`, planID, fixture.workspaceID, fixture.projectID, node.key, node.kind, node.title, node.epic, node.parent); err != nil {
			t.Fatalf("insert plan node %s: %v", node.key, err)
		}
	}
	var epicID, childID pgtype.UUID
	if err := fixture.pool.QueryRow(ctx, `SELECT id FROM autonomous_project_plan_node WHERE plan_id=$1 AND node_key='foundation'`, planID).Scan(&epicID); err != nil {
		t.Fatalf("load Epic node: %v", err)
	}
	if err := fixture.pool.QueryRow(ctx, `SELECT id FROM autonomous_project_plan_node WHERE plan_id=$1 AND node_key='storage'`, planID).Scan(&childID); err != nil {
		t.Fatalf("load child node: %v", err)
	}
	artifact := json.RawMessage(`{"result":{"summary":"The storage boundary was implemented.","decisions":["Use the existing repository interface."],"architecture_choices":["Keep persistence behind the repository."],"risks":["Migration ordering requires review."],"changed_files":["server/storage.go"]}}`)
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO autonomous_project_artifact (workspace_id,project_id,plan_id,node_id,artifact_type,name,content,artifact_revision,status,valid)
		SELECT $1,$2,$3,$4,'implementation_handoff','implementation_handoff',$5::jsonb,n.spec_revision,'active',TRUE
		FROM autonomous_project_plan_node n WHERE n.id=$4
	`, fixture.workspaceID, fixture.projectID, planID, childID, artifact); err != nil {
		t.Fatalf("persist child implementation evidence: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `UPDATE autonomous_project_plan_node SET status='completed' WHERE plan_id=$1 AND node_key IN ('foundation','storage','review')`, planID); err != nil {
		t.Fatalf("mark Epic and child complete: %v", err)
	}
	if _, err := fixture.pool.Exec(ctx, `
		INSERT INTO autonomous_project_brain_config (workspace_id,project_id,enabled,learning_mode)
		VALUES ($1,$2,TRUE,'deterministic')
		ON CONFLICT (project_id) DO UPDATE SET enabled=TRUE,learning_mode='deterministic',updated_at=now()
	`, fixture.workspaceID, fixture.projectID); err != nil {
		t.Fatalf("configure deterministic Brain checkpoint: %v", err)
	}
	payload, err := json.Marshal(epicMemoryCheckpointJobPayload{
		PlanID: d2UUIDText(planID), PlanRevision: 2, PlanDigest: planDigest,
		SpecificationRevisionID: specRevision.ID, EpicNodeID: d2UUIDText(epicID), EpicKey: "foundation",
	})
	if err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{pool: fixture.pool, projectStore: store}
	job := controlPlaneJob{ID: pgtype.UUID{Bytes: [16]byte(uuid.New()), Valid: true}, WorkspaceID: fixture.workspaceID, ProjectID: fixture.projectID, Payload: payload}
	result, err := runtime.executeEpicMemoryCheckpointJob(ctx, job)
	if err != nil {
		t.Fatalf("execute completed Epic checkpoint: %v", err)
	}
	if result.(map[string]any)["status"] != "persisted" {
		t.Fatalf("checkpoint job result = %#v, want persisted", result)
	}
	var entryType, sourceType, sourceID, authority string
	var content, evidence []byte
	if err := fixture.pool.QueryRow(ctx, `
		SELECT entry_type,source_type,source_id,authority,content,evidence
		FROM autonomous_project_brain_entry
		WHERE workspace_id=$1 AND project_id=$2 AND canonical_key='epic-checkpoint.foundation'
	`, fixture.workspaceID, fixture.projectID).Scan(&entryType, &sourceType, &sourceID, &authority, &content, &evidence); err != nil {
		t.Fatalf("load governed checkpoint memory: %v", err)
	}
	if entryType != "memory_checkpoint" || sourceType != "epic_memory_checkpoint" || authority != string(projectorchestration.AuthorityAgentInference) {
		t.Fatalf("stored checkpoint provenance = type:%q source:%q authority:%q", entryType, sourceType, authority)
	}
	if sourceID == "" || !json.Valid(content) || !json.Valid(evidence) || !strings.Contains(string(content), "storage") {
		t.Fatalf("persisted checkpoint is missing source, content, or child evidence: source=%q content=%s evidence=%s", sourceID, content, evidence)
	}
}
