package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestMergeDocumentSpecificationPreservesUnchangedSections(t *testing.T) {
	base := projectorchestration.ProjectSpecification{
		Goal: "old goal", Summary: "old summary", Personas: []string{"admin"}, ScopeIn: []string{"workspace sync"},
		Requirements: []projectorchestration.SpecificationRequirement{{ID: "REQ-1", Text: "retain requirement"}},
		NonGoals:     []string{"never delete user files"}, Constraints: []string{"retain constraint"},
		ArchitectureContract: projectorchestration.ArchitectureContract{TechnologyStack: []string{"Go"}, ForbiddenDeps: []string{"bad-lib"}},
	}
	patch := projectorchestration.ProjectSpecification{Goal: "new goal"}
	got, err := mergeDocumentSpecification(base, patch, []string{"goal"}, projectorchestration.CanonicalPRDPath)
	if err != nil {
		t.Fatal(err)
	}
	if got.Goal != "new goal" || got.Summary != base.Summary || len(got.Requirements) != 1 || got.Requirements[0].Text != "retain requirement" || len(got.NonGoals) != 1 || got.NonGoals[0] != base.NonGoals[0] || got.ArchitectureContract.TechnologyStack[0] != "Go" {
		t.Fatalf("partial PRD change lost unchanged specification data: %#v", got)
	}
}

func TestMergeDocumentSpecificationAppliesOnlyExplicitArchitectureField(t *testing.T) {
	base := projectorchestration.ProjectSpecification{Constraints: []string{"current constraint"}, ArchitectureContract: projectorchestration.ArchitectureContract{TechnologyStack: []string{"Go"}, ForbiddenDeps: []string{"old"}, TargetPlatforms: []string{"linux"}}}
	patch := projectorchestration.ProjectSpecification{ArchitectureContract: projectorchestration.ArchitectureContract{ForbiddenDeps: []string{"new"}}}
	got, err := mergeDocumentSpecification(base, patch, []string{"architecture_contract.forbidden_deps"}, projectorchestration.CanonicalArchitecturePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ArchitectureContract.ForbiddenDeps) != 1 || got.ArchitectureContract.ForbiddenDeps[0] != "new" || got.ArchitectureContract.TechnologyStack[0] != "Go" || got.ArchitectureContract.TargetPlatforms[0] != "linux" || got.Constraints[0] != "current constraint" {
		t.Fatalf("partial architecture change lost unchanged fields: %#v", got)
	}
	if _, err := mergeDocumentSpecification(base, patch, []string{"scope_in"}, projectorchestration.CanonicalArchitecturePath); err == nil {
		t.Fatal("field outside architecture document accepted")
	}
	if _, err := mergeDocumentSpecification(base, patch, []string{"architecture_contract.forbidden_deps", "architecture_contract.forbidden_deps"}, projectorchestration.CanonicalArchitecturePath); err == nil {
		t.Fatal("duplicate changed field accepted")
	}
}

func TestMergeDocumentPlanCombinesDisjointTaskEdits(t *testing.T) {
	base := projectorchestration.Plan{
		Goal: "Deliver the catalog",
		Nodes: []projectorchestration.NodeSpec{
			{Key: "build", Title: "Build catalog", Description: "Implement search"},
			{Key: "review", Title: "Review catalog", Description: "Review search"},
		},
		Edges: []projectorchestration.EdgeSpec{{From: "build", To: "review", Type: projectorchestration.DependencyHard}},
	}
	disk := base
	disk.Nodes = append([]projectorchestration.NodeSpec(nil), base.Nodes...)
	disk.Nodes[1].Title = "Review searchable catalog"
	current := base
	current.Nodes = append([]projectorchestration.NodeSpec(nil), base.Nodes...)
	current.Nodes[0].Description = "Implement indexed search"
	got, err := mergeDocumentPlan(base, disk, current)
	if err != nil {
		t.Fatal(err)
	}
	if got.Nodes[0].Description != "Implement indexed search" || got.Nodes[1].Title != "Review searchable catalog" || len(got.Edges) != 1 {
		t.Fatalf("disjoint plan edits were not merged: %+v", got)
	}
}

func TestMergeDocumentPlanRejectsConflictingTaskEdits(t *testing.T) {
	base := projectorchestration.Plan{Nodes: []projectorchestration.NodeSpec{{Key: "build", Title: "Build catalog"}}}
	disk := projectorchestration.Plan{Nodes: []projectorchestration.NodeSpec{{Key: "build", Title: "Build searchable catalog"}}}
	current := projectorchestration.Plan{Nodes: []projectorchestration.NodeSpec{{Key: "build", Title: "Build indexed catalog"}}}
	if _, err := mergeDocumentPlan(base, disk, current); err == nil {
		t.Fatal("same task edited differently on disk and in Multica was accepted")
	}
}

func TestReviewDocSyncSpecificationStagesLinkedPlanWithoutApprovingEither(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	project := createProjectPermissionTestProject(t, "doc sync active plan scope revision")
	workspaceID, projectID := parseUUID(testWorkspaceID), parseUUID(project.ID)
	store := projectorchestration.NewStore(testPool)
	baseSpec := projectorchestration.ProjectSpecification{
		Goal: "Deliver current scope", Summary: "Current approved scope",
		Requirements:     []projectorchestration.SpecificationRequirement{{ID: "REQ-DOCSYNC-1", Text: "Build the requested feature.", Rationale: "It is required.", Source: "brief"}},
		DefinitionOfDone: []string{"The requested feature works."},
	}
	specRevision, err := store.CreateSpecificationRevision(context.Background(), workspaceID, projectID, "project_bootstrap", "doc-sync-stage-spec-"+uuid.NewString(), baseSpec, true)
	if err != nil {
		t.Fatalf("create current approved specification: %v", err)
	}
	approveProjectSpecificationFixture(t, project.ID, specRevision)
	plan, err := store.PersistPlan(context.Background(), workspaceID, projectID, "doc-sync-stage-plan-"+uuid.NewString(), "test planner", "test-model", projectorchestration.Plan{
		Version: projectorchestration.CurrentPlanVersion, Goal: baseSpec.Goal, Specification: baseSpec.LegacySpecification(),
		SpecificationRevisionID: specRevision.ID, Policy: projectorchestration.DefaultPolicy(),
		Nodes: []projectorchestration.NodeSpec{
			{Key: "implement", Kind: projectorchestration.NodeImplementation, Title: "Implement feature", RequirementIDs: []string{"REQ-DOCSYNC-1"}, AcceptanceCriteria: []string{"Feature is implemented."}, Risk: projectorchestration.RiskLow, MaxAttempts: 2},
			{Key: "review", Kind: projectorchestration.NodeReview, Title: "Review feature", RequirementIDs: []string{"REQ-DOCSYNC-1"}, AcceptanceCriteria: []string{"Feature is reviewed."}, Risk: projectorchestration.RiskLow, MaxAttempts: 2},
		},
		Edges: []projectorchestration.EdgeSpec{{From: "implement", To: "review", Type: projectorchestration.DependencyHard}},
	})
	if err != nil {
		t.Fatalf("create current plan: %v", err)
	}
	approveProjectPlanFixture(t, project.ID, plan)
	t.Cleanup(func() {
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_doc_sync_state WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_doc_sync_outbox WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		purgeApprovalEventsForProject(t, projectID)
		if err := store.CleanupProject(context.Background(), workspaceID, projectID); err != nil {
			t.Errorf("clean doc sync plan fixture: %v", err)
		}
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_specification_head WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_specification_revision WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_control WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
	})
	var baseSpecDigest string
	if err := testPool.QueryRow(context.Background(), `SELECT autonomous_project_specification_digest($1::uuid)`, specRevision.ID).Scan(&baseSpecDigest); err != nil {
		t.Fatalf("read base spec digest: %v", err)
	}
	docTree, err := projectorchestration.RenderCanonicalDocs(projectorchestration.CanonicalDocsInput{
		WorkspaceID: testWorkspaceID, ProjectID: project.ID, Specification: baseSpec,
		SpecificationRev: specRevision.Revision, SpecificationDigest: baseSpecDigest,
	})
	if err != nil {
		t.Fatalf("render disk baseline: %v", err)
	}
	content := strings.Replace(docTree.Documents[0].Content, `# "Deliver current scope"`, `# "Deliver the revised scope"`, 1)
	contentHash := sha256.Sum256([]byte(content))
	contentDigest := hex.EncodeToString(contentHash[:])
	var inboxID int64
	if err := testPool.QueryRow(context.Background(), `INSERT INTO autonomous_project_doc_sync_inbox(workspace_id,project_id,daemon_id,document_path,content,content_digest,last_synced_digest) VALUES($1,$2,'fixture-daemon','docs/PRD.md',$3,$4,NULL) RETURNING id`, workspaceID, projectID, content, contentDigest).Scan(&inboxID); err != nil {
		t.Fatalf("insert disk suggestion: %v", err)
	}
	body := map[string]any{
		"decision": "stage_specification", "content_digest": contentDigest, "rationale": "Review the disk-originated scope update.",
		"base_specification_revision": specRevision.Revision, "base_specification_digest": baseSpecDigest,
		"base_plan_revision": plan.Revision, "base_plan_digest": plan.PlanDigest, "plan": plan.Plan,
	}
	req := withURLParams(newRequest(http.MethodPost, "/api/projects/"+project.ID+"/autonomous/doc-sync/inbox/"+strconv.FormatInt(inboxID, 10)+"/review", body), "id", project.ID, "inboxID", strconv.FormatInt(inboxID, 10))
	w := httptest.NewRecorder()
	controlBlocker, err := testPool.Begin(context.Background())
	if err != nil {
		t.Fatalf("begin control lock blocker: %v", err)
	}
	defer controlBlocker.Rollback(context.Background())
	var locked bool
	if err := controlBlocker.QueryRow(context.Background(), `SELECT true FROM autonomous_project_control WHERE workspace_id=$1 AND project_id=$2 FOR UPDATE`, workspaceID, projectID).Scan(&locked); err != nil {
		t.Fatalf("hold project control lock: %v", err)
	}
	reviewDone := make(chan struct{})
	go func() {
		testHandler.ReviewProjectDocSyncInbox(w, req)
		close(reviewDone)
	}()
	deadline := time.Now().Add(3 * time.Second)
	waitingForControl := false
	for time.Now().Before(deadline) {
		if err := testPool.QueryRow(context.Background(), `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND query LIKE 'SELECT true FROM autonomous_project_control%')`).Scan(&waitingForControl); err != nil {
			t.Fatalf("observe document review control lock: %v", err)
		}
		if waitingForControl {
			break
		}
		select {
		case <-reviewDone:
			t.Fatalf("document review completed without waiting for the project control lock: %d %s", w.Code, w.Body.String())
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !waitingForControl {
		_ = controlBlocker.Rollback(context.Background())
		<-reviewDone
		t.Fatal("document review did not wait for the common project control lock")
	}
	probeTx, err := testPool.Begin(context.Background())
	if err != nil {
		t.Fatalf("begin inbox lock probe: %v", err)
	}
	var probedID int64
	if err := probeTx.QueryRow(context.Background(), `SELECT id FROM autonomous_project_doc_sync_inbox WHERE id=$1 FOR UPDATE NOWAIT`, inboxID).Scan(&probedID); err != nil {
		_ = probeTx.Rollback(context.Background())
		t.Fatalf("review locked inbox before acquiring control lock: %v", err)
	}
	if err := probeTx.Commit(context.Background()); err != nil {
		t.Fatalf("commit inbox lock probe: %v", err)
	}
	if err := controlBlocker.Commit(context.Background()); err != nil {
		t.Fatalf("release project control lock: %v", err)
	}
	<-reviewDone
	if w.Code != http.StatusAccepted {
		t.Fatalf("stage active-plan specification review = %d: %s", w.Code, w.Body.String())
	}
	var response struct {
		Status                  string `json:"status"`
		ChangeRequestID         string `json:"change_request_id"`
		SpecificationRevisionID string `json:"specification_revision_id"`
		SpecificationDigest     string `json:"specification_digest"`
		PlanID                  string `json:"plan_id"`
		PlanRevision            int64  `json:"plan_revision"`
		PlanDigest              string `json:"plan_digest"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode staged review response: %v", err)
	}
	if response.Status != "staged" || response.ChangeRequestID == "" || response.SpecificationRevisionID == "" || response.SpecificationDigest == "" || response.PlanID == "" || response.PlanRevision != plan.Revision+1 || response.PlanDigest == "" {
		t.Fatalf("incomplete staged spec/plan response: %+v", response)
	}
	var headRevision string
	if err := testPool.QueryRow(context.Background(), `SELECT specification_revision_id::text FROM autonomous_project_specification_head WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&headRevision); err != nil {
		t.Fatalf("read specification head: %v", err)
	}
	var newSpecApproved bool
	if err := testPool.QueryRow(context.Background(), `SELECT autonomous_project_specification_approved($1::uuid)`, response.SpecificationRevisionID).Scan(&newSpecApproved); err != nil {
		t.Fatalf("check proposed specification approval: %v", err)
	}
	var newPlanStatus, newPlanGoal string
	var newPlanSpecRevision string
	if err := testPool.QueryRow(context.Background(), `SELECT status,goal,specification_revision_id::text FROM autonomous_project_plan WHERE id=$1::uuid`, response.PlanID).Scan(&newPlanStatus, &newPlanGoal, &newPlanSpecRevision); err != nil {
		t.Fatalf("read staged plan: %v", err)
	}
	var inboxStatus, priorPlanStatus string
	if err := testPool.QueryRow(context.Background(), `SELECT status FROM autonomous_project_doc_sync_inbox WHERE id=$1`, inboxID).Scan(&inboxStatus); err != nil {
		t.Fatalf("read staged inbox status: %v", err)
	}
	if err := testPool.QueryRow(context.Background(), `SELECT status FROM autonomous_project_plan WHERE id=$1::uuid`, plan.ID).Scan(&priorPlanStatus); err != nil {
		t.Fatalf("read prior plan status: %v", err)
	}
	if headRevision != specRevision.ID || newSpecApproved || newPlanStatus != "awaiting_approval" || newPlanGoal != "Deliver the revised scope" || newPlanSpecRevision != response.SpecificationRevisionID || inboxStatus != "staged" || priorPlanStatus != "active" {
		t.Fatalf("staging changed approval/head state unexpectedly: head=%s specApproved=%v candidate=(%s,%s,%s) inbox=%s priorPlan=%s", headRevision, newSpecApproved, newPlanStatus, newPlanGoal, newPlanSpecRevision, inboxStatus, priorPlanStatus)
	}
}
