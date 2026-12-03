package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/teamprovision"
)

func TestUpdateProjectAutonomousTeamDraftPersistsPlanAndSelectionDigest(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "autonomous team draft update")
	workspaceID, projectID := parseUUID(testWorkspaceID), parseUUID(project.ID)
	t.Cleanup(func() {
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
	})

	current := testAutonomousTeamPlan()
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_team_draft (workspace_id, project_id, plan, planner_name, status)
		VALUES ($1, $2, $3, 'test-planner', 'awaiting_configuration')
	`, workspaceID, projectID, current); err != nil {
		t.Fatalf("seed editable team draft: %v", err)
	}

	memberID := createProjectPermissionTestMember(t, "member")
	memberRequest := withURLParam(newRequestAs(memberID, http.MethodPut,
		"/api/projects/"+project.ID+"/autonomous/team/draft", map[string]any{"plan": current}), "id", project.ID)
	memberResponse := httptest.NewRecorder()
	testHandler.UpdateProjectAutonomousTeamDraft(memberResponse, memberRequest)
	if memberResponse.Code != http.StatusForbidden {
		t.Fatalf("member team draft update status = %d, want 403: %s", memberResponse.Code, memberResponse.Body.String())
	}

	updatedPlan := testAutonomousTeamPlan()
	updatedPlan.Summary = "Updated authority boundaries"
	updatedPlan.Roles[1].Authority.AllowedWriteGlobs = []string{"server/**", "packages/core/**"}
	request := withURLParam(newRequest(http.MethodPut,
		"/api/projects/"+project.ID+"/autonomous/team/draft", map[string]any{"plan": updatedPlan}), "id", project.ID)
	response := httptest.NewRecorder()
	testHandler.UpdateProjectAutonomousTeamDraft(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("admin team draft update status = %d, want 200: %s", response.Code, response.Body.String())
	}

	var body struct {
		Plan            teamprovision.Plan `json:"plan"`
		SelectionDigest string             `json:"selection_digest"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode team draft update response: %v", err)
	}
	if !reflect.DeepEqual(body.Plan, updatedPlan) {
		t.Fatalf("returned team plan = %+v, want %+v", body.Plan, updatedPlan)
	}
	var persisted teamprovision.Plan
	var selections []byte
	if err := testPool.QueryRow(ctx, `
		SELECT plan, selections FROM autonomous_project_team_draft WHERE workspace_id=$1 AND project_id=$2
	`, workspaceID, projectID).Scan(&persisted, &selections); err != nil {
		t.Fatalf("reload saved team draft: %v", err)
	}
	if !reflect.DeepEqual(persisted, updatedPlan) {
		t.Fatalf("persisted team plan = %+v, want %+v", persisted, updatedPlan)
	}
	if string(selections) != "{}" {
		t.Fatalf("persisted team selections = %s, want reset to {}", selections)
	}
	var expectedDigest string
	if err := testPool.QueryRow(ctx, `SELECT autonomous_project_team_selection_digest($1)`, projectID).Scan(&expectedDigest); err != nil {
		t.Fatalf("calculate saved selection digest: %v", err)
	}
	if len(body.SelectionDigest) != 64 || body.SelectionDigest != expectedDigest {
		t.Fatalf("response selection digest = %q, want persisted digest %q", body.SelectionDigest, expectedDigest)
	}

	t.Log("AUTONOMOUS_TEAM_DRAFT_UPDATE_HANDLER_PASS")
}

func TestUpdateProjectAutonomousPlanDraftPersistsEditableNodesAndEdges(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "autonomous plan draft update")
	workspaceID, projectID := parseUUID(testWorkspaceID), parseUUID(project.ID)
	store := projectorchestration.NewStore(testPool)
	t.Cleanup(func() {
		if err := store.CleanupProject(context.Background(), workspaceID, projectID); err != nil {
			t.Errorf("clean project plan draft: %v", err)
		}
	})

	specRevision := createApprovedProjectSpecificationFixture(t, project.ID, "plan-draft-gate-"+uuid.NewString())
	spec := projectorchestration.ProjectSpecification{
		Goal:    "Deliver the requested project capability",
		Summary: "Locally approved scope for handler test coverage",
		Requirements: []projectorchestration.SpecificationRequirement{{
			ID: "REQ-HANDLER-APPROVAL-1", Text: "Implement the project capability.",
			Rationale: "The project needs this capability.", Source: "brief",
		}},
		DefinitionOfDone: []string{"The project capability is complete and reviewed."},
	}
	plan := projectorchestration.Plan{
		Version:                 projectorchestration.CurrentPlanVersion,
		Goal:                    spec.Goal,
		Specification:           spec.LegacySpecification(),
		SpecificationRevisionID: specRevision.ID,
		Policy:                  projectorchestration.DefaultPolicy(),
		Nodes: []projectorchestration.NodeSpec{
			{Key: "epic-core", IsEpic: true, Kind: projectorchestration.NodeProduct, Title: "Core work", Priority: 0, Risk: projectorchestration.RiskLow, MaxAttempts: 1},
			{Key: "implement", ParentEpicKey: "epic-core", Kind: projectorchestration.NodeImplementation, Title: "Implement capability", Description: "Initial implementation", Priority: 1, RequiredRoleFamily: "engineering", RequiredCapabilities: []string{"go"}, AcceptanceCriteria: []string{"The capability is implemented."}, RequirementIDs: []string{"REQ-HANDLER-APPROVAL-1"}, Risk: projectorchestration.RiskLow, MaxAttempts: 2},
			{Key: "verify", ParentEpicKey: "epic-core", Kind: projectorchestration.NodeReview, Title: "Verify capability", Description: "Independent verification", Priority: 2, RequiredRoleFamily: "verification", AcceptanceCriteria: []string{"The capability is independently verified."}, RequirementIDs: []string{"REQ-HANDLER-APPROVAL-1"}, Risk: projectorchestration.RiskLow, MaxAttempts: 2},
		},
		Edges: []projectorchestration.EdgeSpec{{From: "implement", To: "verify", Type: projectorchestration.DependencyHard}},
	}
	storedPlan, err := store.PersistPlan(ctx, workspaceID, projectID, "plan-draft-"+uuid.NewString(), "test-planner", "", plan)
	if err != nil {
		t.Fatalf("persist initial editable plan: %v", err)
	}
	if _, err := testPool.Exec(ctx, `UPDATE autonomous_project_plan SET status='awaiting_approval' WHERE id=$1`, storedPlan.ID); err != nil {
		t.Fatalf("mark plan awaiting approval: %v", err)
	}
	var currentDigest string
	if err := testPool.QueryRow(ctx, `SELECT autonomous_project_plan_digest($1)`, storedPlan.ID).Scan(&currentDigest); err != nil {
		t.Fatalf("calculate initial plan digest: %v", err)
	}
	if _, err := testPool.Exec(ctx, `UPDATE autonomous_project_plan SET plan_digest=$2 WHERE id=$1`, storedPlan.ID, currentDigest); err != nil {
		t.Fatalf("set initial canonical plan digest: %v", err)
	}

	nodes := []map[string]any{
		{"id": uuid.NewString(), "key": "epic-core", "is_epic": true, "kind": "product", "title": "Core work", "description": "", "priority": 0, "risk": "low", "required_capabilities": []string{}, "acceptance_criteria": []string{}, "requirement_ids": []string{}, "max_attempts": 1},
		{"id": uuid.NewString(), "key": "epic-verification", "is_epic": true, "kind": "product", "title": "Verification", "description": "", "priority": 1, "risk": "low", "required_capabilities": []string{}, "acceptance_criteria": []string{}, "requirement_ids": []string{}, "max_attempts": 1},
		{"id": uuid.NewString(), "key": "implement", "is_epic": false, "parent_epic_key": "epic-core", "kind": "implementation", "title": "Implement capability", "description": "Use the approved project boundaries.", "priority": 2, "risk": "high", "required_role_family": "engineering", "required_capabilities": []string{"go", "postgres"}, "acceptance_criteria": []string{"The capability is implemented."}, "requirement_ids": []string{"REQ-HANDLER-APPROVAL-1"}, "max_attempts": 4, "status": "pending", "assigned_role": nil, "assigned_agent_id": nil},
		{"id": uuid.NewString(), "key": "verify", "is_epic": false, "parent_epic_key": "epic-verification", "kind": "review", "title": "Verify capability", "description": "Independent verification", "priority": 3, "risk": "medium", "required_role_family": "verification", "required_capabilities": []string{"review"}, "acceptance_criteria": []string{"The capability is independently verified."}, "requirement_ids": []string{"REQ-HANDLER-APPROVAL-1"}, "max_attempts": 3, "status": "pending", "assigned_role": nil, "assigned_agent_id": nil},
	}
	edges := []map[string]any{{"from": "implement", "to": "verify", "type": "hard"}}
	body := map[string]any{"plan_digest": currentDigest, "nodes": nodes, "edges": edges}

	memberID := createProjectPermissionTestMember(t, "member")
	memberRequest := withURLParam(newRequestAs(memberID, http.MethodPatch,
		"/api/projects/"+project.ID+"/autonomous/plan/draft", body), "id", project.ID)
	memberResponse := httptest.NewRecorder()
	testHandler.UpdateProjectAutonomousPlanDraft(memberResponse, memberRequest)
	if memberResponse.Code != http.StatusForbidden {
		t.Fatalf("member plan draft update status = %d, want 403: %s", memberResponse.Code, memberResponse.Body.String())
	}

	request := withURLParam(newRequest(http.MethodPatch,
		"/api/projects/"+project.ID+"/autonomous/plan/draft", body), "id", project.ID)
	response := httptest.NewRecorder()
	testHandler.UpdateProjectAutonomousPlanDraft(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("admin plan draft update status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var result struct {
		Updated    bool   `json:"updated"`
		PlanDigest string `json:"plan_digest"`
		Revision   int64  `json:"revision"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatalf("decode updated plan response: %v", err)
	}
	if !result.Updated || result.Revision != storedPlan.Revision || len(result.PlanDigest) != 64 || result.PlanDigest == currentDigest {
		t.Fatalf("plan draft response = %+v; expected updated revision %d and new digest", result, storedPlan.Revision)
	}

	var persistedDescription, parentEpic, risk string
	var priority, maxAttempts int
	var capabilities, criteria, requirementIDs []byte
	if err := testPool.QueryRow(ctx, `
		SELECT description, parent_epic_key, risk_level, priority, max_attempts,
		       required_capabilities, acceptance_criteria, requirement_ids
		FROM autonomous_project_plan_node WHERE plan_id=$1 AND node_key='implement'
	`, storedPlan.ID).Scan(&persistedDescription, &parentEpic, &risk, &priority, &maxAttempts,
		&capabilities, &criteria, &requirementIDs); err != nil {
		t.Fatalf("reload edited implementation node: %v", err)
	}
	if persistedDescription != "Use the approved project boundaries." || parentEpic != "epic-core" ||
		risk != "high" || priority != 2 || maxAttempts != 4 {
		t.Fatalf("persisted implementation node fields = description:%q epic:%q risk:%q priority:%d attempts:%d",
			persistedDescription, parentEpic, risk, priority, maxAttempts)
	}
	var persistedCapabilities, persistedCriteria, persistedRequirementIDs []string
	for _, item := range []struct {
		raw  []byte
		dest *[]string
	}{
		{capabilities, &persistedCapabilities},
		{criteria, &persistedCriteria},
		{requirementIDs, &persistedRequirementIDs},
	} {
		if err := json.Unmarshal(item.raw, item.dest); err != nil {
			t.Fatalf("decode persisted plan node array %s: %v", item.raw, err)
		}
	}
	if !reflect.DeepEqual(persistedCapabilities, []string{"go", "postgres"}) ||
		!reflect.DeepEqual(persistedCriteria, []string{"The capability is implemented."}) ||
		!reflect.DeepEqual(persistedRequirementIDs, []string{"REQ-HANDLER-APPROVAL-1"}) {
		t.Fatalf("persisted implementation arrays = capabilities:%v criteria:%v requirements:%v",
			persistedCapabilities, persistedCriteria, persistedRequirementIDs)
	}
	var savedEdgeCount int
	if err := testPool.QueryRow(ctx, `
		SELECT count(*) FROM autonomous_project_plan_edge
		WHERE plan_id=$1 AND from_node_key='implement' AND to_node_key='verify' AND dependency_type='hard'
	`, storedPlan.ID).Scan(&savedEdgeCount); err != nil {
		t.Fatalf("reload edited dependency edge: %v", err)
	}
	if savedEdgeCount != 1 {
		t.Fatalf("persisted edited dependency edge count = %d, want 1", savedEdgeCount)
	}
	var canonicalDigest string
	if err := testPool.QueryRow(ctx, `SELECT plan_digest, autonomous_project_plan_digest(id) FROM autonomous_project_plan WHERE id=$1`, storedPlan.ID).Scan(&currentDigest, &canonicalDigest); err != nil {
		t.Fatalf("reload updated plan digest: %v", err)
	}
	if currentDigest != result.PlanDigest || currentDigest != canonicalDigest {
		t.Fatalf("stored plan digest = %q, response = %q, canonical = %q", currentDigest, result.PlanDigest, canonicalDigest)
	}

	staleRequest := withURLParam(newRequest(http.MethodPatch,
		"/api/projects/"+project.ID+"/autonomous/plan/draft", body), "id", project.ID)
	staleResponse := httptest.NewRecorder()
	testHandler.UpdateProjectAutonomousPlanDraft(staleResponse, staleRequest)
	if staleResponse.Code != http.StatusConflict {
		t.Fatalf("stale plan digest status = %d, want 409: %s", staleResponse.Code, staleResponse.Body.String())
	}

	t.Log("AUTONOMOUS_PLAN_DRAFT_UPDATE_HANDLER_PASS")
}

func testAutonomousTeamPlan() teamprovision.Plan {
	return teamprovision.Plan{
		Version:            1,
		Intent:             "Implement and independently verify project work",
		ImplementationRole: "backend_engineer",
		Roles: []teamprovision.RoleSpec{
			{Role: teamprovision.RoleProductManager, Family: "management", DisplayName: "Project manager", Required: true,
				Authority: teamprovision.RoleAuthorityBoundary{AllowedWriteGlobs: []string{}, CanExecuteShell: false, CanMutateRepo: false}},
			{Role: teamprovision.RoleBackendEngineer, Family: "engineering", DisplayName: "Backend engineer", Required: true,
				Authority: teamprovision.RoleAuthorityBoundary{AllowedWriteGlobs: []string{"server/**"}, CanExecuteShell: true, CanMutateRepo: true}},
			{Role: teamprovision.RoleQAEngineer, Family: "verification", DisplayName: "QA engineer", Required: true,
				Authority: teamprovision.RoleAuthorityBoundary{AllowedWriteGlobs: []string{}, CanApproveQA: true}},
		},
	}
}
