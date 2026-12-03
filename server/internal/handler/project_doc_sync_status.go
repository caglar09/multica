package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type projectDocSyncStatusDocument struct {
	DaemonID  string    `json:"daemon_id"`
	Path      string    `json:"path"`
	Status    string    `json:"status"`
	UpdatedAt time.Time `json:"updated_at"`
}

type projectDocSyncStatusSummary struct {
	Status        string                         `json:"status"`
	PendingOutbox int                            `json:"pending_outbox"`
	PendingInbox  int                            `json:"pending_inbox"`
	Documents     []projectDocSyncStatusDocument `json:"documents"`
}

func projectDocSyncHasMissingCanonicalState(ctx context.Context, database dbExecutor, workspaceID, projectID pgtype.UUID, documents []projectDocSyncStatusDocument) (bool, error) {
	rows, err := database.Query(ctx, `SELECT DISTINCT resource_ref->>'daemon_id' FROM project_resource WHERE workspace_id=$1 AND project_id=$2 AND resource_type='local_directory' AND NULLIF(resource_ref->>'daemon_id','') IS NOT NULL`, workspaceID, projectID)
	if err != nil {
		return false, err
	}
	daemons := []string{}
	for rows.Next() {
		var daemonID string
		if err := rows.Scan(&daemonID); err != nil {
			rows.Close()
			return false, err
		}
		daemons = append(daemons, daemonID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	if len(daemons) == 0 {
		return false, nil
	}
	var hasSpecification bool
	var hasActivePlan bool
	if err := database.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM autonomous_project_specification_head WHERE workspace_id=$1 AND project_id=$2), EXISTS(SELECT 1 FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2 AND status='active')`, workspaceID, projectID).Scan(&hasSpecification, &hasActivePlan); err != nil {
		return false, err
	}
	if !hasSpecification {
		return true, nil
	}
	expectedPaths := []string{projectorchestration.CanonicalPRDPath, projectorchestration.CanonicalArchitecturePath, projectorchestration.CanonicalContractPath}
	if hasActivePlan {
		expectedPaths = append(expectedPaths, projectorchestration.CanonicalTasksPath)
	}
	acknowledged := make(map[string]bool, len(documents))
	for _, document := range documents {
		acknowledged[document.DaemonID+"\x00"+document.Path] = true
	}
	for _, daemonID := range daemons {
		for _, path := range expectedPaths {
			if !acknowledged[daemonID+"\x00"+path] {
				return true, nil
			}
		}
	}
	return false, nil
}

// GetProjectDocSyncStatus returns a compact aggregate for project headers. It
// intentionally omits inbox content so polling status does not fetch drafts.
func (h *Handler) GetProjectDocSyncStatus(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}

	status := projectDocSyncStatusSummary{Status: "unknown", Documents: []projectDocSyncStatusDocument{}}
	rows, err := h.DB.Query(r.Context(), `SELECT daemon_id,document_path,sync_status,updated_at FROM autonomous_project_doc_sync_state WHERE workspace_id=$1 AND project_id=$2 ORDER BY daemon_id,document_path`, workspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read document sync state")
		return
	}
	for rows.Next() {
		var document projectDocSyncStatusDocument
		if err := rows.Scan(&document.DaemonID, &document.Path, &document.Status, &document.UpdatedAt); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read document sync state")
			return
		}
		status.Documents = append(status.Documents, document)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "failed to read document sync state")
		return
	}
	rows.Close()
	missingCanonicalState, err := projectDocSyncHasMissingCanonicalState(r.Context(), h.DB, workspaceID, projectID, status.Documents)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read project document sync targets")
		return
	}
	if len(status.Documents) > 0 {
		status.Status = "synced"
		for _, document := range status.Documents {
			switch document.Status {
			case "conflict":
				status.Status = "conflict"
			case "failed":
				if status.Status != "conflict" {
					status.Status = "failed"
				}
			case "pending":
				if status.Status != "conflict" && status.Status != "failed" {
					status.Status = "syncing"
				}
			}
		}
	}
	if missingCanonicalState && status.Status == "synced" {
		status.Status = "unknown"
	}
	if err := h.DB.QueryRow(r.Context(), `SELECT count(*) FROM autonomous_project_doc_sync_outbox WHERE workspace_id=$1 AND project_id=$2 AND delivered_at IS NULL`, workspaceID, projectID).Scan(&status.PendingOutbox); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read pending document sync writes")
		return
	}
	if status.PendingOutbox > 0 && status.Status != "conflict" && status.Status != "failed" {
		status.Status = "syncing"
	}
	if err := h.DB.QueryRow(r.Context(), `SELECT count(*) FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2 AND status IN ('awaiting_approval','staged')`, workspaceID, projectID).Scan(&status.PendingInbox); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read pending document suggestions")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sync": status})
}
