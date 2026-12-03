package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/testutil"
	"github.com/multica-ai/multica/server/internal/workflowruntime"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func TestSubmitProjectAutonomousScopingTurnQueuesProjectLeaderChat(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "autonomous scoping turn project")
	projectFixture := testutil.New(testPool, testWorkspaceID, testUserID)
	runtimeID := projectFixture.Runtime(t, "Autonomous scoping turn runtime")
	agentID := projectFixture.Agent(t, "Autonomous scoping turn agent", runtimeID)
	sessionID := projectFixture.ChatSession(t, agentID, testutil.Cols{
		"project_id":   project.ID,
		"session_kind": "autonomous_project_leader",
	})
	session, err := testHandler.Queries.GetChatSession(ctx, parseUUID(sessionID))
	if err != nil {
		t.Fatalf("load project leader session: %v", err)
	}
	agent, err := testHandler.Queries.GetAgent(ctx, parseUUID(agentID))
	if err != nil {
		t.Fatalf("load project leader agent: %v", err)
	}
	previousSessionFactory := testHandler.ProjectLeaderSession
	testHandler.ProjectLeaderSession = func(context.Context, pgtype.UUID, pgtype.UUID, pgtype.UUID) (db.ChatSession, db.Agent, error) {
		return session, agent, nil
	}
	t.Cleanup(func() { testHandler.ProjectLeaderSession = previousSessionFactory })
	t.Cleanup(func() {
		if err := projectorchestration.NewStore(testPool).CleanupProject(context.Background(), parseUUID(testWorkspaceID), parseUUID(project.ID)); err != nil {
			t.Errorf("clean project leader scoping project: %v", err)
		}
	})

	request := withURLParam(newRequest(http.MethodPost,
		"/api/projects/"+project.ID+"/autonomous/scoping/turn",
		map[string]string{"message": "Build a web catalog for independent bookstores."}), "id", project.ID)
	response := httptest.NewRecorder()
	testHandler.SubmitProjectAutonomousScopingTurn(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("submit scoping turn status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var out AutonomousScopingResponse
	if err := json.Unmarshal(response.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode scoping turn response: %v", err)
	}
	if out.TaskID == "" || out.SessionID != sessionID || out.PendingTaskID != out.TaskID || out.TurnCount != 1 || out.Status != "processing" {
		t.Fatalf("scoping turn response = %#v, want queued PM task, durable session, and first-turn state", out)
	}
	var taskCount int
	if err := testPool.QueryRow(ctx, `
		SELECT count(*) FROM agent_task_queue
		WHERE id=$1 AND chat_session_id=$2 AND agent_id=$3
	`, parseUUID(out.TaskID), parseUUID(sessionID), parseUUID(agentID)).Scan(&taskCount); err != nil {
		t.Fatalf("verify project leader scoping task: %v", err)
	}
	if taskCount != 1 {
		t.Fatalf("project leader scoping task count = %d, want 1", taskCount)
	}
}

func TestApproveProjectAutonomousScopingRejectsStaleDraftAndRecordsApproval(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "approve autonomous project scoping")
	projectID := parseUUID(project.ID)
	workspaceID := parseUUID(testWorkspaceID)
	specification := projectorchestration.ProjectSpecification{
		Goal: "Deliver a bookstore catalog.", Summary: "A focused searchable catalog.",
		Personas: []string{"Bookstore customers."}, ScopeIn: []string{"Search by title and author."},
		Requirements: []projectorchestration.SpecificationRequirement{{
			ID: "REQ-1", Text: "Customers can search the catalog.", Rationale: "Search is the core outcome.", Source: "project brief",
		}},
		NonFunctionalRequirements: []string{"Search completes within two seconds."},
		Constraints:               []string{"Use the existing web stack."}, NonGoals: []string{"No checkout."},
		DefinitionOfDone:     []string{"Search results match the query."},
		ArchitectureContract: projectorchestration.ArchitectureContract{TargetPlatforms: []string{"web"}},
	}
	draftJSON, err := json.Marshal(specification)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_scoping_state (
			workspace_id,project_id,readiness_score,missing_dimensions,turn_count,draft_spec,questions,status
		) VALUES ($1,$2,100,'[]'::jsonb,3,$3,'[]'::jsonb,'ready_for_approval')
	`, workspaceID, projectID, draftJSON); err != nil {
		t.Fatalf("seed ready scoping draft: %v", err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(ctx, `DELETE FROM autonomous_project_scoping_state WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		if err := projectorchestration.NewStore(testPool).CleanupProject(ctx, workspaceID, projectID); err != nil {
			t.Errorf("clean approved scoping project: %v", err)
		}
		purgeApprovalEventsForProject(t, projectID)
	})

	stale := specification
	stale.Summary = "A changed catalog scope."
	call := func(spec projectorchestration.ProjectSpecification) *httptest.ResponseRecorder {
		req := withURLParam(newRequestAs(testUserID, http.MethodPost,
			"/api/projects/"+project.ID+"/autonomous/scoping/approve", map[string]any{"specification": spec}), "id", project.ID)
		w := httptest.NewRecorder()
		testHandler.ApproveProjectAutonomousScoping(w, req)
		return w
	}
	response := call(stale)
	if response.Code != http.StatusConflict {
		t.Fatalf("stale scoping approval status = %d, want 409: %s", response.Code, response.Body.String())
	}
	var revisionCount, eventCount int
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM autonomous_project_specification_revision WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&revisionCount); err != nil {
		t.Fatalf("count revisions after stale request: %v", err)
	}
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM autonomous_project_approval_event WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&eventCount); err != nil {
		t.Fatalf("count approval events after stale request: %v", err)
	}
	if revisionCount != 0 || eventCount != 0 {
		t.Fatalf("stale draft created %d revisions and %d approval events, want none", revisionCount, eventCount)
	}

	response = call(specification)
	if response.Code != http.StatusOK {
		t.Fatalf("exact scoping approval status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var out approveProjectAutonomousScopingResponse
	if err := json.Unmarshal(response.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode scoping approval response: %v", err)
	}
	if !out.Approved || out.SpecificationRevisionID == "" || out.SpecificationRevision != 1 || len(out.SpecificationDigest) != 64 {
		t.Fatalf("scoping approval response = %+v, want approved revision and digest", out)
	}
	var approved, hasLedger bool
	if err := testPool.QueryRow(ctx, `
		SELECT autonomous_project_specification_approved(h.specification_revision_id),
		       s.status='approved'
		FROM autonomous_project_specification_head h
		JOIN autonomous_project_scoping_state s ON s.workspace_id=h.workspace_id AND s.project_id=h.project_id
		WHERE h.workspace_id=$1 AND h.project_id=$2
	`, workspaceID, projectID).Scan(&approved, &hasLedger); err != nil {
		t.Fatalf("verify approved specification head and scoping status: %v", err)
	}
	if !approved || !hasLedger {
		t.Fatalf("approved specification state = (head approved=%v, scoping approved=%v), want both true", approved, hasLedger)
	}
	if err := testPool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM autonomous_project_approval_event
			WHERE workspace_id=$1 AND project_id=$2 AND subject_type='specification_revision'
			  AND subject_id=$3 AND subject_revision=$4 AND subject_digest=$5
			  AND decision='approved' AND actor_type='human' AND actor_id=$6 AND origin='local'
		)
	`, workspaceID, projectID, out.SpecificationRevisionID, out.SpecificationRevision, out.SpecificationDigest, parseUUID(testUserID)).Scan(&hasLedger); err != nil {
		t.Fatalf("verify human approval ledger event: %v", err)
	}
	if !hasLedger {
		t.Fatal("scoping approval ledger event is missing or does not bind the active revision digest")
	}
	response = call(specification)
	if response.Code != http.StatusOK {
		t.Fatalf("idempotent approval retry status = %d, want 200: %s", response.Code, response.Body.String())
	}
	var retried approveProjectAutonomousScopingResponse
	if err := json.Unmarshal(response.Body.Bytes(), &retried); err != nil {
		t.Fatalf("decode idempotent approval response: %v", err)
	}
	if retried.SpecificationRevisionID != out.SpecificationRevisionID || retried.SpecificationRevision != out.SpecificationRevision || retried.SpecificationDigest != out.SpecificationDigest {
		t.Fatalf("retry approval response = %+v, want same revision and digest as initial approval %+v", retried, out)
	}
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM autonomous_project_specification_revision WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&revisionCount); err != nil {
		t.Fatalf("count revisions after approval retry: %v", err)
	}
	if err := testPool.QueryRow(ctx, `SELECT count(*) FROM autonomous_project_approval_event WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&eventCount); err != nil {
		t.Fatalf("count approval events after approval retry: %v", err)
	}
	if revisionCount != 1 || eventCount != 1 {
		t.Fatalf("approval retry left %d revisions and %d approval events, want one each", revisionCount, eventCount)
	}
}

func TestProjectLeaderCompletionPersistsSpecificationAndResumableSnapshot(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "project leader scoping completion")
	projectFixture := testutil.New(testPool, testWorkspaceID, testUserID)
	runtimeID := projectFixture.Runtime(t, "Project Leader completion runtime")
	agentID := projectFixture.Agent(t, "Project Leader completion agent", runtimeID)
	sessionID := projectFixture.ChatSession(t, agentID, testutil.Cols{
		"project_id": project.ID, "session_kind": "autonomous_project_leader",
	})
	taskIDText := projectFixture.Insert(t, "agent_task_queue", testutil.Cols{
		"runtime_id": runtimeID, "agent_id": agentID,
		"chat_session_id": sessionID, "status": "completed",
	})
	taskID := parseUUID(taskIDText)
	t.Cleanup(func() {
		if _, err := testPool.Exec(context.Background(), `DELETE FROM agent_task_queue WHERE id=$1`, taskID); err != nil {
			t.Errorf("clean Project Leader task: %v", err)
		}
		if err := projectorchestration.NewStore(testPool).CleanupProject(context.Background(), parseUUID(testWorkspaceID), parseUUID(project.ID)); err != nil {
			t.Errorf("clean Project Leader scoping completion project: %v", err)
		}
	})
	partialDraft, err := json.Marshal(projectorchestration.ProjectSpecification{
		Goal: "Build a web catalog for independent bookstores.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testPool.Exec(ctx, `
		INSERT INTO autonomous_project_scoping_state (workspace_id,project_id,readiness_score,missing_dimensions,turn_count,draft_spec,questions,status,pending_task_id)
		VALUES ($1,$2,12,'["personas","scope_in"]'::jsonb,1,$3,'[]'::jsonb,'processing',$4)
	`, parseUUID(testWorkspaceID), parseUUID(project.ID), partialDraft, taskID); err != nil {
		t.Fatalf("seed in-flight PM scoping turn: %v", err)
	}
	specification := projectorchestration.ProjectSpecification{
		Goal:                      "Deliver a searchable web catalog for independent bookstores.",
		Summary:                   "A focused catalog MVP for book discovery.",
		NonFunctionalRequirements: []string{"Search results load within two seconds."},
		Personas:                  []string{"Independent bookstore customers."},
		ScopeIn:                   []string{"Search books by title, author, and ISBN."},
		NonGoals:                  []string{"No marketplace checkout or payments."},
		Constraints:               []string{"Use the existing Multica web stack."},
		ArchitectureContract:      projectorchestration.ArchitectureContract{TargetPlatforms: []string{"web"}},
		Requirements: []projectorchestration.SpecificationRequirement{{
			ID: "REQ-CATALOG-SEARCH", Text: "Customers can find books by title, author, or ISBN.",
			Rationale: "Search is the first release's core user outcome.", Source: "project brief",
		}},
		DefinitionOfDone: []string{"Search results match the requested title, author, or ISBN."},
	}
	proposal := projectorchestration.ProjectLeaderSpecificationProposal{
		ProposalID: "completion-snapshot", Rationale: "The PM synthesized the supplied project scope.",
		Specification: specification,
	}
	responseJSON, err := json.Marshal(projectorchestration.ProjectLeaderResponse{
		Message: "The scoped project contract is ready for review.", SpecificationProposal: &proposal,
	})
	if err != nil {
		t.Fatal(err)
	}
	completion, err := json.Marshal(struct {
		Output string `json:"output"`
	}{Output: string(responseJSON)})
	if err != nil {
		t.Fatal(err)
	}
	if err := workflowruntime.NewMikaProjectLeaderExecutor(testPool, nil).ProcessCompletion(ctx, taskID, completion); err != nil {
		t.Fatalf("process completed PM specification proposal: %v", err)
	}
	request := withURLParam(newRequest(http.MethodGet, "/api/projects/"+project.ID+"/autonomous", nil), "id", project.ID)
	snapshot := httptest.NewRecorder()
	testHandler.GetProjectAutonomousControlCenter(snapshot, request)
	if snapshot.Code != http.StatusOK {
		t.Fatalf("load autonomous snapshot after PM completion: status=%d body=%s", snapshot.Code, snapshot.Body.String())
	}
	var out AutonomousProjectResponse
	if err := json.Unmarshal(snapshot.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode autonomous scoping snapshot: %v", err)
	}
	if out.Scoping == nil || out.Scoping.Status != "ready_for_approval" || out.Scoping.PendingTaskID != "" || out.Scoping.TurnCount != 1 {
		t.Fatalf("completed PM scoping snapshot = %+v, want ready, no pending task, and turn 1", out.Scoping)
	}
	if out.Scoping.ReadinessScore < projectorchestration.ScopingReadinessThreshold || len(out.Scoping.Questions) != 0 || out.Scoping.Specification == nil || out.Scoping.Specification.Goal != specification.Goal {
		t.Fatalf("resumable PM specification snapshot = %+v, want complete ready specification with no questions", out.Scoping)
	}
	var requestCount int
	if err := testPool.QueryRow(ctx, `
		SELECT count(*) FROM autonomous_project_change_request
		WHERE workspace_id=$1 AND project_id=$2 AND request_key='project-leader-specification:completion-snapshot'
	`, parseUUID(testWorkspaceID), parseUUID(project.ID)).Scan(&requestCount); err != nil {
		t.Fatalf("verify persisted approval proposal: %v", err)
	}
	if requestCount != 1 {
		t.Fatalf("persisted Project Leader proposals = %d, want one", requestCount)
	}
}
