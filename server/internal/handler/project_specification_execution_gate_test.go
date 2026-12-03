package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestProjectPlanApprovalRequiresApprovedSpecification(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	for _, decision := range []string{"pending", "rejected"} {
		t.Run(decision, func(t *testing.T) {
			ctx := context.Background()
			project := createProjectPermissionTestProject(t, "plan approval specification gate")
			workspaceID := parseUUID(testWorkspaceID)
			projectID := parseUUID(project.ID)
			store := projectorchestration.NewStore(testPool)
			spec := projectorchestration.ProjectSpecification{
				Goal: "Deliver an approved project", Summary: "Current project scope",
				Requirements: []projectorchestration.SpecificationRequirement{{
					ID: "REQ-1", Text: "Deliver the capability", Rationale: "Required by the project owner", Source: "brief",
				}},
				DefinitionOfDone: []string{"The requested capability is delivered"},
			}
			revision, err := store.CreateSpecificationRevision(ctx, workspaceID, projectID, "project_bootstrap", "gate-"+uuid.NewString(), spec, true)
			if err != nil {
				t.Fatalf("create current specification: %v", err)
			}
			plan := projectorchestration.Plan{
				Version: projectorchestration.CurrentPlanVersion, Goal: spec.Goal,
				Specification: spec.LegacySpecification(), SpecificationRevisionID: revision.ID,
				Policy: projectorchestration.DefaultPolicy(),
				Nodes: []projectorchestration.NodeSpec{{
					Key: "implementation", Kind: projectorchestration.NodeImplementation, Title: "Implement capability",
					Description: "Deliver the approved capability", RequirementIDs: []string{"REQ-1"},
					AcceptanceCriteria: []string{"Capability works"}, Risk: projectorchestration.RiskLow, MaxAttempts: 3,
				}, {
					Key: "review", Kind: projectorchestration.NodeReview, Title: "Review capability",
					Description: "Verify the delivered capability", RequirementIDs: []string{"REQ-1"},
					AcceptanceCriteria: []string{"Capability is verified"}, Risk: projectorchestration.RiskLow, MaxAttempts: 3,
				}},
				Edges: []projectorchestration.EdgeSpec{{From: "implementation", To: "review", Type: projectorchestration.DependencyHard}},
			}
			stored, err := store.PersistPlan(ctx, workspaceID, projectID, "spec-gate-"+uuid.NewString(), "test planner", "test-model", plan)
			if err != nil {
				t.Fatalf("persist pending plan: %v", err)
			}
			if decision == "rejected" {
				var revisionNumber int64
				var digest string
				if err := testPool.QueryRow(ctx, `SELECT revision,autonomous_project_specification_digest($1::uuid) FROM autonomous_project_specification_revision WHERE id=$1::uuid`, revision.ID).Scan(&revisionNumber, &digest); err != nil {
					t.Fatalf("read specification decision subject: %v", err)
				}
				if _, err := testPool.Exec(ctx, `
					INSERT INTO autonomous_project_approval_event (
						workspace_id,project_id,idempotency_key,subject_type,subject_id,subject_revision,subject_digest,
						decision,actor_type,actor_id,actor_display,rationale,source_endpoint,origin
					) VALUES ($1,$2,$3,'specification_revision',$4,$5,$6,'rejected','human',$7,'test owner','Rejected current scope','/test/specification/reject','local')
				`, workspaceID, projectID, "plan-spec-gate:"+uuid.NewString(), revision.ID, revisionNumber, digest,
					pgtype.UUID{Bytes: uuid.MustParse(testUserID), Valid: true}); err != nil {
					t.Fatalf("record current specification rejection: %v", err)
				}
			}
			t.Cleanup(func() {
				if _, err := testPool.Exec(ctx, `DELETE FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID); err != nil {
					t.Errorf("delete specification-gated test plan: %v", err)
				}
				purgeApprovalEventsForProject(t, projectID)
			})

			req := withURLParam(newRequestAs(testUserID, http.MethodPost, "/api/projects/"+project.ID+"/autonomous/plan/approve", map[string]string{"plan_digest": stored.PlanDigest}), "id", project.ID)
			w := httptest.NewRecorder()
			testHandler.ApproveProjectAutonomousPlan(w, req)
			if w.Code != http.StatusConflict {
				t.Fatalf("plan approval status = %d, want 409: %s", w.Code, w.Body.String())
			}
			var status string
			var approvedAt pgtype.Timestamptz
			if err := testPool.QueryRow(ctx, `SELECT status,approved_at FROM autonomous_project_plan WHERE id=$1::uuid`, stored.ID).Scan(&status, &approvedAt); err != nil {
				t.Fatalf("read plan after rejected approval: %v", err)
			}
			if status != "awaiting_approval" || approvedAt.Valid {
				t.Fatalf("plan after rejected approval = (%q, approved_at valid %v), want pending and inactive", status, approvedAt.Valid)
			}
		})
	}
	t.Log("PROJECT_PLAN_APPROVAL_SPECIFICATION_GATE_PASS")
}

func TestStartProjectPlanningRequiresApprovedSpecification(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "planning start specification gate")
	workspaceID := parseUUID(testWorkspaceID)
	projectID := parseUUID(project.ID)
	store := projectorchestration.NewStore(testPool)
	spec := projectorchestration.ProjectSpecification{
		Goal: "Deliver an approved project", Summary: "Current project scope",
		Requirements: []projectorchestration.SpecificationRequirement{{
			ID: "REQ-1", Text: "Deliver the capability", Rationale: "Required by the project owner", Source: "brief",
		}},
		DefinitionOfDone: []string{"The requested capability is delivered"},
	}
	if _, err := store.CreateSpecificationRevision(ctx, workspaceID, projectID, "project_bootstrap", "planning-start-"+uuid.NewString(), spec, true); err != nil {
		t.Fatalf("create current specification: %v", err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_team_draft (
			project_id,workspace_id,plan,planner_name,status,confirmed_at,confirmed_by
		) VALUES ($1,$2,'{}'::jsonb,'test planner','applied',now(),$3)
	`, projectID, workspaceID, pgtype.UUID{Bytes: uuid.MustParse(testUserID), Valid: true}); err != nil {
		t.Fatalf("seed applied team draft: %v", err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(ctx, `DELETE FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		purgeApprovalEventsForProject(t, projectID)
	})

	req := withURLParam(newRequestAs(testUserID, http.MethodPost, "/api/projects/"+project.ID+"/autonomous/planning/start", nil), "id", project.ID)
	w := httptest.NewRecorder()
	testHandler.StartProjectAutonomousPlanning(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("planning start status = %d, want 409: %s", w.Code, w.Body.String())
	}
	var startedAt pgtype.Timestamptz
	if err := testPool.QueryRow(ctx, `SELECT continuation_started_at FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&startedAt); err != nil {
		t.Fatalf("read planning continuation state: %v", err)
	}
	if startedAt.Valid {
		t.Fatal("planning continuation started without current specification approval")
	}
	var startEvents int
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM autonomous_project_approval_event WHERE workspace_id=$1 AND project_id=$2 AND subject_type='planning_start'`, workspaceID, projectID).Scan(&startEvents); err != nil {
		t.Fatalf("count planning-start approvals: %v", err)
	}
	if startEvents != 0 {
		t.Fatalf("planning-start approvals = %d, want 0", startEvents)
	}
	t.Log("PROJECT_PLANNING_START_SPECIFICATION_GATE_PASS")
}

func TestStartProjectPlanningCanApproveReviewedProjectDescription(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "reviewed project description planning start")
	workspaceID := parseUUID(testWorkspaceID)
	projectID := parseUUID(project.ID)
	description := "Approved scope: build a daily planning app with four screens and Turkish as the first language."
	if _, err := testPool.Exec(ctx, `UPDATE project SET description=$2 WHERE id=$1`, projectID, description); err != nil {
		t.Fatalf("set reviewed project description: %v", err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_team_draft (
			project_id,workspace_id,plan,planner_name,status,confirmed_at,confirmed_by
		) VALUES ($1,$2,'{}'::jsonb,'test planner','applied',now(),$3)
	`, projectID, workspaceID, pgtype.UUID{Bytes: uuid.MustParse(testUserID), Valid: true}); err != nil {
		t.Fatalf("seed applied team draft: %v", err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(ctx, `DELETE FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		purgeApprovalEventsForProject(t, projectID)
	})

	req := withURLParam(newRequestAs(testUserID, http.MethodPost, "/api/projects/"+project.ID+"/autonomous/planning/start",
		map[string]string{"approved_project_description": description}), "id", project.ID)
	w := httptest.NewRecorder()
	testHandler.StartProjectAutonomousPlanning(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("planning start status = %d, want 202: %s", w.Code, w.Body.String())
	}
	var approved bool
	if err := testPool.QueryRow(ctx, `
		SELECT autonomous_project_specification_approved(h.specification_revision_id)
		FROM autonomous_project_specification_head h
		WHERE h.workspace_id=$1 AND h.project_id=$2
	`, workspaceID, projectID).Scan(&approved); err != nil {
		t.Fatalf("read approved specification head: %v", err)
	}
	if !approved {
		t.Fatal("reviewed project description was not recorded as a locally approved specification")
	}
	var requirementText string
	if err := testPool.QueryRow(ctx, `
		SELECT r.specification->'requirements'->0->>'text'
		FROM autonomous_project_specification_head h
		JOIN autonomous_project_specification_revision r ON r.id=h.specification_revision_id
		WHERE h.workspace_id=$1 AND h.project_id=$2
	`, workspaceID, projectID).Scan(&requirementText); err != nil {
		t.Fatalf("read approved specification requirement: %v", err)
	}
	if requirementText != description {
		t.Fatalf("approved requirement = %q, want exact reviewed description", requirementText)
	}
	t.Log("PROJECT_DESCRIPTION_SCOPE_APPROVAL_START_PASS")
}

func TestStartProjectPlanningCannotBypassConversationalScopingApproval(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "conversational scoping blocks legacy planning approval")
	workspaceID := parseUUID(testWorkspaceID)
	projectID := parseUUID(project.ID)
	description := "Approved scope: build a daily planning app with four screens."
	if _, err := testPool.Exec(ctx, `UPDATE project SET description=$2 WHERE id=$1`, projectID, description); err != nil {
		t.Fatalf("set project description: %v", err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_team_draft (
			project_id,workspace_id,plan,planner_name,status,confirmed_at,confirmed_by
		) VALUES ($1,$2,'{}'::jsonb,'test planner','applied',now(),$3)
	`, projectID, workspaceID, pgtype.UUID{Bytes: uuid.MustParse(testUserID), Valid: true}); err != nil {
		t.Fatalf("seed applied team draft: %v", err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_scoping_state (
			workspace_id,project_id,turn_count,draft_spec,status
		) VALUES ($1,$2,1,'{"goal":"Build a daily planning app"}'::jsonb,'needs_input')
	`, workspaceID, projectID); err != nil {
		t.Fatalf("seed conversational scoping draft: %v", err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(ctx, `DELETE FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(ctx, `DELETE FROM autonomous_project_scoping_state WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		purgeApprovalEventsForProject(t, projectID)
	})

	req := withURLParam(newRequestAs(testUserID, http.MethodPost, "/api/projects/"+project.ID+"/autonomous/planning/start",
		map[string]string{"approved_project_description": description}), "id", project.ID)
	w := httptest.NewRecorder()
	testHandler.StartProjectAutonomousPlanning(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("planning start with conversational draft status = %d, want 409: %s", w.Code, w.Body.String())
	}
	var revisionCount, headCount int
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM autonomous_project_specification_revision WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&revisionCount); err != nil {
		t.Fatalf("count specification revisions: %v", err)
	}
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM autonomous_project_specification_head WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&headCount); err != nil {
		t.Fatalf("count specification heads: %v", err)
	}
	if revisionCount != 0 || headCount != 0 {
		t.Fatalf("legacy planning path created %d revisions and %d heads, want none", revisionCount, headCount)
	}
}

func TestStartProjectPlanningWaitsForScopingTurnEvenWithApprovedHead(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "planning waits for active scope turn")
	workspaceID := parseUUID(testWorkspaceID)
	projectID := parseUUID(project.ID)
	createApprovedProjectSpecificationFixture(t, project.ID, "approved-before-scope-turn-"+uuid.NewString())
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_team_draft (
			project_id,workspace_id,plan,planner_name,status,confirmed_at,confirmed_by
		) VALUES ($1,$2,'{}'::jsonb,'test planner','applied',now(),$3)
	`, projectID, workspaceID, pgtype.UUID{Bytes: uuid.MustParse(testUserID), Valid: true}); err != nil {
		t.Fatalf("seed applied team draft: %v", err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_scoping_state (
			workspace_id,project_id,turn_count,draft_spec,status
		) VALUES ($1,$2,2,'{"goal":"Updated conversational scope"}'::jsonb,'processing')
	`, workspaceID, projectID); err != nil {
		t.Fatalf("seed processing scoping turn: %v", err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(ctx, `DELETE FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(ctx, `DELETE FROM autonomous_project_scoping_state WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
	})

	req := withURLParam(newRequestAs(testUserID, http.MethodPost, "/api/projects/"+project.ID+"/autonomous/planning/start", nil), "id", project.ID)
	w := httptest.NewRecorder()
	testHandler.StartProjectAutonomousPlanning(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("planning start during scoping status = %d, want 409: %s", w.Code, w.Body.String())
	}
	var continuationStarted pgtype.Timestamptz
	if err := testPool.QueryRow(ctx, `SELECT continuation_started_at FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&continuationStarted); err != nil {
		t.Fatalf("read planning continuation state: %v", err)
	}
	if continuationStarted.Valid {
		t.Fatal("planning continuation started while a Project Manager scope turn was processing")
	}
}

func TestStartProjectPlanningRejectsStaleReviewedProjectDescription(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "stale reviewed project description planning start")
	workspaceID := parseUUID(testWorkspaceID)
	projectID := parseUUID(project.ID)
	currentDescription := "Current scope"
	if _, err := testPool.Exec(ctx, `UPDATE project SET description=$2 WHERE id=$1`, projectID, currentDescription); err != nil {
		t.Fatalf("set current project description: %v", err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_team_draft (
			project_id,workspace_id,plan,planner_name,status,confirmed_at,confirmed_by
		) VALUES ($1,$2,'{}'::jsonb,'test planner','applied',now(),$3)
	`, projectID, workspaceID, pgtype.UUID{Bytes: uuid.MustParse(testUserID), Valid: true}); err != nil {
		t.Fatalf("seed applied team draft: %v", err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(ctx, `DELETE FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		purgeApprovalEventsForProject(t, projectID)
	})

	req := withURLParam(newRequestAs(testUserID, http.MethodPost, "/api/projects/"+project.ID+"/autonomous/planning/start",
		map[string]string{"approved_project_description": "Stale scope"}), "id", project.ID)
	w := httptest.NewRecorder()
	testHandler.StartProjectAutonomousPlanning(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("planning start status = %d, want 409: %s", w.Code, w.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode stale scope conflict response: %v", err)
	}
	if response["code"] != "project_scope_changed" {
		t.Fatalf("stale scope error code = %v, want project_scope_changed", response["code"])
	}
	var revisionCount int
	if err := testPool.QueryRow(ctx, `
		SELECT count(*) FROM autonomous_project_specification_revision
		WHERE workspace_id=$1 AND project_id=$2
	`, workspaceID, projectID).Scan(&revisionCount); err != nil {
		t.Fatalf("count project specification revisions: %v", err)
	}
	if revisionCount != 0 {
		t.Fatalf("specification revisions = %d, want 0 for a stale scope review", revisionCount)
	}
	var startedAt pgtype.Timestamptz
	if err := testPool.QueryRow(ctx, `SELECT continuation_started_at FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&startedAt); err != nil {
		t.Fatalf("read planning continuation state: %v", err)
	}
	if startedAt.Valid {
		t.Fatal("planning continuation started with a stale scope review")
	}
	t.Log("PROJECT_DESCRIPTION_SCOPE_STALE_REJECTED_PASS")
}
