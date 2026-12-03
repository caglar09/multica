package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/multica-ai/multica/server/internal/daemon"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
)

func TestProjectDocSyncFilesystemHTTPDatabaseRoundTrip(t *testing.T) {
	if testHandler == nil || testPool == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()
	project := createProjectPermissionTestProject(t, "doc sync full round trip")
	workspaceID, projectID := parseUUID(testWorkspaceID), parseUUID(project.ID)
	root := t.TempDir()
	daemonID := "doc-sync-e2e-" + uuid.NewString()
	var runtimeID string
	if err := testPool.QueryRow(ctx, `INSERT INTO agent_runtime(workspace_id,daemon_id,name,runtime_mode,provider,status,device_info,metadata,owner_id,last_seen_at) VALUES($1,$2,'Doc sync e2e','local','claude','online','doc sync integration test','{}'::jsonb,$3,now()) RETURNING id`, workspaceID, daemonID, testUserID).Scan(&runtimeID); err != nil {
		t.Fatalf("insert daemon runtime: %v", err)
	}
	resourceRef, _ := json.Marshal(map[string]string{"daemon_id": daemonID, "local_path": root, "execution_mode": "in_place"})
	if _, err := testPool.Exec(ctx, `INSERT INTO project_resource(workspace_id,project_id,resource_type,resource_ref,created_by) VALUES($1,$2,'local_directory',$3::jsonb,$4)`, workspaceID, projectID, resourceRef, testUserID); err != nil {
		t.Fatalf("attach daemon-owned project directory: %v", err)
	}
	store := projectorchestration.NewStore(testPool)
	spec := projectorchestration.ProjectSpecification{
		Goal: "Deliver the original scope", Summary: "Approved project scope",
		Requirements:     []projectorchestration.SpecificationRequirement{{ID: "REQ-DOCSYNC-E2E", Text: "Provide a searchable catalog.", Rationale: "Operators need to find records.", Source: "brief"}},
		DefinitionOfDone: []string{"Catalog search is reviewed."},
	}
	specRevision, err := store.CreateSpecificationRevision(ctx, workspaceID, projectID, "project_bootstrap", "doc-sync-e2e-spec-"+uuid.NewString(), spec, true)
	if err != nil {
		t.Fatalf("create initial specification: %v", err)
	}
	approveProjectSpecificationFixture(t, project.ID, specRevision)
	plan, err := store.PersistPlan(ctx, workspaceID, projectID, "doc-sync-e2e-plan-"+uuid.NewString(), "test planner", "test-model", projectorchestration.Plan{
		Version: projectorchestration.CurrentPlanVersion, Goal: spec.Goal, Specification: spec.LegacySpecification(), SpecificationRevisionID: specRevision.ID, Policy: projectorchestration.DefaultPolicy(),
		Nodes: []projectorchestration.NodeSpec{
			{Key: "build", Kind: projectorchestration.NodeImplementation, Title: "Build catalog", Description: "Implement catalog search", RequirementIDs: []string{"REQ-DOCSYNC-E2E"}, AcceptanceCriteria: []string{"Search returns matching records."}, Risk: projectorchestration.RiskLow, MaxAttempts: 2},
			{Key: "review", Kind: projectorchestration.NodeReview, Title: "Review catalog", Description: "Review search behavior", RequirementIDs: []string{"REQ-DOCSYNC-E2E"}, AcceptanceCriteria: []string{"Search behavior passes review."}, Risk: projectorchestration.RiskLow, MaxAttempts: 2},
		}, Edges: []projectorchestration.EdgeSpec{{From: "build", To: "review", Type: projectorchestration.DependencyHard}},
	})
	if err != nil {
		t.Fatalf("create initial plan: %v", err)
	}
	t.Cleanup(func() {
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_doc_sync_state WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_doc_sync_outbox WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM project_resource WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		purgeApprovalEventsForProject(t, projectID)
		if err := store.CleanupProject(context.Background(), workspaceID, projectID); err != nil {
			t.Errorf("clean doc sync round-trip plans: %v", err)
		}
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_specification_head WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_specification_revision WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM autonomous_project_control WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID)
		_, _ = testPool.Exec(context.Background(), `DELETE FROM agent_runtime WHERE id=$1`, runtimeID)
	})

	router := chi.NewRouter()
	router.Post("/api/daemon/runtimes/{runtimeID}/doc-sync/watch", testHandler.ListProjectDocSyncWatch)
	router.Post("/api/daemon/runtimes/{runtimeID}/doc-sync/ingest", testHandler.IngestProjectDocSync)
	router.Post("/api/daemon/runtimes/{runtimeID}/doc-sync/claim", testHandler.ClaimProjectDocSync)
	router.Post("/api/daemon/runtimes/{runtimeID}/doc-sync/{jobID}/ack", testHandler.AckProjectDocSync)
	router.Get("/api/projects/{id}/autonomous/doc-sync/inbox", testHandler.ListProjectDocSyncInbox)
	router.Get("/api/projects/{id}/autonomous/doc-sync/status", testHandler.GetProjectDocSyncStatus)
	router.Post("/api/projects/{id}/autonomous/doc-sync/inbox/{inboxID}/review", testHandler.ReviewProjectDocSyncInbox)
	router.Post("/api/projects/{id}/autonomous/spec/approve", testHandler.ApproveProjectSpecification)
	router.Post("/api/projects/{id}/autonomous/plan/approve", testHandler.ApproveProjectAutonomousPlan)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-User-ID", testUserID)
		r.Header.Set("X-Workspace-ID", testWorkspaceID)
		router.ServeHTTP(w, r)
	}))
	defer server.Close()
	client := daemon.NewClient(server.URL)
	worker := daemon.New(daemon.Config{ServerBaseURL: server.URL, WorkspacesRoot: filepath.Join(root, ".daemon-state")}, nil)
	approveProjectPlanFixture(t, project.ID, plan)
	drain := func() int {
		delivered := 0
		for i := 0; i < 10; i++ {
			var pending int
			if err := testPool.QueryRow(ctx, `SELECT count(*) FROM autonomous_project_doc_sync_outbox WHERE workspace_id=$1 AND project_id=$2 AND target_daemon_id=$3 AND delivered_at IS NULL AND (lease_until IS NULL OR lease_until<now())`, workspaceID, projectID, daemonID).Scan(&pending); err != nil {
				t.Fatalf("count pending document sync events: %v", err)
			}
			if pending == 0 {
				break
			}
			worker.SyncProjectDocsForRuntime(ctx, runtimeID)
			delivered++
		}
		return delivered
	}
	if delivered := drain(); delivered == 0 {
		t.Fatal("approved spec/plan produced no canonical write event")
	}
	prdPath := filepath.Join(root, filepath.FromSlash(projectorchestration.CanonicalPRDPath))
	prd, err := os.ReadFile(prdPath)
	if err != nil {
		t.Fatalf("read initial canonical PRD: %v", err)
	}
	editedPRD := strings.Replace(string(prd), `# "Deliver the original scope"`, `# "Deliver the revised scope"`, 1)
	if editedPRD == string(prd) {
		t.Fatal("test PRD edit did not match canonical source")
	}
	if err := os.WriteFile(prdPath, []byte(editedPRD), 0o600); err != nil {
		t.Fatalf("edit canonical PRD on disk: %v", err)
	}
	digestBytes := sha256.Sum256([]byte(editedPRD))
	diskDigest := hex.EncodeToString(digestBytes[:])
	worker.SyncProjectDocsForRuntime(ctx, runtimeID)
	var appliedGoal string
	var appliedRevision int64
	if err := testPool.QueryRow(ctx, `SELECT r.goal,r.revision FROM autonomous_project_specification_head h JOIN autonomous_project_specification_revision r ON r.id=h.specification_revision_id WHERE h.workspace_id=$1 AND h.project_id=$2`, workspaceID, projectID).Scan(&appliedGoal, &appliedRevision); err != nil || appliedGoal != "Deliver the revised scope" {
		t.Fatalf("owner PRD edit was not applied directly: goal=%q revision=%d err=%v", appliedGoal, appliedRevision, err)
	}
	var appliedInboxStatus string
	if err := testPool.QueryRow(ctx, `SELECT status FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2 AND document_path=$3 AND content_digest=$4`, workspaceID, projectID, projectorchestration.CanonicalPRDPath, diskDigest).Scan(&appliedInboxStatus); err != nil || appliedInboxStatus != "accepted" {
		t.Fatalf("owner PRD inbox status=%q err=%v", appliedInboxStatus, err)
	}
	var ledgerActor, ledgerEndpoint string
	if err := testPool.QueryRow(ctx, `SELECT actor_type,source_endpoint FROM autonomous_project_approval_event WHERE workspace_id=$1 AND project_id=$2 AND subject_type='specification_revision' AND subject_revision=$3 AND decision='approved' AND origin='local' ORDER BY acted_at DESC,id DESC LIMIT 1`, workspaceID, projectID, appliedRevision).Scan(&ledgerActor, &ledgerEndpoint); err != nil || ledgerActor != "human" || ledgerEndpoint != "daemon:doc_sync" {
		t.Fatalf("owner PRD approval ledger actor=%q endpoint=%q err=%v", ledgerActor, ledgerEndpoint, err)
	}
	finalPRD, err := os.ReadFile(prdPath)
	if err != nil || !strings.Contains(string(finalPRD), `# "Deliver the revised scope"`) {
		t.Fatalf("accepted PRD edit was not written back: err=%v content=%s", err, finalPRD)
	}
	secondDaemonID := "doc-sync-unacknowledged-" + uuid.NewString()
	secondResourceRef, _ := json.Marshal(map[string]string{"daemon_id": secondDaemonID, "local_path": filepath.Join(root, "second-daemon"), "execution_mode": "in_place"})
	if _, err := testPool.Exec(ctx, `INSERT INTO project_resource(workspace_id,project_id,resource_type,resource_ref,created_by) VALUES($1,$2,'local_directory',$3::jsonb,$4)`, workspaceID, projectID, secondResourceRef, testUserID); err != nil {
		t.Fatalf("attach unacknowledged second project directory: %v", err)
	}
	statusRequest, _ := http.NewRequest(http.MethodGet, server.URL+"/api/projects/"+project.ID+"/autonomous/doc-sync/status", nil)
	statusRequest.Header.Set("X-User-ID", testUserID)
	statusRequest.Header.Set("X-Workspace-ID", testWorkspaceID)
	statusResponse, err := server.Client().Do(statusRequest)
	if err != nil {
		t.Fatalf("get compact doc sync status: %v", err)
	}
	var statusAggregate struct {
		Sync struct {
			Status        string `json:"status"`
			PendingOutbox int    `json:"pending_outbox"`
			PendingInbox  int    `json:"pending_inbox"`
			Documents     []struct {
				DaemonID string `json:"daemon_id"`
				Path     string `json:"path"`
				Status   string `json:"status"`
			} `json:"documents"`
		} `json:"sync"`
	}
	if err := json.NewDecoder(statusResponse.Body).Decode(&statusAggregate); err != nil {
		statusResponse.Body.Close()
		t.Fatalf("decode compact doc sync status: %v", err)
	}
	statusResponse.Body.Close()
	if statusResponse.StatusCode != http.StatusOK || statusAggregate.Sync.PendingInbox != 0 || len(statusAggregate.Sync.Documents) == 0 {
		t.Fatalf("compact status omitted accepted local edit state: code=%d status=%+v", statusResponse.StatusCode, statusAggregate)
	}
	tasksPath := filepath.Join(root, filepath.FromSlash(projectorchestration.CanonicalTasksPath))
	currentTasks, err := os.ReadFile(tasksPath)
	if err != nil {
		t.Fatalf("read canonical TASKS for edit: %v", err)
	}
	if !strings.Contains(string(currentTasks), `- [ ] {"key":"build"`) || !strings.Contains(string(currentTasks), `- [ ] {"key":"review"`) {
		t.Fatalf("TASKS did not reflect incomplete database state: %s", currentTasks)
	}
	editedTasks := strings.Replace(string(currentTasks), `"title":"Review catalog"`, `"title":"Review searchable catalog"`, 1)
	if editedTasks == string(currentTasks) {
		t.Fatal("test TASKS edit did not match canonical node JSON")
	}
	if err := os.WriteFile(tasksPath, []byte(editedTasks), 0o600); err != nil {
		t.Fatalf("edit canonical TASKS on disk: %v", err)
	}
	digestBytes = sha256.Sum256([]byte(editedTasks))
	tasksDigest := hex.EncodeToString(digestBytes[:])
	worker.SyncProjectDocsForRuntime(ctx, runtimeID)
	var appliedTaskTitle, tasksInboxStatus, planActor, planEndpoint string
	if err := testPool.QueryRow(ctx, `SELECT title FROM autonomous_project_plan_node WHERE plan_id=(SELECT id FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2 ORDER BY revision DESC LIMIT 1) AND node_key='review'`, workspaceID, projectID).Scan(&appliedTaskTitle); err != nil || appliedTaskTitle != "Review searchable catalog" {
		t.Fatalf("owner TASKS edit was not applied directly: title=%q err=%v", appliedTaskTitle, err)
	}
	if err := testPool.QueryRow(ctx, `SELECT status FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2 AND document_path=$3 AND content_digest=$4`, workspaceID, projectID, projectorchestration.CanonicalTasksPath, tasksDigest).Scan(&tasksInboxStatus); err != nil || tasksInboxStatus != "accepted" {
		t.Fatalf("owner TASKS inbox status=%q err=%v", tasksInboxStatus, err)
	}
	if err := testPool.QueryRow(ctx, `SELECT actor_type,source_endpoint FROM autonomous_project_approval_event WHERE workspace_id=$1 AND project_id=$2 AND subject_type='plan' AND decision='approved' AND origin='local' ORDER BY acted_at DESC,id DESC LIMIT 1`, workspaceID, projectID).Scan(&planActor, &planEndpoint); err != nil || planActor != "human" || planEndpoint != "daemon:doc_sync" {
		t.Fatalf("owner TASKS approval ledger actor=%q endpoint=%q err=%v", planActor, planEndpoint, err)
	}
	finalTasks, err := os.ReadFile(tasksPath)
	if err != nil || !strings.Contains(string(finalTasks), `"title":"Review searchable catalog"`) || !strings.Contains(string(finalTasks), `- [ ] {"key":"build"`) {
		t.Fatalf("approved TASKS candidate not written back: err=%v content=%s", err, finalTasks)
	}

	// A user's TASKS edit and a newly approved platform plan change to a
	// different node field merge as one owner-authorized plan revision.
	currentStoredPlan, exists, err := store.LoadLatestPlan(ctx, workspaceID, projectID)
	if err != nil || !exists {
		t.Fatalf("load current approved plan for platform edit: exists=%v err=%v", exists, err)
	}
	mergedPlanInput := currentStoredPlan.Plan
	mergedPlanInput.Nodes = append([]projectorchestration.NodeSpec(nil), currentStoredPlan.Plan.Nodes...)
	mergedPlanInput.Nodes[0].Description = "Platform revised implementation detail"
	mergedPlan, err := store.PersistPlan(ctx, workspaceID, projectID, "doc-sync-e2e-platform-merge-"+uuid.NewString(), "test planner", "test-model", mergedPlanInput)
	if err != nil {
		t.Fatalf("persist platform merge plan: %v", err)
	}
	approveProjectPlanFixture(t, project.ID, mergedPlan)
	localTasksEdit := strings.Replace(string(finalTasks), `"title":"Review searchable catalog"`, `"title":"Review locally edited catalog"`, 1)
	if localTasksEdit == string(finalTasks) {
		t.Fatal("local TASKS merge edit did not match canonical node")
	}
	if err := os.WriteFile(tasksPath, []byte(localTasksEdit), 0o600); err != nil {
		t.Fatalf("write local TASKS merge edit: %v", err)
	}
	if delivered := drain(); delivered == 0 {
		t.Fatal("platform plan change did not run TASKS three-way merge")
	}
	mergedTasks, err := os.ReadFile(tasksPath)
	if err != nil {
		t.Fatalf("read merged TASKS: %v", err)
	}
	for _, want := range []string{`"title":"Review locally edited catalog"`, `"description":"Platform revised implementation detail"`, `- [ ] {"key":"build"`} {
		if !strings.Contains(string(mergedTasks), want) {
			t.Fatalf("merged TASKS omitted %q:\n%s", want, mergedTasks)
		}
	}
	localDigestBytes := sha256.Sum256([]byte(localTasksEdit))
	localTasksDigest := hex.EncodeToString(localDigestBytes[:])
	var mergedInboxStatus string
	if err := testPool.QueryRow(ctx, `SELECT status FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2 AND document_path=$3 AND content_digest=$4`, workspaceID, projectID, projectorchestration.CanonicalTasksPath, localTasksDigest).Scan(&mergedInboxStatus); err != nil || mergedInboxStatus != "accepted" {
		t.Fatalf("merged TASKS was not directly accepted: status=%q err=%v", mergedInboxStatus, err)
	}
	if _, err := testPool.Exec(ctx, `INSERT INTO autonomous_project_doc_sync_outbox(workspace_id,project_id,target_daemon_id,event_type,event_key) VALUES($1,$2,$3,'render_canonical_docs',$4)`, workspaceID, projectID, daemonID, "proposal-hold-"+uuid.NewString()); err != nil {
		t.Fatalf("queue proposal hold probe: %v", err)
	}
	worker.SyncProjectDocsForRuntime(ctx, runtimeID)
	afterProposalHold, err := os.ReadFile(tasksPath)
	if err != nil || string(afterProposalHold) != string(mergedTasks) {
		t.Fatalf("pending merged proposal was overwritten: err=%v", err)
	}

	if _, err := testPool.Exec(ctx, `INSERT INTO autonomous_project_doc_sync_outbox(workspace_id,project_id,target_daemon_id,event_type,event_key) VALUES($1,$2,$3,'render_canonical_docs',$4)`, workspaceID, projectID, daemonID, "concurrent-edit-"+uuid.NewString()); err != nil {
		t.Fatalf("queue conflict probe: %v", err)
	}
	queuedSync := getProjectDocSyncSummary(t, server.Client(), server.URL, project.ID)
	if queuedSync.Status != "syncing" || queuedSync.PendingOutbox == 0 {
		t.Fatalf("sync aggregate did not expose queued outbox work: %+v", queuedSync)
	}
	conflictJob, err := client.ClaimProjectDocSync(ctx, runtimeID)
	if err != nil || conflictJob == nil {
		t.Fatalf("claim conflict probe: job=%v err=%v", conflictJob, err)
	}
	concurrentEdit := string(finalPRD) + "\nUser edit after the approved sync job was claimed.\n"
	if err := os.WriteFile(prdPath, []byte(concurrentEdit), 0o600); err != nil {
		t.Fatalf("write concurrent user edit: %v", err)
	}
	conflicts, err := daemon.WriteCanonicalDocuments(conflictJob.RootPath, conflictJob.Documents, conflictJob.PreviousDigests)
	if err != nil || len(conflicts) != 1 || conflicts[0].Path != projectorchestration.CanonicalPRDPath {
		t.Fatalf("writer did not preserve in-flight concurrent edit: conflicts=%+v err=%v", conflicts, err)
	}
	actualAfterConflict, err := os.ReadFile(prdPath)
	if err != nil || string(actualAfterConflict) != concurrentEdit {
		t.Fatalf("concurrent user edit was overwritten: content=%q err=%v", actualAfterConflict, err)
	}
	if err := client.AckProjectDocSync(ctx, runtimeID, *conflictJob, conflicts, nil); err != nil {
		t.Fatalf("ack conflict probe: %v", err)
	}
	var syncStatus string
	if err := testPool.QueryRow(ctx, `SELECT sync_status FROM autonomous_project_doc_sync_state WHERE workspace_id=$1 AND project_id=$2 AND daemon_id=$3 AND document_path=$4`, workspaceID, projectID, daemonID, projectorchestration.CanonicalPRDPath).Scan(&syncStatus); err != nil || syncStatus != "conflict" {
		t.Fatalf("in-flight concurrent edit sync status=%q err=%v", syncStatus, err)
	}
	conflictedSync := getProjectDocSyncSummary(t, server.Client(), server.URL, project.ID)
	if conflictedSync.Status != "conflict" || len(conflictedSync.Documents) == 0 {
		t.Fatalf("sync aggregate did not expose path conflict: %+v", conflictedSync)
	}
}

type docSyncSummary struct {
	Status        string `json:"status"`
	PendingOutbox int    `json:"pending_outbox"`
	PendingInbox  int    `json:"pending_inbox"`
	Documents     []struct {
		Path   string `json:"path"`
		Status string `json:"status"`
	} `json:"documents"`
}

func getProjectDocSyncSummary(t *testing.T, client *http.Client, baseURL, projectID string) docSyncSummary {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, baseURL+"/api/projects/"+projectID+"/autonomous/doc-sync/inbox", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-User-ID", testUserID)
	req.Header.Set("X-Workspace-ID", testWorkspaceID)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("get document sync summary: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("get document sync summary returned %d: %s", resp.StatusCode, raw)
	}
	var payload struct {
		Sync docSyncSummary `json:"sync"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode document sync summary: %v", err)
	}
	return payload.Sync
}

func postProjectDocSyncJSON(t *testing.T, client *http.Client, baseURL, path string, body []byte, out any) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, baseURL+path, strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-User-ID", testUserID)
	req.Header.Set("X-Workspace-ID", testWorkspaceID)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode < 300 {
		if err := json.Unmarshal(responseBody, out); err != nil {
			t.Fatalf("decode POST %s response: %v", path, err)
		}
	}
	return resp.StatusCode
}

func docSyncMustJSON(value any) []byte {
	encoded, _ := json.Marshal(value)
	return encoded
}
