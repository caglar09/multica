package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type projectDocSyncJob struct {
	ID              int64                                    `json:"id"`
	ProjectID       string                                   `json:"project_id"`
	LeaseToken      string                                   `json:"lease_token"`
	RootPath        string                                   `json:"root_path"`
	Documents       []projectorchestration.CanonicalDocument `json:"documents"`
	PreviousDigests map[string]string                        `json:"previous_digests"`
	BaseContents    map[string]string                        `json:"base_contents"`
	SpecRevision    int64                                    `json:"spec_revision"`
	PlanRevision    int64                                    `json:"plan_revision"`
}

type projectDocSyncConflict struct {
	Path   string `json:"path"`
	Digest string `json:"digest,omitempty"`
}

type docSyncAckPayload struct {
	SpecRevision int64             `json:"spec_revision"`
	PlanRevision int64             `json:"plan_revision"`
	Digests      map[string]string `json:"document_digests"`
}

type docSyncSyncedDocument struct {
	Content string `json:"content"`
	Digest  string `json:"digest"`
}

func docSyncDigest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// ClaimProjectDocSync serves one approved-document write to the daemon that
// owns this project's local_directory resource.
func (h *Handler) ClaimProjectDocSync(w http.ResponseWriter, r *http.Request) {
	runtime, ok := h.requireDaemonRuntimeAccess(w, r, chi.URLParam(r, "runtimeID"))
	if !ok {
		return
	}
	if h.TxStarter == nil {
		writeError(w, http.StatusServiceUnavailable, "document sync is unavailable")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to begin document sync claim")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var eventID int64
	var leaseToken string
	var workspaceID, projectID pgtype.UUID
	var rootPath string
	err = tx.QueryRow(r.Context(), `
		WITH candidate AS (
			SELECT o.id,pr.root_path
			FROM autonomous_project_doc_sync_outbox o
			JOIN LATERAL (
				SELECT min(resource_ref->>'local_path') AS root_path
				FROM project_resource
				WHERE workspace_id=o.workspace_id AND project_id=o.project_id AND resource_type='local_directory'
				  AND resource_ref->>'daemon_id'=$2
				HAVING count(*)=1
			) pr ON TRUE
			WHERE o.workspace_id=$1 AND o.target_daemon_id=$2 AND o.delivered_at IS NULL
			  AND (o.lease_until IS NULL OR o.lease_until < now())
			ORDER BY o.created_at,o.id
			FOR UPDATE OF o SKIP LOCKED LIMIT 1
		)
		UPDATE autonomous_project_doc_sync_outbox o
		SET lease_until=now()+interval '1 minute', lease_token=gen_random_uuid(), attempts=attempts+1
		FROM candidate c WHERE o.id=c.id
		RETURNING o.id,o.lease_token::text,o.workspace_id,o.project_id,c.root_path
	`, runtime.WorkspaceID, runtime.DaemonID).Scan(&eventID, &leaseToken, &workspaceID, &projectID, &rootPath)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to complete document sync poll")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"job": nil})
		return
	}
	if err != nil {
		slog.Warn("claim canonical project documents failed", "runtime_id", uuidToString(runtime.ID), "error", err)
		writeError(w, http.StatusInternalServerError, "failed to claim canonical project documents")
		return
	}
	input, err := loadCanonicalDocsInputTx(r.Context(), tx, workspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusConflict, "approved project documents are not ready to sync")
		return
	}
	tree, err := projectorchestration.RenderCanonicalDocs(input)
	if err != nil {
		writeError(w, http.StatusConflict, "approved project documents could not be rendered")
		return
	}
	digests := make(map[string]string, len(tree.Documents))
	previousDigests := make(map[string]string, len(tree.Documents))
	baseContents := make(map[string]string, len(tree.Documents))
	syncDocuments := make([]projectorchestration.CanonicalDocument, 0, len(tree.Documents))
	for _, doc := range tree.Documents {
		var previous, base pgtype.Text
		err := tx.QueryRow(r.Context(), `SELECT last_synced_digest,last_synced_content FROM autonomous_project_doc_sync_state WHERE workspace_id=$1 AND project_id=$2 AND daemon_id=$3 AND document_path=$4`, workspaceID, projectID, runtime.DaemonID, doc.Path).Scan(&previous, &base)
		if err == nil && previous.Valid {
			previousDigests[doc.Path] = previous.String
			if base.Valid && docSyncDigest(base.String) == previous.String {
				baseContents[doc.Path] = base.String
			}
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "failed to load document sync baseline")
			return
		}
		var awaitingReview bool
		if err := tx.QueryRow(r.Context(), `SELECT EXISTS(
			SELECT 1 FROM autonomous_project_doc_sync_state s
			JOIN autonomous_project_doc_sync_inbox i ON i.workspace_id=s.workspace_id AND i.project_id=s.project_id AND i.daemon_id=s.daemon_id AND i.document_path=s.document_path AND i.content_digest=s.last_synced_digest
			WHERE s.workspace_id=$1 AND s.project_id=$2 AND s.daemon_id=$3 AND s.document_path=$4
			  AND i.status IN ('awaiting_approval','staged')
		)`, workspaceID, projectID, runtime.DaemonID, doc.Path).Scan(&awaitingReview); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to check pending document review")
			return
		}
		if awaitingReview {
			continue
		}
		digests[doc.Path] = doc.Digest
		syncDocuments = append(syncDocuments, doc)
	}
	payload, _ := json.Marshal(docSyncAckPayload{SpecRevision: input.SpecificationRev, PlanRevision: input.PlanRevision, Digests: digests})
	if _, err := tx.Exec(r.Context(), `UPDATE autonomous_project_doc_sync_outbox SET payload=$2 WHERE id=$1`, eventID, payload); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record document sync digest")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit document sync claim")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": projectDocSyncJob{ID: eventID, ProjectID: util.UUIDToString(projectID), LeaseToken: leaseToken, RootPath: rootPath, Documents: syncDocuments, PreviousDigests: previousDigests, BaseContents: baseContents, SpecRevision: input.SpecificationRev, PlanRevision: input.PlanRevision}})
}

func (h *Handler) AckProjectDocSync(w http.ResponseWriter, r *http.Request) {
	runtime, ok := h.requireDaemonRuntimeAccess(w, r, chi.URLParam(r, "runtimeID"))
	if !ok {
		return
	}
	jobID, err := strconv.ParseInt(chi.URLParam(r, "jobID"), 10, 64)
	if err != nil || jobID < 1 {
		writeError(w, http.StatusBadRequest, "invalid document sync job id")
		return
	}
	var req struct {
		LeaseToken      string                           `json:"lease_token"`
		Conflicts       []projectDocSyncConflict         `json:"conflicts"`
		SyncedDocuments map[string]docSyncSyncedDocument `json:"synced_documents"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid document sync acknowledgement")
		return
	}
	leaseUUID, ok := parseUUIDOrBadRequest(w, req.LeaseToken, "lease token")
	if !ok {
		return
	}
	if len(req.Conflicts) > 4 {
		writeError(w, http.StatusBadRequest, "too many document sync conflicts")
		return
	}
	if len(req.SyncedDocuments) > 4 {
		writeError(w, http.StatusBadRequest, "too many synced documents")
		return
	}
	for path, document := range req.SyncedDocuments {
		if !canonicalDocSyncPath(path) || len(document.Content) > 1<<20 || !validProjectSpecificationDigest(document.Digest) || docSyncDigest(document.Content) != document.Digest {
			writeError(w, http.StatusBadRequest, "invalid synced document")
			return
		}
	}
	conflictPaths := make(map[string]string, len(req.Conflicts))
	for _, conflict := range req.Conflicts {
		if !canonicalDocSyncPath(conflict.Path) || (conflict.Digest != "" && !validProjectSpecificationDigest(conflict.Digest)) {
			writeError(w, http.StatusBadRequest, "invalid document sync conflict")
			return
		}
		conflictPaths[conflict.Path] = conflict.Digest
	}
	if h.TxStarter == nil {
		writeError(w, http.StatusServiceUnavailable, "document sync is unavailable")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to begin document sync acknowledgement")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var workspaceID, projectID pgtype.UUID
	var payloadRaw []byte
	err = tx.QueryRow(r.Context(), `
		UPDATE autonomous_project_doc_sync_outbox
		SET delivered_at=now(),lease_until=NULL
		WHERE id=$1 AND lease_token=$2 AND target_daemon_id=$3 AND delivered_at IS NULL
		  AND EXISTS (SELECT 1 FROM project_resource pr WHERE pr.workspace_id=autonomous_project_doc_sync_outbox.workspace_id
		    AND pr.project_id=autonomous_project_doc_sync_outbox.project_id AND pr.resource_type='local_directory'
		    AND pr.resource_ref->>'daemon_id'=$3)
		RETURNING workspace_id,project_id,payload
	`, jobID, leaseUUID, runtime.DaemonID).Scan(&workspaceID, &projectID, &payloadRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusConflict, "document sync lease is stale or not owned by this daemon")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to acknowledge canonical project documents")
		return
	}
	var ack docSyncAckPayload
	if err := json.Unmarshal(payloadRaw, &ack); err != nil {
		writeError(w, http.StatusInternalServerError, "invalid document sync acknowledgement metadata")
		return
	}
	for path := range conflictPaths {
		if _, ok := ack.Digests[path]; !ok {
			writeError(w, http.StatusBadRequest, "conflict path is not part of this document sync job")
			return
		}
	}
	for path, document := range req.SyncedDocuments {
		if _, ok := ack.Digests[path]; !ok {
			writeError(w, http.StatusBadRequest, "synced path is not part of this document sync job")
			return
		}
		if _, conflicted := conflictPaths[path]; conflicted {
			writeError(w, http.StatusBadRequest, "conflicted document cannot be acknowledged as synced")
			return
		}
		_ = document
	}
	conflictJSON, _ := json.Marshal(conflictPaths)
	for path, digest := range ack.Digests {
		status := "synced"
		if _, conflicted := conflictPaths[path]; conflicted {
			status = "conflict"
		}
		actualDigest, actualContent := digest, pgtype.Text{}
		if synced, ok := req.SyncedDocuments[path]; ok {
			actualDigest, actualContent = synced.Digest, pgtype.Text{String: synced.Content, Valid: true}
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO autonomous_project_doc_sync_state(workspace_id,project_id,daemon_id,document_path,last_synced_digest,last_synced_content,spec_revision,plan_revision,sync_status,updated_at)
			VALUES($1,$2,$3,$4,CASE WHEN $9='synced' THEN $5 ELSE NULL END,CASE WHEN $9='synced' THEN $6 ELSE NULL END,NULLIF($7,0),NULLIF($8,0),$9,now())
			ON CONFLICT(workspace_id,project_id,daemon_id,document_path) DO UPDATE SET
			  last_synced_digest=CASE WHEN $9='synced' THEN EXCLUDED.last_synced_digest ELSE autonomous_project_doc_sync_state.last_synced_digest END,
			  last_synced_content=CASE WHEN $9='synced' AND $6 IS NOT NULL THEN EXCLUDED.last_synced_content ELSE autonomous_project_doc_sync_state.last_synced_content END,
			  spec_revision=CASE WHEN $9='synced' THEN EXCLUDED.spec_revision ELSE autonomous_project_doc_sync_state.spec_revision END,
			  plan_revision=CASE WHEN $9='synced' THEN EXCLUDED.plan_revision ELSE autonomous_project_doc_sync_state.plan_revision END,
			  sync_status=$9,conflict_details=CASE WHEN $9='synced' THEN '{}'::jsonb ELSE $10::jsonb END,updated_at=now()
		`, workspaceID, projectID, runtime.DaemonID, path, actualDigest, actualContent, ack.SpecRevision, ack.PlanRevision, status, conflictJSON); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to record canonical document sync state")
			return
		}
		if status == "synced" && actualDigest != digest && actualContent.Valid {
			if _, err := tx.Exec(r.Context(), `INSERT INTO autonomous_project_doc_sync_inbox(workspace_id,project_id,daemon_id,document_path,content,content_digest,last_synced_digest) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, workspaceID, projectID, runtime.DaemonID, path, actualContent.String, actualDigest, actualDigest); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to retain merged document for review")
				return
			}
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit document sync acknowledgement")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"synced": true})
}

// ListProjectDocSyncWatch returns only directories owned by the authenticated
// daemon and the platform's last acknowledged content digest.
func (h *Handler) ListProjectDocSyncWatch(w http.ResponseWriter, r *http.Request) {
	runtime, ok := h.requireDaemonRuntimeAccess(w, r, chi.URLParam(r, "runtimeID"))
	if !ok {
		return
	}
	rows, err := h.DB.Query(r.Context(), `
		SELECT pr.project_id::text,pr.resource_ref->>'local_path',s.document_path,s.last_synced_digest
		FROM project_resource pr LEFT JOIN autonomous_project_doc_sync_state s
		 ON s.workspace_id=pr.workspace_id AND s.project_id=pr.project_id AND s.daemon_id=$2
		WHERE pr.workspace_id=$1 AND pr.resource_type='local_directory'
		 AND pr.resource_ref->>'daemon_id'=$2
		 AND 1=(SELECT count(*) FROM project_resource owned WHERE owned.workspace_id=pr.workspace_id AND owned.project_id=pr.project_id AND owned.resource_type='local_directory' AND owned.resource_ref->>'daemon_id'=$2)
		ORDER BY pr.project_id,pr.resource_ref->>'local_path',s.document_path
	`, runtime.WorkspaceID, runtime.DaemonID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list project document watch targets")
		return
	}
	defer rows.Close()
	type target struct {
		ProjectID       string            `json:"project_id"`
		RootPath        string            `json:"root_path"`
		PreviousDigests map[string]string `json:"previous_digests"`
	}
	byKey := map[string]*target{}
	for rows.Next() {
		var projectID, rootPath string
		var path, digest pgtype.Text
		if err := rows.Scan(&projectID, &rootPath, &path, &digest); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read project document watch targets")
			return
		}
		key := projectID + "\x00" + rootPath
		item := byKey[key]
		if item == nil {
			item = &target{ProjectID: projectID, RootPath: rootPath, PreviousDigests: map[string]string{}}
			byKey[key] = item
		}
		if path.Valid && digest.Valid {
			item.PreviousDigests[path.String] = digest.String
		}
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read project document watch targets")
		return
	}
	result := make([]target, 0, len(byKey))
	for _, item := range byKey {
		result = append(result, *item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"targets": result})
}

// IngestProjectDocSync applies a valid owner edit as a human project decision.
// Unsupported edits and conflicts remain reviewable suggestions.
func (h *Handler) IngestProjectDocSync(w http.ResponseWriter, r *http.Request) {
	runtime, ok := h.requireDaemonRuntimeAccess(w, r, chi.URLParam(r, "runtimeID"))
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req struct {
		ProjectID      string `json:"project_id"`
		RootPath       string `json:"root_path"`
		Path           string `json:"path"`
		Content        string `json:"content"`
		Digest         string `json:"digest"`
		PreviousDigest string `json:"previous_digest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid project document ingest")
		return
	}
	if !canonicalDocSyncPath(req.Path) || len(req.Content) > 1<<20 || !validProjectSpecificationDigest(req.Digest) || (req.PreviousDigest != "" && !validProjectSpecificationDigest(req.PreviousDigest)) {
		writeError(w, http.StatusBadRequest, "invalid project document ingest")
		return
	}
	sum := sha256.Sum256([]byte(req.Content))
	if hex.EncodeToString(sum[:]) != req.Digest {
		writeError(w, http.StatusBadRequest, "document digest does not match content")
		return
	}
	projectID, err := util.ParseUUID(req.ProjectID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project id")
		return
	}
	if h.TxStarter == nil {
		writeError(w, http.StatusServiceUnavailable, "document ingest is unavailable")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to begin document ingest")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	var workspaceID pgtype.UUID
	var currentDigest, baselineContent pgtype.Text
	var baseSpecRevision, basePlanRevision pgtype.Int8
	err = tx.QueryRow(r.Context(), `SELECT pr.workspace_id,s.last_synced_digest,s.last_synced_content,s.spec_revision,s.plan_revision FROM project_resource pr LEFT JOIN autonomous_project_doc_sync_state s ON s.workspace_id=pr.workspace_id AND s.project_id=pr.project_id AND s.daemon_id=$3 AND s.document_path=$4 WHERE pr.workspace_id=$1 AND pr.project_id=$2 AND pr.resource_type='local_directory' AND pr.resource_ref->>'daemon_id'=$3 AND pr.resource_ref->>'local_path'=$5 AND 1=(SELECT count(*) FROM project_resource owned WHERE owned.workspace_id=pr.workspace_id AND owned.project_id=pr.project_id AND owned.resource_type='local_directory' AND owned.resource_ref->>'daemon_id'=$3) LIMIT 1`, runtime.WorkspaceID, projectID, runtime.DaemonID, req.Path, req.RootPath).Scan(&workspaceID, &currentDigest, &baselineContent, &baseSpecRevision, &basePlanRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusForbidden, "project directory is not owned by this daemon")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to validate project document ownership")
		return
	}
	baseline := ""
	if currentDigest.Valid {
		baseline = currentDigest.String
	}
	if baseline == req.Digest {
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to complete repeated project document ingest")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "accepted"})
		return
	}
	if baseline != req.PreviousDigest {
		writeError(w, http.StatusConflict, "document baseline changed; refresh before ingest")
		return
	}
	if err := lockDocSyncProjectControlTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to lock project document ingest")
		return
	}
	var lockedDigest pgtype.Text
	err = tx.QueryRow(r.Context(), `SELECT last_synced_digest FROM autonomous_project_doc_sync_state WHERE workspace_id=$1 AND project_id=$2 AND daemon_id=$3 AND document_path=$4 FOR UPDATE`, workspaceID, projectID, runtime.DaemonID, req.Path).Scan(&lockedDigest)
	if errors.Is(err, pgx.ErrNoRows) {
		lockedDigest = pgtype.Text{}
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to refresh project document baseline")
		return
	}
	lockedBaseline := ""
	if lockedDigest.Valid {
		lockedBaseline = lockedDigest.String
	}
	if lockedBaseline != baseline || lockedBaseline != req.PreviousDigest {
		writeError(w, http.StatusConflict, "document baseline changed; refresh before ingest")
		return
	}
	var inboxID int64
	err = tx.QueryRow(r.Context(), `INSERT INTO autonomous_project_doc_sync_inbox(workspace_id,project_id,daemon_id,document_path,content,content_digest,last_synced_digest) VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,'')) ON CONFLICT DO NOTHING RETURNING id`, workspaceID, projectID, runtime.DaemonID, req.Path, req.Content, req.Digest, baseline).Scan(&inboxID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(r.Context(), `SELECT id FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2 AND daemon_id=$3 AND document_path=$4 AND content_digest=$5`, workspaceID, projectID, runtime.DaemonID, req.Path, req.Digest).Scan(&inboxID)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store project document suggestion")
		return
	}
	if runtime.OwnerID.Valid {
		if _, err := tx.Exec(r.Context(), `SAVEPOINT doc_sync_auto_apply`); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to prepare owner document edit")
			return
		}
		applied, applyErr := h.autoApplyOwnerProjectDocEditTx(r.Context(), tx, runtime, workspaceID, projectID, inboxID, req.Path, req.Content, req.Digest, baseline, baselineContent, baseSpecRevision, basePlanRevision)
		if errors.Is(applyErr, errDocumentDocSyncNeedsReview) {
			if _, rollbackErr := tx.Exec(r.Context(), `ROLLBACK TO SAVEPOINT doc_sync_auto_apply`); rollbackErr != nil {
				writeError(w, http.StatusInternalServerError, "failed to retain project document suggestion")
				return
			}
		} else if applyErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to apply owner project document edit")
			return
		} else if applied {
			if _, err := tx.Exec(r.Context(), `RELEASE SAVEPOINT doc_sync_auto_apply`); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to finish owner document edit")
				return
			}
			if err = tx.Commit(r.Context()); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to commit owner document edit")
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"status": "accepted"})
			return
		} else {
			if _, err := tx.Exec(r.Context(), `RELEASE SAVEPOINT doc_sync_auto_apply`); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to finish owner document review")
				return
			}
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit project document suggestion")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "awaiting_approval", "inbox_id": inboxID})
}

var errDocumentDocSyncNeedsReview = errors.New("project document edit needs review")

func (h *Handler) autoApplyOwnerProjectDocEditTx(ctx context.Context, tx pgx.Tx, runtime db.AgentRuntime, workspaceID, projectID pgtype.UUID, inboxID int64, path, content, digest, baseline string, baselineContent pgtype.Text, baseSpecRevision, basePlanRevision pgtype.Int8) (bool, error) {
	var role string
	err := tx.QueryRow(ctx, `SELECT role FROM member WHERE workspace_id=$1 AND user_id=$2 FOR SHARE`, workspaceID, runtime.OwnerID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && role != "owner" && role != "admin") {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := requireAutonomousProjectScopeTx(ctx, tx, workspaceID, projectID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('multica.approval_actor_type','human',true),set_config('multica.approval_actor_ref',$1,true)`, uuidToString(runtime.OwnerID)); err != nil {
		return false, err
	}
	switch path {
	case projectorchestration.CanonicalPRDPath, projectorchestration.CanonicalArchitecturePath:
		return h.autoApplyOwnerSpecificationDocTx(ctx, tx, runtime.OwnerID, workspaceID, projectID, inboxID, path, content, digest, baseline, baselineContent, baseSpecRevision, basePlanRevision)
	case projectorchestration.CanonicalTasksPath:
		return h.autoApplyOwnerTasksDocTx(ctx, tx, runtime.OwnerID, workspaceID, projectID, inboxID, content, digest, baseline, baselineContent, baseSpecRevision, basePlanRevision)
	default:
		return false, nil
	}
}

func (h *Handler) autoApplyOwnerSpecificationDocTx(ctx context.Context, tx pgx.Tx, ownerID, workspaceID, projectID pgtype.UUID, inboxID int64, path, content, digest, baseline string, baselineContent pgtype.Text, baseSpecRevision, basePlanRevision pgtype.Int8) (bool, error) {
	if !baselineContent.Valid || !baseSpecRevision.Valid || baseSpecRevision.Int64 < 1 {
		return false, errDocumentDocSyncNeedsReview
	}
	_, baseDigest, baseSpec, err := loadDocSyncSpecificationRevisionTx(ctx, tx, workspaceID, projectID, baseSpecRevision.Int64)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, errDocumentDocSyncNeedsReview
	}
	if err != nil {
		return false, err
	}
	var currentID pgtype.UUID
	var currentRevision int64
	var currentDigest string
	var currentSpecJSON []byte
	err = tx.QueryRow(ctx, `SELECT r.id,r.revision,autonomous_project_specification_digest(r.id),jsonb_set(r.specification,'{goal}',to_jsonb(r.goal),true) FROM autonomous_project_specification_head h JOIN autonomous_project_specification_revision r ON r.id=h.specification_revision_id AND r.workspace_id=h.workspace_id AND r.project_id=h.project_id WHERE h.workspace_id=$1 AND h.project_id=$2 FOR UPDATE OF h`, workspaceID, projectID).Scan(&currentID, &currentRevision, &currentDigest, &currentSpecJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, errDocumentDocSyncNeedsReview
	}
	if err != nil {
		return false, err
	}
	var currentSpec projectorchestration.ProjectSpecification
	if err := json.Unmarshal(currentSpecJSON, &currentSpec); err != nil {
		return false, err
	}
	parsedSpec, changedFields, err := projectorchestration.ParseCanonicalSpecificationDocument(path, content, baseSpec, uuidToString(workspaceID), uuidToString(projectID), baseSpecRevision.Int64, baseDigest)
	if err != nil {
		return false, errDocumentDocSyncNeedsReview
	}
	for _, field := range changedFields {
		if !sameDocumentSpecificationField(baseSpec, currentSpec, field) && !sameDocumentSpecificationField(parsedSpec, currentSpec, field) {
			return false, errDocumentDocSyncNeedsReview
		}
	}
	mergedSpec, err := mergeDocumentSpecification(currentSpec, parsedSpec, changedFields, path)
	if err != nil || projectorchestration.ValidateProjectSpecification(mergedSpec) != nil {
		return false, errDocumentDocSyncNeedsReview
	}
	var hasPlan bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2)`, workspaceID, projectID).Scan(&hasPlan); err != nil {
		return false, err
	}
	var planRevision int64
	var planDigest, planStatus string
	var currentPlan projectorchestration.Plan
	if hasPlan {
		_, planRevision, planDigest, planStatus, currentPlan, err = loadDocSyncPlanTx(ctx, tx, workspaceID, projectID)
		if err != nil {
			return false, err
		}
		if planStatus != "active" && planStatus != "awaiting_approval" {
			return false, errDocumentDocSyncNeedsReview
		}
		if !basePlanRevision.Valid || basePlanRevision.Int64 < 1 {
			return false, errDocumentDocSyncNeedsReview
		}
	}
	if len(changedFields) == 0 {
		if _, err := tx.Exec(ctx, `UPDATE autonomous_project_doc_sync_inbox SET status='accepted',reviewed_at=now(),reviewed_by=$2 WHERE id=$1`, inboxID, ownerID); err != nil {
			return false, err
		}
		_, err := tx.Exec(ctx, `UPDATE autonomous_project_doc_sync_state SET last_synced_digest=$5,last_synced_content=$6,spec_revision=$7,plan_revision=NULLIF($8,0),sync_status='synced',conflict_details='{}'::jsonb,updated_at=now() WHERE workspace_id=$1 AND project_id=$2 AND daemon_id=(SELECT daemon_id FROM autonomous_project_doc_sync_inbox WHERE id=$9) AND document_path=$3 AND last_synced_digest IS NOT DISTINCT FROM NULLIF($4,'')`, workspaceID, projectID, path, baseline, digest, content, currentRevision, planRevision, inboxID)
		return err == nil, err
	}
	if currentRevision != baseSpecRevision.Int64 {
		for _, field := range changedFields {
			if !sameDocumentSpecificationField(baseSpec, currentSpec, field) && !sameDocumentSpecificationField(parsedSpec, currentSpec, field) {
				return false, errDocumentDocSyncNeedsReview
			}
		}
	}
	changeRequestID := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	proposalID := uuid.NewString()
	proposalJSON, err := json.Marshal(projectorchestration.ProjectLeaderSpecificationProposal{ProposalID: proposalID, Rationale: "Owner edited the canonical project document in its linked local directory.", Specification: mergedSpec})
	if err != nil {
		return false, err
	}
	impactJSON, _ := json.Marshal(map[string]any{"level": "high", "requires_approval": false, "reasons": []string{"project owner edit from the linked local directory"}})
	var nextSpecRevision int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(revision),0)+1 FROM autonomous_project_specification_revision WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&nextSpecRevision); err != nil {
		return false, err
	}
	requestKey := "project-owner-doc-sync:" + uuidToString(changeRequestID)
	if _, err := tx.Exec(ctx, `INSERT INTO autonomous_project_change_request(id,workspace_id,project_id,request_key,request_type,state,source,source_ref,request_text,proposal,impact,base_specification_revision_id) VALUES($1,$2,$3,$4,'requirement_change','approved','project_director',$5,$6,$7,$8,$9)`, changeRequestID, workspaceID, projectID, requestKey, proposalID, strings.TrimSpace(mergedSpec.Goal)+"\n\nOwner edited "+path+" on disk.", proposalJSON, impactJSON, currentID); err != nil {
		return false, err
	}
	encodedSpec, err := json.Marshal(mergedSpec)
	if err != nil {
		return false, err
	}
	var revisionID pgtype.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO autonomous_project_specification_revision(workspace_id,project_id,revision,source_kind,source_ref,goal,specification) VALUES($1,$2,$3,'change_request',$4,$5,$6) RETURNING id`, workspaceID, projectID, nextSpecRevision, uuidToString(changeRequestID), mergedSpec.Goal, encodedSpec).Scan(&revisionID); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE autonomous_project_change_request SET proposed_specification_revision_id=$2 WHERE id=$1`, changeRequestID, revisionID); err != nil {
		return false, err
	}
	var specificationDigest string
	if err := tx.QueryRow(ctx, `SELECT autonomous_project_specification_digest($1)`, revisionID).Scan(&specificationDigest); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO autonomous_project_specification_head(workspace_id,project_id,specification_revision_id,revision) VALUES($1,$2,$3,$4) ON CONFLICT(workspace_id,project_id) DO UPDATE SET specification_revision_id=EXCLUDED.specification_revision_id,revision=EXCLUDED.revision,updated_at=now()`, workspaceID, projectID, revisionID, nextSpecRevision); err != nil {
		return false, err
	}
	if err := projectorchestration.RecordApprovalTx(ctx, tx, projectorchestration.ApprovalEvent{
		WorkspaceID: workspaceID, ProjectID: projectID, IdempotencyKey: "project-spec-approve:" + uuidToString(changeRequestID),
		SubjectType: "specification_revision", SubjectID: uuidToString(revisionID), SubjectRevision: pgtype.Int8{Int64: nextSpecRevision, Valid: true}, SubjectDigest: specificationDigest,
		Decision: "approved", ActorType: "human", ActorID: ownerID, ActorDisplay: uuidToString(ownerID),
		Rationale: "Project owner edited the canonical document in the linked local directory.", SourceEndpoint: "daemon:doc_sync", Origin: "local",
	}); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE autonomous_project_doc_sync_inbox SET status='staged',reviewed_at=now(),reviewed_by=$2,staged_change_request_id=$3 WHERE id=$1`, inboxID, ownerID, changeRequestID); err != nil {
		return false, err
	}
	var stagedPlan *stagedDocumentPlan
	if hasPlan {
		legacySpec := mergedSpec.LegacySpecification()
		currentPlan.Goal = mergedSpec.Goal
		currentPlan.Specification = legacySpec
		candidate, stageErr := stageDocumentPlanRevisionTx(ctx, tx, workspaceID, projectID, inboxID, digest, planRevision, planDigest, currentID, revisionID, &legacySpec, mergedSpec.Goal, false, currentPlan)
		if stageErr != nil {
			return false, errDocumentDocSyncNeedsReview
		}
		stagedPlan = &candidate
		if _, err := tx.Exec(ctx, `UPDATE autonomous_project_doc_sync_inbox SET staged_plan_id=$2,staged_base_plan_id=$3,staged_base_plan_revision=$4,staged_base_plan_digest=$5 WHERE id=$1`, inboxID, stagedPlan.ID, stagedPlan.BaseID, stagedPlan.BaseRevision, stagedPlan.BaseDigest); err != nil {
			return false, err
		}
	}
	if err := adoptApprovedSpecificationDocSyncBaselineTx(ctx, tx, workspaceID, projectID, changeRequestID, nextSpecRevision); err != nil {
		return false, err
	}
	var planDigestForRender string
	if stagedPlan != nil {
		approved, err := projectorchestration.ApprovePlanTxWithSource(ctx, tx, workspaceID, projectID, stagedPlan.Digest, uuidToString(ownerID), "daemon:doc_sync", "Project owner edited the linked canonical specification document.")
		if err != nil || !approved {
			return false, errDocumentDocSyncNeedsReview
		}
		if err := adoptApprovedPlanDocSyncBaselineTx(ctx, tx, workspaceID, projectID, stagedPlan.Digest); err != nil {
			return false, err
		}
		planDigestForRender = stagedPlan.Digest
	}
	if err := projectorchestration.EnqueueCanonicalDocRenderTx(ctx, tx, workspaceID, projectID,
		"doc-sync-owner:"+strconv.FormatInt(inboxID, 10)+":"+digest, map[string]any{"specification_digest": specificationDigest, "specification_revision": nextSpecRevision, "plan_digest": planDigestForRender}); err != nil {
		return false, err
	}
	return true, nil
}

func (h *Handler) autoApplyOwnerTasksDocTx(ctx context.Context, tx pgx.Tx, ownerID, workspaceID, projectID pgtype.UUID, inboxID int64, content, digest, baseline string, baselineContent pgtype.Text, baseSpecRevision, basePlanRevision pgtype.Int8) (bool, error) {
	if !baselineContent.Valid || !baseSpecRevision.Valid || !basePlanRevision.Valid || basePlanRevision.Int64 < 1 {
		return false, errDocumentDocSyncNeedsReview
	}
	specID, _, _, _, err := loadCurrentDocSyncSpecificationTx(ctx, tx, workspaceID, projectID)
	if err != nil {
		return false, errDocumentDocSyncNeedsReview
	}
	baseID, baseRevision, baseDigest, _, basePlan, err := loadDocSyncPlanAtRevisionTx(ctx, tx, workspaceID, projectID, basePlanRevision.Int64)
	if err != nil {
		return false, errDocumentDocSyncNeedsReview
	}
	_, currentRevision, currentDigest, currentStatus, currentPlan, err := loadDocSyncPlanTx(ctx, tx, workspaceID, projectID)
	if err != nil || (currentStatus != "active" && currentStatus != "awaiting_approval") {
		return false, errDocumentDocSyncNeedsReview
	}
	completedNodeKeys, err := loadDocumentPlanCompletedNodesTx(ctx, tx, baseID)
	if err != nil {
		return false, err
	}
	diskPlan, err := projectorchestration.ParseCanonicalTaskDocumentWithCompletion(content, basePlan, uuidToString(projectID), uuidToString(baseID), baseRevision, baseDigest, completedNodeKeys)
	if err != nil {
		return false, errDocumentDocSyncNeedsReview
	}
	mergedPlan, err := mergeDocumentPlan(basePlan, diskPlan, currentPlan)
	if err != nil {
		return false, errDocumentDocSyncNeedsReview
	}
	if reflect.DeepEqual(mergedPlan.Nodes, currentPlan.Nodes) && sameEdges(mergedPlan.Edges, currentPlan.Edges) {
		if _, err := tx.Exec(ctx, `UPDATE autonomous_project_doc_sync_inbox SET status='accepted',reviewed_at=now(),reviewed_by=$2 WHERE id=$1`, inboxID, ownerID); err != nil {
			return false, err
		}
		_, err := tx.Exec(ctx, `UPDATE autonomous_project_doc_sync_state SET last_synced_digest=$5,last_synced_content=$6,spec_revision=$7,plan_revision=$8,sync_status='synced',conflict_details='{}'::jsonb,updated_at=now() WHERE workspace_id=$1 AND project_id=$2 AND daemon_id=(SELECT daemon_id FROM autonomous_project_doc_sync_inbox WHERE id=$9) AND document_path=$3 AND last_synced_digest IS NOT DISTINCT FROM NULLIF($4,'')`, workspaceID, projectID, projectorchestration.CanonicalTasksPath, baseline, digest, content, baseSpecRevision.Int64, currentRevision, inboxID)
		return err == nil, err
	}
	if err := projectorchestration.ValidatePlan(mergedPlan, projectorchestration.DefaultMaxNodes); err != nil {
		return false, errDocumentDocSyncNeedsReview
	}
	if err := projectorchestration.ValidateRequirementCoverage(mergedPlan); err != nil {
		return false, errDocumentDocSyncNeedsReview
	}
	staged, err := stageDocumentPlanRevisionTx(ctx, tx, workspaceID, projectID, inboxID, digest, currentRevision, currentDigest, specID, specID, nil, "", true, mergedPlan)
	if err != nil {
		return false, errDocumentDocSyncNeedsReview
	}
	if _, err := tx.Exec(ctx, `UPDATE autonomous_project_doc_sync_inbox SET status='staged',reviewed_at=now(),reviewed_by=$2,staged_plan_id=$3,staged_base_plan_id=$4,staged_base_plan_revision=$5,staged_base_plan_digest=$6 WHERE id=$1`, inboxID, ownerID, staged.ID, staged.BaseID, staged.BaseRevision, staged.BaseDigest); err != nil {
		return false, err
	}
	approved, err := projectorchestration.ApprovePlanTxWithSource(ctx, tx, workspaceID, projectID, staged.Digest, uuidToString(ownerID), "daemon:doc_sync", "Project owner edited TASKS.md in the linked local directory.")
	if err != nil || !approved {
		return false, errDocumentDocSyncNeedsReview
	}
	if err := adoptApprovedPlanDocSyncBaselineTx(ctx, tx, workspaceID, projectID, staged.Digest); err != nil {
		return false, err
	}
	if err := projectorchestration.EnqueueCanonicalDocRenderTx(ctx, tx, workspaceID, projectID,
		"doc-sync-owner:"+strconv.FormatInt(inboxID, 10)+":"+digest, map[string]any{"plan_digest": staged.Digest, "plan_revision": staged.Revision}); err != nil {
		return false, err
	}
	return true, nil
}

func loadDocSyncSpecificationRevisionTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID, revision int64) (pgtype.UUID, string, projectorchestration.ProjectSpecification, error) {
	var id pgtype.UUID
	var digest string
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT r.id,autonomous_project_specification_digest(r.id),jsonb_set(r.specification,'{goal}',to_jsonb(r.goal),true) FROM autonomous_project_specification_revision r WHERE r.workspace_id=$1 AND r.project_id=$2 AND r.revision=$3`, workspaceID, projectID, revision).Scan(&id, &digest, &raw)
	if err != nil {
		return pgtype.UUID{}, "", projectorchestration.ProjectSpecification{}, err
	}
	var spec projectorchestration.ProjectSpecification
	if err := json.Unmarshal(raw, &spec); err != nil {
		return pgtype.UUID{}, "", projectorchestration.ProjectSpecification{}, err
	}
	return id, digest, spec, nil
}

func loadCurrentDocSyncSpecificationTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID) (pgtype.UUID, int64, string, projectorchestration.ProjectSpecification, error) {
	var id pgtype.UUID
	var revision int64
	var digest string
	var raw []byte
	err := tx.QueryRow(ctx, `SELECT r.id,r.revision,autonomous_project_specification_digest(r.id),jsonb_set(r.specification,'{goal}',to_jsonb(r.goal),true) FROM autonomous_project_specification_head h JOIN autonomous_project_specification_revision r ON r.id=h.specification_revision_id AND r.workspace_id=h.workspace_id AND r.project_id=h.project_id WHERE h.workspace_id=$1 AND h.project_id=$2`, workspaceID, projectID).Scan(&id, &revision, &digest, &raw)
	if err != nil {
		return pgtype.UUID{}, 0, "", projectorchestration.ProjectSpecification{}, err
	}
	var spec projectorchestration.ProjectSpecification
	if err := json.Unmarshal(raw, &spec); err != nil {
		return pgtype.UUID{}, 0, "", projectorchestration.ProjectSpecification{}, err
	}
	return id, revision, digest, spec, nil
}

func sameDocumentSpecificationField(left, right projectorchestration.ProjectSpecification, field string) bool {
	value := func(spec projectorchestration.ProjectSpecification) any {
		switch field {
		case "goal":
			return spec.Goal
		case "summary":
			return spec.Summary
		case "personas":
			return spec.Personas
		case "scope_in":
			return spec.ScopeIn
		case "requirements":
			return spec.Requirements
		case "non_functional_requirements":
			return spec.NonFunctionalRequirements
		case "constraints":
			return spec.Constraints
		case "non_goals":
			return spec.NonGoals
		case "deferred_features":
			return spec.DeferredFeatures
		case "definition_of_done":
			return spec.DefinitionOfDone
		case "acceptance_expectations":
			return spec.AcceptanceExpectations
		case "architecture_contract.target_platforms":
			return spec.ArchitectureContract.TargetPlatforms
		case "architecture_contract.technology_stack":
			return spec.ArchitectureContract.TechnologyStack
		case "architecture_contract.directory_structure":
			return spec.ArchitectureContract.DirectoryStructure
		case "architecture_contract.forbidden_deps":
			return spec.ArchitectureContract.ForbiddenDeps
		case "architecture_contract.active_adrs":
			return spec.ArchitectureContract.ActiveADRs
		default:
			return nil
		}
	}
	return reflect.DeepEqual(value(left), value(right))
}

func mergeDocumentPlan(base, disk, current projectorchestration.Plan) (projectorchestration.Plan, error) {
	merged := current
	baseNodes, diskNodes, currentNodes := nodeMap(base.Nodes), nodeMap(disk.Nodes), nodeMap(current.Nodes)
	for key, original := range baseNodes {
		diskNode, diskExists := diskNodes[key]
		currentNode, currentExists := currentNodes[key]
		if !diskExists {
			if !currentExists {
				continue
			}
			if !reflect.DeepEqual(currentNode, original) {
				return current, fmt.Errorf("task %q changed both on disk and in Multica", key)
			}
			delete(currentNodes, key)
			continue
		}
		if reflect.DeepEqual(diskNode, original) {
			continue
		}
		if !currentExists || (!reflect.DeepEqual(currentNode, original) && !reflect.DeepEqual(currentNode, diskNode)) {
			return current, fmt.Errorf("task %q changed both on disk and in Multica", key)
		}
		currentNodes[key] = diskNode
	}
	for key, diskNode := range diskNodes {
		if _, existed := baseNodes[key]; existed {
			continue
		}
		if currentNode, exists := currentNodes[key]; exists && !reflect.DeepEqual(currentNode, diskNode) {
			return current, fmt.Errorf("task %q was added differently on disk and in Multica", key)
		}
		currentNodes[key] = diskNode
	}
	merged.Nodes = make([]projectorchestration.NodeSpec, 0, len(currentNodes))
	for _, node := range current.Nodes {
		if mergedNode, exists := currentNodes[node.Key]; exists {
			merged.Nodes = append(merged.Nodes, mergedNode)
			delete(currentNodes, node.Key)
		}
	}
	extraKeys := make([]string, 0, len(currentNodes))
	for key := range currentNodes {
		extraKeys = append(extraKeys, key)
	}
	sort.Strings(extraKeys)
	for _, key := range extraKeys {
		merged.Nodes = append(merged.Nodes, currentNodes[key])
	}
	edges, err := mergeDocumentPlanEdges(base.Edges, disk.Edges, current.Edges)
	if err != nil {
		return current, err
	}
	merged.Edges = edges
	return merged, nil
}

func mergeDocumentPlanEdges(base, disk, current []projectorchestration.EdgeSpec) ([]projectorchestration.EdgeSpec, error) {
	baseEdges, diskEdges, currentEdges := edgeMap(base), edgeMap(disk), edgeMap(current)
	for key, original := range baseEdges {
		diskEdge, diskExists := diskEdges[key]
		currentEdge, currentExists := currentEdges[key]
		if !diskExists {
			if !currentExists {
				continue
			}
			if !reflect.DeepEqual(currentEdge, original) {
				return nil, errors.New("plan dependencies changed both on disk and in Multica")
			}
			delete(currentEdges, key)
			continue
		}
		if reflect.DeepEqual(diskEdge, original) {
			continue
		}
		if !currentExists || (!reflect.DeepEqual(currentEdge, original) && !reflect.DeepEqual(currentEdge, diskEdge)) {
			return nil, errors.New("plan dependencies changed both on disk and in Multica")
		}
		currentEdges[key] = diskEdge
	}
	for key, diskEdge := range diskEdges {
		if _, existed := baseEdges[key]; existed {
			continue
		}
		if currentEdge, exists := currentEdges[key]; exists && !reflect.DeepEqual(currentEdge, diskEdge) {
			return nil, errors.New("plan dependency was added differently on disk and in Multica")
		}
		currentEdges[key] = diskEdge
	}
	keys := make([]string, 0, len(currentEdges))
	for key := range currentEdges {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	merged := make([]projectorchestration.EdgeSpec, 0, len(keys))
	for _, key := range keys {
		merged = append(merged, currentEdges[key])
	}
	return merged, nil
}

func nodeMap(nodes []projectorchestration.NodeSpec) map[string]projectorchestration.NodeSpec {
	result := make(map[string]projectorchestration.NodeSpec, len(nodes))
	for _, node := range nodes {
		result[node.Key] = node
	}
	return result
}

func edgeMap(edges []projectorchestration.EdgeSpec) map[string]projectorchestration.EdgeSpec {
	result := make(map[string]projectorchestration.EdgeSpec, len(edges))
	for _, edge := range edges {
		result[edge.From+"\x00"+edge.To] = edge
	}
	return result
}

// ListProjectDocSyncInbox exposes disk-originated drafts for human review.
func (h *Handler) ListProjectDocSyncInbox(w http.ResponseWriter, r *http.Request) {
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
	rows, err := h.DB.Query(r.Context(), `SELECT id,document_path,content,content_digest,last_synced_digest,status,observed_at FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2 ORDER BY observed_at DESC,id DESC LIMIT 100`, workspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list project document suggestions")
		return
	}
	defer rows.Close()
	type item struct {
		ID                     int64                                      `json:"id"`
		Path                   string                                     `json:"path"`
		Content                string                                     `json:"content"`
		Digest                 string                                     `json:"digest"`
		PreviousDigest         *string                                    `json:"previous_digest,omitempty"`
		Status                 string                                     `json:"status"`
		ObservedAt             time.Time                                  `json:"observed_at"`
		SuggestedSpecification *projectorchestration.ProjectSpecification `json:"suggested_specification,omitempty"`
		SuggestedChangedFields []string                                   `json:"suggested_changed_fields,omitempty"`
		SuggestedPlan          *projectorchestration.Plan                 `json:"suggested_plan,omitempty"`
		ParseError             string                                     `json:"parse_error,omitempty"`
	}
	items := []item{}
	for rows.Next() {
		var value item
		var previous pgtype.Text
		if err := rows.Scan(&value.ID, &value.Path, &value.Content, &value.Digest, &previous, &value.Status, &value.ObservedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read project document suggestions")
			return
		}
		value.PreviousDigest = nullableTextString(previous)
		items = append(items, value)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read project document suggestions")
		return
	}
	rows.Close()
	conflictRows, err := h.DB.Query(r.Context(), `SELECT daemon_id,document_path,conflict_details,updated_at FROM autonomous_project_doc_sync_state WHERE workspace_id=$1 AND project_id=$2 AND sync_status='conflict' ORDER BY updated_at DESC`, workspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list document sync conflicts")
		return
	}
	defer conflictRows.Close()
	type conflict struct {
		DaemonID  string            `json:"daemon_id"`
		Path      string            `json:"path"`
		Details   map[string]string `json:"details"`
		UpdatedAt time.Time         `json:"updated_at"`
	}
	conflicts := []conflict{}
	for conflictRows.Next() {
		var value conflict
		var raw []byte
		if err := conflictRows.Scan(&value.DaemonID, &value.Path, &raw, &value.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read document sync conflicts")
			return
		}
		value.Details = map[string]string{}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &value.Details); err != nil {
				writeError(w, http.StatusInternalServerError, "invalid document sync conflict state")
				return
			}
		}
		conflicts = append(conflicts, value)
	}
	if err := conflictRows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read document sync conflicts")
		return
	}
	conflictRows.Close()
	type syncDocument struct {
		DaemonID  string    `json:"daemon_id"`
		Path      string    `json:"path"`
		Status    string    `json:"status"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	syncDocuments := []syncDocument{}
	stateRows, err := h.DB.Query(r.Context(), `SELECT daemon_id,document_path,sync_status,updated_at FROM autonomous_project_doc_sync_state WHERE workspace_id=$1 AND project_id=$2 ORDER BY daemon_id,document_path`, workspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read document sync state")
		return
	}
	for stateRows.Next() {
		var state syncDocument
		if err := stateRows.Scan(&state.DaemonID, &state.Path, &state.Status, &state.UpdatedAt); err != nil {
			stateRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read document sync state")
			return
		}
		syncDocuments = append(syncDocuments, state)
	}
	if err := stateRows.Err(); err != nil {
		stateRows.Close()
		writeError(w, http.StatusInternalServerError, "failed to read document sync state")
		return
	}
	stateRows.Close()
	var pendingOutbox int
	if err := h.DB.QueryRow(r.Context(), `SELECT count(*) FROM autonomous_project_doc_sync_outbox WHERE workspace_id=$1 AND project_id=$2 AND delivered_at IS NULL`, workspaceID, projectID).Scan(&pendingOutbox); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read pending document sync writes")
		return
	}
	var pendingInbox int
	if err := h.DB.QueryRow(r.Context(), `SELECT count(*) FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2 AND status IN ('awaiting_approval','staged')`, workspaceID, projectID).Scan(&pendingInbox); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read pending document suggestions")
		return
	}
	syncStatus := "unknown"
	if len(syncDocuments) > 0 {
		syncStatus = "synced"
		for _, state := range syncDocuments {
			switch state.Status {
			case "conflict":
				syncStatus = "conflict"
			case "failed":
				if syncStatus != "conflict" {
					syncStatus = "failed"
				}
			case "pending":
				if syncStatus != "conflict" && syncStatus != "failed" {
					syncStatus = "syncing"
				}
			}
		}
	}
	statusDocuments := make([]projectDocSyncStatusDocument, 0, len(syncDocuments))
	for _, document := range syncDocuments {
		statusDocuments = append(statusDocuments, projectDocSyncStatusDocument{DaemonID: document.DaemonID, Path: document.Path, Status: document.Status, UpdatedAt: document.UpdatedAt})
	}
	missingCanonicalState, err := projectDocSyncHasMissingCanonicalState(r.Context(), h.DB, workspaceID, projectID, statusDocuments)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read project document sync targets")
		return
	}
	if missingCanonicalState && syncStatus == "synced" {
		syncStatus = "unknown"
	}
	if pendingOutbox > 0 && syncStatus != "conflict" && syncStatus != "failed" {
		syncStatus = "syncing"
	}
	syncSummary := map[string]any{"status": syncStatus, "pending_outbox": pendingOutbox, "pending_inbox": pendingInbox, "documents": syncDocuments}
	var currentSpecRevision int64
	var currentSpecDigest string
	var currentSpec projectorchestration.ProjectSpecification
	var currentSpecRaw []byte
	err = h.DB.QueryRow(r.Context(), `SELECT r.revision,autonomous_project_specification_digest(r.id),r.specification FROM autonomous_project_specification_head h JOIN autonomous_project_specification_revision r ON r.id=h.specification_revision_id AND r.workspace_id=h.workspace_id AND r.project_id=h.project_id WHERE h.workspace_id=$1 AND h.project_id=$2`, workspaceID, projectID).Scan(&currentSpecRevision, &currentSpecDigest, &currentSpecRaw)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to read current specification revision")
		return
	}
	if len(currentSpecRaw) > 0 {
		if err := json.Unmarshal(currentSpecRaw, &currentSpec); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode current specification")
			return
		}
	}
	if currentSpecRevision > 0 {
		for i := range items {
			if items[i].Path != projectorchestration.CanonicalPRDPath && items[i].Path != projectorchestration.CanonicalArchitecturePath {
				continue
			}
			candidate, changed, parseErr := projectorchestration.ParseCanonicalSpecificationDocument(items[i].Path, items[i].Content, currentSpec, uuidToString(workspaceID), uuidToString(projectID), currentSpecRevision, currentSpecDigest)
			if parseErr != nil {
				items[i].ParseError = parseErr.Error()
				continue
			}
			items[i].SuggestedSpecification = &candidate
			items[i].SuggestedChangedFields = changed
		}
	} else {
		for i := range items {
			if items[i].Path == projectorchestration.CanonicalPRDPath || items[i].Path == projectorchestration.CanonicalArchitecturePath {
				items[i].ParseError = "no approved specification revision is available as a base"
			}
		}
	}
	currentPlan := projectorchestration.Plan{Nodes: []projectorchestration.NodeSpec{}, Edges: []projectorchestration.EdgeSpec{}}
	var currentPlanID pgtype.UUID
	var currentPlanRevision int64
	var currentPlanDigest, planGoal, currentPlanStatus string
	var planSpecRaw, planPolicyRaw []byte
	var planSpecRevisionID pgtype.UUID
	err = h.DB.QueryRow(r.Context(), `SELECT id,revision,plan_digest,goal,specification,policy,specification_revision_id,status FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2 ORDER BY revision DESC LIMIT 1`, workspaceID, projectID).Scan(&currentPlanID, &currentPlanRevision, &currentPlanDigest, &planGoal, &planSpecRaw, &planPolicyRaw, &planSpecRevisionID, &currentPlanStatus)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to read current plan revision")
		return
	}
	completedNodeKeys := map[string]bool{}
	if currentPlanID.Valid {
		currentPlan.Version = projectorchestration.CurrentPlanVersion
		currentPlan.Goal = planGoal
		currentPlan.SpecificationRevisionID = util.UUIDToString(planSpecRevisionID)
		if err := json.Unmarshal(planSpecRaw, &currentPlan.Specification); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode current plan specification")
			return
		}
		if err := json.Unmarshal(planPolicyRaw, &currentPlan.Policy); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode current plan policy")
			return
		}
		nodeRows, err := h.DB.Query(r.Context(), `SELECT node_key,is_epic,COALESCE(parent_epic_key,''),requirement_ids,kind,title,description,priority,COALESCE(required_role_family,''),required_capabilities,acceptance_criteria,risk_level,max_attempts,status FROM autonomous_project_plan_node WHERE plan_id=$1 ORDER BY created_at,node_key`, currentPlanID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read current plan tasks")
			return
		}
		for nodeRows.Next() {
			var node projectorchestration.NodeSpec
			var requirements, capabilities, criteria []byte
			var kind, risk, status string
			if err := nodeRows.Scan(&node.Key, &node.IsEpic, &node.ParentEpicKey, &requirements, &kind, &node.Title, &node.Description, &node.Priority, &node.RequiredRoleFamily, &capabilities, &criteria, &risk, &node.MaxAttempts, &status); err != nil {
				nodeRows.Close()
				writeError(w, http.StatusInternalServerError, "failed to read current plan tasks")
				return
			}
			node.Kind = projectorchestration.NodeKind(kind)
			node.Risk = projectorchestration.RiskLevel(risk)
			if err := json.Unmarshal(requirements, &node.RequirementIDs); err != nil {
				nodeRows.Close()
				writeError(w, http.StatusInternalServerError, "invalid current plan requirements")
				return
			}
			if err := json.Unmarshal(capabilities, &node.RequiredCapabilities); err != nil {
				nodeRows.Close()
				writeError(w, http.StatusInternalServerError, "invalid current plan capabilities")
				return
			}
			if err := json.Unmarshal(criteria, &node.AcceptanceCriteria); err != nil {
				nodeRows.Close()
				writeError(w, http.StatusInternalServerError, "invalid current plan criteria")
				return
			}
			currentPlan.Nodes = append(currentPlan.Nodes, node)
			if status == "completed" {
				completedNodeKeys[node.Key] = true
			}
		}
		if err := nodeRows.Err(); err != nil {
			nodeRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read current plan tasks")
			return
		}
		nodeRows.Close()
		edgeRows, err := h.DB.Query(r.Context(), `SELECT from_node_key,to_node_key,dependency_type,COALESCE(required_artifact_type,'') FROM autonomous_project_plan_edge WHERE plan_id=$1 ORDER BY from_node_key,to_node_key`, currentPlanID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read current plan dependencies")
			return
		}
		for edgeRows.Next() {
			var edge projectorchestration.EdgeSpec
			var dependencyType string
			if err := edgeRows.Scan(&edge.From, &edge.To, &dependencyType, &edge.RequiredArtifactType); err != nil {
				edgeRows.Close()
				writeError(w, http.StatusInternalServerError, "failed to read current plan dependencies")
				return
			}
			edge.Type = projectorchestration.DependencyType(dependencyType)
			currentPlan.Edges = append(currentPlan.Edges, edge)
		}
		if err := edgeRows.Err(); err != nil {
			edgeRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to read current plan dependencies")
			return
		}
		edgeRows.Close()
	}
	var currentSpecView any = map[string]any{"revision": currentSpecRevision, "digest": currentSpecDigest, "specification": currentSpec}
	if currentSpecRevision == 0 {
		currentSpecView = map[string]any{"revision": int64(0), "digest": "", "specification": nil}
	}
	var currentPlanView any
	if currentPlanID.Valid {
		for i := range items {
			switch items[i].Path {
			case projectorchestration.CanonicalTasksPath:
				candidate, parseErr := projectorchestration.ParseCanonicalTaskDocumentWithCompletion(items[i].Content, currentPlan, uuidToString(projectID), uuidToString(currentPlanID), currentPlanRevision, currentPlanDigest, completedNodeKeys)
				if parseErr != nil {
					items[i].ParseError = parseErr.Error()
					continue
				}
				items[i].SuggestedPlan = &candidate
			case projectorchestration.CanonicalPRDPath, projectorchestration.CanonicalArchitecturePath:
				if items[i].SuggestedSpecification == nil {
					continue
				}
				if currentPlanStatus != "active" && currentPlanStatus != "awaiting_approval" {
					items[i].ParseError = "current plan is not stageable for a scope revision"
					items[i].SuggestedSpecification = nil
					items[i].SuggestedChangedFields = nil
					continue
				}
				candidate := currentPlan
				candidate.Goal = items[i].SuggestedSpecification.Goal
				candidate.Specification = items[i].SuggestedSpecification.LegacySpecification()
				items[i].SuggestedPlan = &candidate
			}
		}
		currentPlanView = map[string]any{"revision": currentPlanRevision, "digest": currentPlanDigest, "status": currentPlanStatus, "plan": currentPlan}
	} else {
		for i := range items {
			if items[i].Path == projectorchestration.CanonicalTasksPath {
				items[i].ParseError = "no current plan revision is available as a base"
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "conflicts": conflicts, "sync": syncSummary, "current_specification": currentSpecView, "current_plan": currentPlanView})
}

// ReviewProjectDocSyncInbox either rejects a disk suggestion or stages an
// immutable specification revision behind the existing explicit approval gate.
func (h *Handler) ReviewProjectDocSyncInbox(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userID, ok := h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	inboxID, err := strconv.ParseInt(chi.URLParam(r, "inboxID"), 10, 64)
	if err != nil || inboxID < 1 {
		writeError(w, http.StatusBadRequest, "invalid document suggestion id")
		return
	}
	var req struct {
		Decision                  string                                     `json:"decision"`
		ContentDigest             string                                     `json:"content_digest"`
		Rationale                 string                                     `json:"rationale"`
		Specification             *projectorchestration.ProjectSpecification `json:"specification,omitempty"`
		ChangedFields             []string                                   `json:"changed_fields,omitempty"`
		Plan                      *projectorchestration.Plan                 `json:"plan,omitempty"`
		BasePlanRevision          int64                                      `json:"base_plan_revision,omitempty"`
		BasePlanDigest            string                                     `json:"base_plan_digest,omitempty"`
		BaseSpecificationRevision int64                                      `json:"base_specification_revision"`
		BaseSpecificationDigest   string                                     `json:"base_specification_digest"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid document review request")
		return
	}
	if req.Decision != "reject" && req.Decision != "stage_specification" && req.Decision != "stage_plan" {
		writeError(w, http.StatusBadRequest, "decision must be reject, stage_specification, or stage_plan")
		return
	}
	if !validProjectSpecificationDigest(req.ContentDigest) {
		writeError(w, http.StatusBadRequest, "content_digest must be a lowercase SHA-256 digest")
		return
	}
	if req.Decision == "stage_specification" {
		if strings.TrimSpace(req.Rationale) == "" {
			writeError(w, http.StatusBadRequest, "rationale is required")
			return
		}
	}
	if req.Decision == "stage_plan" && (strings.TrimSpace(req.Rationale) == "" || req.BasePlanRevision < 1 || !validProjectSpecificationDigest(req.BasePlanDigest)) {
		writeError(w, http.StatusBadRequest, "base plan revision/digest and rationale are required")
		return
	}
	if h.TxStarter == nil {
		writeError(w, http.StatusServiceUnavailable, "document review is unavailable")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to begin document review")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	if err := requireAutonomousControlAdminTx(r.Context(), tx, workspaceID, userID); err != nil {
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return
	}
	if err := requireAutonomousProjectScopeTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if err := lockDocSyncProjectControlTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to lock project document review")
		return
	}
	var path, content, contentDigest, status, daemonID string
	var baseline pgtype.Text
	err = tx.QueryRow(r.Context(), `SELECT document_path,content,content_digest,status,last_synced_digest,daemon_id FROM autonomous_project_doc_sync_inbox WHERE id=$1 AND workspace_id=$2 AND project_id=$3 FOR UPDATE`, inboxID, workspaceID, projectID).Scan(&path, &content, &contentDigest, &status, &baseline, &daemonID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "document suggestion not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load document suggestion")
		return
	}
	if status != "awaiting_approval" || contentDigest != req.ContentDigest {
		writeError(w, http.StatusConflict, "document suggestion changed or is no longer awaiting review")
		return
	}
	if req.Decision == "reject" {
		if _, err := tx.Exec(r.Context(), `UPDATE autonomous_project_doc_sync_inbox SET status='rejected',reviewed_at=now(),reviewed_by=$2 WHERE id=$1`, inboxID, userID); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to reject document suggestion")
			return
		}
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to commit document rejection")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "rejected"})
		return
	}
	var currentSpecID pgtype.UUID
	var currentRevision int64
	var currentDigest string
	var currentSpec projectorchestration.ProjectSpecification
	var currentSpecJSON []byte
	err = tx.QueryRow(r.Context(), `SELECT r.id,r.revision,autonomous_project_specification_digest(r.id),r.specification FROM autonomous_project_specification_head h JOIN autonomous_project_specification_revision r ON r.id=h.specification_revision_id AND r.workspace_id=h.workspace_id AND r.project_id=h.project_id WHERE h.workspace_id=$1 AND h.project_id=$2`, workspaceID, projectID).Scan(&currentSpecID, &currentRevision, &currentDigest, &currentSpecJSON)
	if errors.Is(err, pgx.ErrNoRows) {
		currentSpecID = pgtype.UUID{}
		currentRevision = 0
		currentDigest = ""
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load current project specification")
		return
	}
	if len(currentSpecJSON) > 0 {
		if err := json.Unmarshal(currentSpecJSON, &currentSpec); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode current project specification")
			return
		}
	}
	if currentRevision != req.BaseSpecificationRevision || currentDigest != req.BaseSpecificationDigest {
		writeError(w, http.StatusConflict, "project specification changed; refresh before staging this document")
		return
	}
	var hasPlan bool
	if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2)`, workspaceID, projectID).Scan(&hasPlan); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify project plan")
		return
	}
	if hasPlan && req.Decision == "stage_specification" && (req.Plan == nil || req.BasePlanRevision < 1 || !validProjectSpecificationDigest(req.BasePlanDigest)) {
		writeError(w, http.StatusConflict, "active project scope changes require an exact base plan and plan draft")
		return
	}
	if !hasPlan && req.Plan != nil {
		writeError(w, http.StatusBadRequest, "plan is only accepted when updating a project with an existing plan")
		return
	}
	var currentBaseline pgtype.Text
	err = tx.QueryRow(r.Context(), `SELECT last_synced_digest FROM autonomous_project_doc_sync_state WHERE workspace_id=$1 AND project_id=$2 AND daemon_id=$3 AND document_path=$4`, workspaceID, projectID, daemonID, path).Scan(&currentBaseline)
	if errors.Is(err, pgx.ErrNoRows) {
		currentBaseline = pgtype.Text{}
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify document baseline")
		return
	}
	if currentBaseline.Valid != baseline.Valid || (currentBaseline.Valid && currentBaseline.String != baseline.String) {
		writeError(w, http.StatusConflict, "canonical document baseline changed; refresh before staging")
		return
	}
	if req.Decision == "stage_plan" {
		if path != projectorchestration.CanonicalTasksPath {
			writeError(w, http.StatusConflict, "stage_plan is only valid for TASKS.md suggestions")
			return
		}
		baseID, baseRevision, baseDigest, baseStatus, basePlan, loadErr := loadDocSyncPlanTx(r.Context(), tx, workspaceID, projectID)
		if loadErr != nil {
			writeError(w, http.StatusConflict, "current plan is unavailable for TASKS review")
			return
		}
		if baseRevision != req.BasePlanRevision || baseDigest != req.BasePlanDigest || (baseStatus != "active" && baseStatus != "awaiting_approval") {
			writeError(w, http.StatusConflict, "current plan changed or is not stageable; refresh TASKS.md review")
			return
		}
		completedNodeKeys, statusErr := loadDocumentPlanCompletedNodesTx(r.Context(), tx, baseID)
		if statusErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to read current task completion state")
			return
		}
		parsedPlan, parseErr := projectorchestration.ParseCanonicalTaskDocumentWithCompletion(content, basePlan, uuidToString(projectID), uuidToString(baseID), baseRevision, baseDigest, completedNodeKeys)
		if parseErr != nil {
			writeError(w, http.StatusConflict, "disk suggestion cannot be safely converted to a structured plan: "+parseErr.Error())
			return
		}
		if req.Plan == nil {
			req.Plan = &parsedPlan
		}
		if !reflect.DeepEqual(*req.Plan, parsedPlan) {
			writeError(w, http.StatusBadRequest, "structured plan must match the disk-derived candidate")
			return
		}
		staged, stageErr := stageDocumentPlanRevisionTx(r.Context(), tx, workspaceID, projectID, inboxID, req.ContentDigest, req.BasePlanRevision, req.BasePlanDigest, currentSpecID, currentSpecID, nil, "", true, *req.Plan)
		if stageErr != nil {
			writeError(w, http.StatusConflict, stageErr.Error())
			return
		}
		if _, err := tx.Exec(r.Context(), `UPDATE autonomous_project_doc_sync_inbox SET status='staged',reviewed_at=now(),reviewed_by=$2,staged_plan_id=$3,staged_base_plan_id=$4,staged_base_plan_revision=$5,staged_base_plan_digest=$6 WHERE id=$1`, inboxID, userID, staged.ID, staged.BaseID, staged.BaseRevision, staged.BaseDigest); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to link staged plan revision")
			return
		}
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to commit plan revision")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "staged", "plan_id": staged.ID, "plan_revision": staged.Revision, "plan_digest": staged.Digest})
		return
	}
	if path != projectorchestration.CanonicalPRDPath && path != projectorchestration.CanonicalArchitecturePath {
		writeError(w, http.StatusConflict, "specification review requires PRD.md or ARCHITECTURE.md")
		return
	}
	parsedSpec, parsedFields, err := projectorchestration.ParseCanonicalSpecificationDocument(path, content, currentSpec, uuidToString(workspaceID), uuidToString(projectID), currentRevision, currentDigest)
	if err != nil {
		writeError(w, http.StatusConflict, "disk suggestion cannot be safely converted to a structured specification: "+err.Error())
		return
	}
	if req.Specification == nil {
		req.Specification = &parsedSpec
	}
	if len(req.ChangedFields) == 0 {
		req.ChangedFields = parsedFields
	}
	allowedChanged := map[string]bool{}
	for _, field := range parsedFields {
		allowedChanged[field] = true
	}
	for _, field := range req.ChangedFields {
		if !allowedChanged[field] {
			writeError(w, http.StatusBadRequest, "changed_fields may only select fields changed in the disk suggestion")
			return
		}
	}
	if len(req.ChangedFields) == 0 {
		writeError(w, http.StatusBadRequest, "disk suggestion contains no supported specification changes")
		return
	}
	mergedSpec, err := mergeDocumentSpecification(currentSpec, *req.Specification, req.ChangedFields, path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	parsedMerged, err := mergeDocumentSpecification(currentSpec, parsedSpec, req.ChangedFields, path)
	if err != nil || !reflect.DeepEqual(mergedSpec, parsedMerged) {
		writeError(w, http.StatusBadRequest, "structured specification fields must match the disk-derived candidate")
		return
	}
	if err := projectorchestration.ValidateProjectSpecification(mergedSpec); err != nil {
		writeError(w, http.StatusBadRequest, "invalid project specification")
		return
	}
	proposalID := uuid.NewString()
	changeRequestID := uuid.NewString()
	requestKey := "project-leader-specification:" + proposalID
	proposal := projectorchestration.ProjectLeaderSpecificationProposal{ProposalID: proposalID, Rationale: strings.TrimSpace(req.Rationale), Specification: mergedSpec}
	proposalJSON, err := json.Marshal(proposal)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project specification")
		return
	}
	var revision int64
	if err := tx.QueryRow(r.Context(), `SELECT COALESCE(MAX(revision),0)+1 FROM autonomous_project_specification_revision WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&revision); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to allocate specification revision")
		return
	}
	var revisionID pgtype.UUID
	impact := map[string]any{"level": "high", "requires_approval": true, "reasons": []string{"disk-originated specification must receive explicit project approval"}}
	impactJSON, _ := json.Marshal(impact)
	if _, err := tx.Exec(r.Context(), `INSERT INTO autonomous_project_change_request(id,workspace_id,project_id,request_key,request_type,state,source,source_ref,request_text,proposal,impact,base_specification_revision_id) VALUES($1,$2,$3,$4,'requirement_change','approval_required','project_director',$5,$6,$7,$8,$9)`, changeRequestID, workspaceID, projectID, requestKey, proposalID, strings.TrimSpace(mergedSpec.Goal)+"\n\n"+strings.TrimSpace(req.Rationale), proposalJSON, impactJSON, currentSpecID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to stage specification proposal")
		return
	}
	encodedSpec, err := json.Marshal(mergedSpec)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project specification")
		return
	}
	if err := tx.QueryRow(r.Context(), `INSERT INTO autonomous_project_specification_revision(workspace_id,project_id,revision,source_kind,source_ref,goal,specification) VALUES($1,$2,$3,'change_request',$4,$5,$6) RETURNING id`, workspaceID, projectID, revision, changeRequestID, mergedSpec.Goal, encodedSpec).Scan(&revisionID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create specification revision")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE autonomous_project_change_request SET proposed_specification_revision_id=$2 WHERE id=$1`, changeRequestID, revisionID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to link specification revision")
		return
	}
	var stagedPlan *stagedDocumentPlan
	if hasPlan {
		legacySpec := mergedSpec.LegacySpecification()
		requestedPlan := *req.Plan
		requestedPlan.Specification = legacySpec
		requestedPlan.Goal = mergedSpec.Goal
		candidate, err := stageDocumentPlanRevisionTx(r.Context(), tx, workspaceID, projectID, inboxID, req.ContentDigest, req.BasePlanRevision, req.BasePlanDigest, currentSpecID, revisionID, &legacySpec, mergedSpec.Goal, false, requestedPlan)
		if err != nil {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		stagedPlan = &candidate
	}
	var updateErr error
	if stagedPlan == nil {
		_, updateErr = tx.Exec(r.Context(), `UPDATE autonomous_project_doc_sync_inbox SET status='staged',reviewed_at=now(),reviewed_by=$2,staged_change_request_id=$3 WHERE id=$1`, inboxID, userID, changeRequestID)
	} else {
		_, updateErr = tx.Exec(r.Context(), `UPDATE autonomous_project_doc_sync_inbox SET status='staged',reviewed_at=now(),reviewed_by=$2,staged_change_request_id=$3,staged_plan_id=$4,staged_base_plan_id=$5,staged_base_plan_revision=$6,staged_base_plan_digest=$7 WHERE id=$1`, inboxID, userID, changeRequestID, stagedPlan.ID, stagedPlan.BaseID, stagedPlan.BaseRevision, stagedPlan.BaseDigest)
	}
	if updateErr != nil {
		writeError(w, http.StatusInternalServerError, "failed to link staged specification proposal")
		return
	}
	var stagedDigest string
	if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_specification_digest($1)`, revisionID).Scan(&stagedDigest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to calculate specification digest")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit specification proposal")
		return
	}
	response := map[string]any{"status": "staged", "change_request_id": changeRequestID, "specification_revision_id": uuidToString(revisionID), "specification_revision": revision, "specification_digest": stagedDigest}
	if stagedPlan != nil {
		response["plan_id"] = stagedPlan.ID
		response["plan_revision"] = stagedPlan.Revision
		response["plan_digest"] = stagedPlan.Digest
	}
	writeJSON(w, http.StatusAccepted, response)
}

// Plan review and plan approval both take this row before locking a plan or
// inbox row. Serializing document review here prevents an inbox→plan→control
// lock cycle with ApprovePlanTx, which uses control→plan→inbox.
func lockDocSyncProjectControlTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID) error {
	if _, err := tx.Exec(ctx, `INSERT INTO autonomous_project_control(project_id,workspace_id,paused,updated_at) VALUES($1,$2,false,now()) ON CONFLICT(project_id) DO NOTHING`, projectID, workspaceID); err != nil {
		return err
	}
	var locked bool
	return tx.QueryRow(ctx, `SELECT true FROM autonomous_project_control WHERE workspace_id=$1 AND project_id=$2 FOR UPDATE`, workspaceID, projectID).Scan(&locked)
}

func mergeDocumentSpecification(base, patch projectorchestration.ProjectSpecification, fields []string, path string) (projectorchestration.ProjectSpecification, error) {
	allowed := map[string]bool{}
	if path == projectorchestration.CanonicalPRDPath {
		for _, field := range []string{"goal", "summary", "personas", "scope_in", "requirements", "non_functional_requirements", "constraints", "non_goals", "deferred_features", "definition_of_done", "acceptance_expectations"} {
			allowed[field] = true
		}
	} else if path == projectorchestration.CanonicalArchitecturePath {
		for _, field := range []string{"constraints", "architecture_contract.target_platforms", "architecture_contract.technology_stack", "architecture_contract.directory_structure", "architecture_contract.forbidden_deps", "architecture_contract.active_adrs"} {
			allowed[field] = true
		}
	} else {
		return base, errors.New("document path cannot update project specification")
	}
	seen := map[string]bool{}
	for _, field := range fields {
		if !allowed[field] || seen[field] {
			return base, fmt.Errorf("changed field %q is unsupported or duplicated for this document", field)
		}
		seen[field] = true
		switch field {
		case "goal":
			base.Goal = patch.Goal
		case "summary":
			base.Summary = patch.Summary
		case "personas":
			base.Personas = append([]string(nil), patch.Personas...)
		case "scope_in":
			base.ScopeIn = append([]string(nil), patch.ScopeIn...)
		case "requirements":
			base.Requirements = append([]projectorchestration.SpecificationRequirement(nil), patch.Requirements...)
		case "non_functional_requirements":
			base.NonFunctionalRequirements = append([]string(nil), patch.NonFunctionalRequirements...)
		case "constraints":
			base.Constraints = append([]string(nil), patch.Constraints...)
		case "non_goals":
			base.NonGoals = append([]string(nil), patch.NonGoals...)
		case "deferred_features":
			base.DeferredFeatures = append([]string(nil), patch.DeferredFeatures...)
		case "definition_of_done":
			base.DefinitionOfDone = append([]string(nil), patch.DefinitionOfDone...)
		case "acceptance_expectations":
			base.AcceptanceExpectations = append([]string(nil), patch.AcceptanceExpectations...)
		case "architecture_contract.target_platforms":
			base.ArchitectureContract.TargetPlatforms = append([]string(nil), patch.ArchitectureContract.TargetPlatforms...)
		case "architecture_contract.technology_stack":
			base.ArchitectureContract.TechnologyStack = append([]string(nil), patch.ArchitectureContract.TechnologyStack...)
		case "architecture_contract.directory_structure":
			base.ArchitectureContract.DirectoryStructure = append([]string(nil), patch.ArchitectureContract.DirectoryStructure...)
		case "architecture_contract.forbidden_deps":
			base.ArchitectureContract.ForbiddenDeps = append([]string(nil), patch.ArchitectureContract.ForbiddenDeps...)
		case "architecture_contract.active_adrs":
			base.ArchitectureContract.ActiveADRs = append([]string(nil), patch.ArchitectureContract.ActiveADRs...)
		}
	}
	return base, nil
}

func adoptApprovedSpecificationDocSyncBaselineTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID, changeRequestID pgtype.UUID, revision int64) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO autonomous_project_doc_sync_state(workspace_id,project_id,daemon_id,document_path,last_synced_digest,last_synced_content,spec_revision,sync_status,conflict_details)
		SELECT i.workspace_id,i.project_id,i.daemon_id,i.document_path,i.content_digest,i.content,$4,'pending','{}'::jsonb
		FROM autonomous_project_doc_sync_inbox i
		WHERE i.workspace_id=$1 AND i.project_id=$2 AND i.staged_change_request_id=$3 AND i.status='staged'
		ON CONFLICT(workspace_id,project_id,daemon_id,document_path) DO UPDATE SET
		 last_synced_digest=EXCLUDED.last_synced_digest,last_synced_content=EXCLUDED.last_synced_content,spec_revision=EXCLUDED.spec_revision,
		 sync_status='pending',conflict_details='{}'::jsonb,updated_at=now()
	`, workspaceID, projectID, changeRequestID, revision)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE autonomous_project_doc_sync_inbox SET status='accepted' WHERE workspace_id=$1 AND project_id=$2 AND staged_change_request_id=$3 AND staged_plan_id IS NULL AND status='staged'`, workspaceID, projectID, changeRequestID)
	return err
}

func adoptApprovedPlanDocSyncBaselineTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID, planDigest string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO autonomous_project_doc_sync_state(workspace_id,project_id,daemon_id,document_path,last_synced_digest,last_synced_content,plan_revision,sync_status,conflict_details)
		SELECT i.workspace_id,i.project_id,i.daemon_id,i.document_path,i.content_digest,i.content,p.revision,'pending','{}'::jsonb
		FROM autonomous_project_doc_sync_inbox i
		JOIN autonomous_project_plan p ON p.id=i.staged_plan_id AND p.workspace_id=i.workspace_id AND p.project_id=i.project_id
		WHERE i.workspace_id=$1 AND i.project_id=$2 AND p.plan_digest=$3 AND p.status='active' AND i.status='staged'
		ON CONFLICT(workspace_id,project_id,daemon_id,document_path) DO UPDATE SET
		 last_synced_digest=EXCLUDED.last_synced_digest,last_synced_content=EXCLUDED.last_synced_content,plan_revision=EXCLUDED.plan_revision,
		 sync_status='pending',conflict_details='{}'::jsonb,updated_at=now()
	`, workspaceID, projectID, planDigest)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE autonomous_project_doc_sync_inbox i SET status='accepted' FROM autonomous_project_plan p WHERE i.workspace_id=$1 AND i.project_id=$2 AND p.workspace_id=i.workspace_id AND p.project_id=i.project_id AND p.id=i.staged_plan_id AND p.plan_digest=$3 AND p.status='active' AND i.status='staged'`, workspaceID, projectID, planDigest)
	return err
}

type stagedDocumentPlan struct {
	ID           string
	Revision     int64
	Digest       string
	BaseID       string
	BaseRevision int64
	BaseDigest   string
}

func loadDocSyncPlanTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID) (pgtype.UUID, int64, string, string, projectorchestration.Plan, error) {
	return loadDocSyncPlanAtRevisionTx(ctx, tx, workspaceID, projectID, 0)
}

func loadDocSyncPlanAtRevisionTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID, targetRevision int64) (pgtype.UUID, int64, string, string, projectorchestration.Plan, error) {
	var planID, specificationRevisionID pgtype.UUID
	var revision int64
	var digest, status, goal string
	var specificationJSON, policyJSON []byte
	if err := tx.QueryRow(ctx, `SELECT id,revision,plan_digest,status,goal,specification,policy,specification_revision_id FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2 AND ($3=0 OR revision=$3) ORDER BY revision DESC LIMIT 1`, workspaceID, projectID, targetRevision).Scan(&planID, &revision, &digest, &status, &goal, &specificationJSON, &policyJSON, &specificationRevisionID); err != nil {
		return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
	}
	plan := projectorchestration.Plan{Version: projectorchestration.CurrentPlanVersion, Goal: goal, SpecificationRevisionID: uuidToString(specificationRevisionID)}
	if err := json.Unmarshal(specificationJSON, &plan.Specification); err != nil {
		return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
	}
	if err := json.Unmarshal(policyJSON, &plan.Policy); err != nil {
		return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
	}
	nodeRows, err := tx.Query(ctx, `SELECT node_key,is_epic,COALESCE(parent_epic_key,''),kind,title,description,priority,COALESCE(required_role_family,''),required_capabilities,acceptance_criteria,requirement_ids,risk_level,max_attempts FROM autonomous_project_plan_node WHERE plan_id=$1 ORDER BY created_at,node_key`, planID)
	if err != nil {
		return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
	}
	for nodeRows.Next() {
		var node projectorchestration.NodeSpec
		var requirements, capabilities, criteria []byte
		var kind, risk string
		if err := nodeRows.Scan(&node.Key, &node.IsEpic, &node.ParentEpicKey, &kind, &node.Title, &node.Description, &node.Priority, &node.RequiredRoleFamily, &capabilities, &criteria, &requirements, &risk, &node.MaxAttempts); err != nil {
			nodeRows.Close()
			return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
		}
		node.Kind = projectorchestration.NodeKind(kind)
		node.Risk = projectorchestration.RiskLevel(risk)
		if err := json.Unmarshal(requirements, &node.RequirementIDs); err != nil {
			nodeRows.Close()
			return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
		}
		if err := json.Unmarshal(capabilities, &node.RequiredCapabilities); err != nil {
			nodeRows.Close()
			return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
		}
		if err := json.Unmarshal(criteria, &node.AcceptanceCriteria); err != nil {
			nodeRows.Close()
			return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
		}
		plan.Nodes = append(plan.Nodes, node)
	}
	if err := nodeRows.Err(); err != nil {
		nodeRows.Close()
		return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
	}
	nodeRows.Close()
	edgeRows, err := tx.Query(ctx, `SELECT from_node_key,to_node_key,dependency_type,COALESCE(required_artifact_type,'') FROM autonomous_project_plan_edge WHERE plan_id=$1 ORDER BY from_node_key,to_node_key`, planID)
	if err != nil {
		return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
	}
	for edgeRows.Next() {
		var edge projectorchestration.EdgeSpec
		var dependencyType string
		if err := edgeRows.Scan(&edge.From, &edge.To, &dependencyType, &edge.RequiredArtifactType); err != nil {
			edgeRows.Close()
			return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
		}
		edge.Type = projectorchestration.DependencyType(dependencyType)
		plan.Edges = append(plan.Edges, edge)
	}
	if err := edgeRows.Err(); err != nil {
		edgeRows.Close()
		return pgtype.UUID{}, 0, "", "", projectorchestration.Plan{}, err
	}
	edgeRows.Close()
	return planID, revision, digest, status, plan, nil
}

func loadDocumentPlanCompletedNodesTx(ctx context.Context, tx pgx.Tx, planID pgtype.UUID) (map[string]bool, error) {
	rows, err := tx.Query(ctx, `SELECT node_key FROM autonomous_project_plan_node WHERE plan_id=$1 AND status='completed'`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	completed := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		completed[key] = true
	}
	return completed, rows.Err()
}

func stageDocumentPlanRevisionTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID, inboxID int64, contentDigest string, baseRevision int64, baseDigest string, baseSpecificationRevisionID, specificationRevisionID pgtype.UUID, specificationOverride *projectorchestration.Specification, goalOverride string, requireApprovedSpecification bool, requested projectorchestration.Plan) (stagedDocumentPlan, error) {
	if tx == nil || !workspaceID.Valid || !projectID.Valid || !baseSpecificationRevisionID.Valid || !specificationRevisionID.Valid {
		return stagedDocumentPlan{}, errors.New("approved project specification and transaction are required")
	}
	var planID, specRevisionID pgtype.UUID
	var revision int64
	var status, planDigest, goal string
	var specJSON, policyJSON []byte
	err := tx.QueryRow(ctx, `SELECT id,revision,status,plan_digest,goal,specification,policy,specification_revision_id FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2 ORDER BY revision DESC LIMIT 1 FOR UPDATE`, workspaceID, projectID).Scan(&planID, &revision, &status, &planDigest, &goal, &specJSON, &policyJSON, &specRevisionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return stagedDocumentPlan{}, errors.New("project has no plan revision to reconcile")
	}
	if err != nil {
		return stagedDocumentPlan{}, err
	}
	if revision != baseRevision || planDigest != baseDigest {
		return stagedDocumentPlan{}, errors.New("project plan changed; refresh before staging TASKS.md")
	}
	var canonicalDigest string
	if err := tx.QueryRow(ctx, `SELECT autonomous_project_plan_digest($1)`, planID).Scan(&canonicalDigest); err != nil {
		return stagedDocumentPlan{}, err
	}
	if canonicalDigest != baseDigest {
		return stagedDocumentPlan{}, errors.New("base plan digest is stale or invalid")
	}
	if status != "active" && status != "awaiting_approval" {
		return stagedDocumentPlan{}, errors.New("latest plan is not editable")
	}
	if requireApprovedSpecification {
		var specApproved bool
		if err := tx.QueryRow(ctx, `SELECT autonomous_project_specification_approved($1)`, specificationRevisionID).Scan(&specApproved); err != nil {
			return stagedDocumentPlan{}, err
		}
		if !specApproved {
			return stagedDocumentPlan{}, errors.New("current project specification is not approved")
		}
	}
	if !specRevisionID.Valid || specRevisionID != baseSpecificationRevisionID {
		return stagedDocumentPlan{}, errors.New("plan is bound to a stale specification revision")
	}
	startedNodes, err := loadStartedDocumentPlanNodesTx(ctx, tx, planID)
	if err != nil {
		return stagedDocumentPlan{}, err
	}
	var spec projectorchestration.Specification
	var policy projectorchestration.Policy
	if err := json.Unmarshal(specJSON, &spec); err != nil {
		return stagedDocumentPlan{}, err
	}
	if err := json.Unmarshal(policyJSON, &policy); err != nil {
		return stagedDocumentPlan{}, err
	}
	if specificationOverride != nil {
		spec = *specificationOverride
	}
	if specificationOverride != nil {
		goal = strings.TrimSpace(goalOverride)
		if goal == "" {
			return stagedDocumentPlan{}, errors.New("staged specification goal is required")
		}
		if strings.TrimSpace(requested.Goal) != "" && strings.TrimSpace(requested.Goal) != goal {
			return stagedDocumentPlan{}, errors.New("staged plan goal must match the proposed project specification")
		}
	} else if strings.TrimSpace(requested.Goal) != "" && strings.TrimSpace(requested.Goal) != goal {
		return stagedDocumentPlan{}, errors.New("TASKS.md cannot change the approved project goal")
	}
	plan := projectorchestration.Plan{Version: projectorchestration.CurrentPlanVersion, Goal: goal, Specification: spec, Policy: policy, Nodes: requested.Nodes, Edges: requested.Edges, SpecificationRevisionID: util.UUIDToString(specificationRevisionID)}
	if err := projectorchestration.ValidatePlan(plan, projectorchestration.DefaultMaxNodes); err != nil {
		return stagedDocumentPlan{}, fmt.Errorf("invalid task plan: %w", err)
	}
	if err := projectorchestration.ValidateRequirementCoverage(plan); err != nil {
		return stagedDocumentPlan{}, fmt.Errorf("task plan does not cover requirements: %w", err)
	}
	if len(startedNodes) > 0 {
		requestedByKey := make(map[string]projectorchestration.NodeSpec, len(plan.Nodes))
		for _, node := range plan.Nodes {
			requestedByKey[node.Key] = node
		}
		for key, prior := range startedNodes {
			current, exists := requestedByKey[key]
			if !exists || !reflect.DeepEqual(prior, current) {
				return stagedDocumentPlan{}, fmt.Errorf("started task %q must remain unchanged in TASKS.md", key)
			}
		}
		priorEdges, err := loadDocumentPlanEdgesTx(ctx, tx, planID)
		if err != nil {
			return stagedDocumentPlan{}, err
		}
		if !sameEdges(priorEdges, plan.Edges) {
			return stagedDocumentPlan{}, errors.New("dependencies cannot change while plan tasks are started")
		}
	}
	var nextRevision int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(revision),0)+1 FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2`, workspaceID, projectID).Scan(&nextRevision); err != nil {
		return stagedDocumentPlan{}, err
	}
	specEncoded, err := json.Marshal(spec)
	if err != nil {
		return stagedDocumentPlan{}, err
	}
	policyEncoded, err := json.Marshal(policy)
	if err != nil {
		return stagedDocumentPlan{}, err
	}
	sourceRevision := fmt.Sprintf("doc-sync:%d:%s", inboxID, contentDigest)
	var newPlanID pgtype.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO autonomous_project_plan(workspace_id,project_id,revision,source_revision,specification_revision_id,planner_name,goal,specification,policy,status,plan_digest) VALUES($1,$2,$3,$4,$5,'Project document sync',$6,$7,$8,'awaiting_approval',repeat('0',64)) RETURNING id`, workspaceID, projectID, nextRevision, sourceRevision, specificationRevisionID, goal, specEncoded, policyEncoded).Scan(&newPlanID); err != nil {
		return stagedDocumentPlan{}, err
	}
	for _, node := range plan.Nodes {
		capabilities, _ := json.Marshal(node.RequiredCapabilities)
		criteria, _ := json.Marshal(node.AcceptanceCriteria)
		requirementIDs, _ := json.Marshal(node.RequirementIDs)
		maxAttempts := node.MaxAttempts
		if maxAttempts <= 0 {
			maxAttempts = 3
		}
		if _, err := tx.Exec(ctx, `INSERT INTO autonomous_project_plan_node(plan_id,workspace_id,project_id,node_key,is_epic,parent_epic_key,kind,title,description,priority,required_role_family,required_capabilities,acceptance_criteria,requirement_ids,risk_level,max_attempts) VALUES($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9,$10,NULLIF($11,''),$12,$13,$14,$15,$16)`, newPlanID, workspaceID, projectID, node.Key, node.IsEpic, node.ParentEpicKey, string(node.Kind), node.Title, node.Description, node.Priority, node.RequiredRoleFamily, capabilities, criteria, requirementIDs, string(node.Risk), maxAttempts); err != nil {
			return stagedDocumentPlan{}, err
		}
	}
	for _, edge := range plan.Edges {
		if _, err := tx.Exec(ctx, `INSERT INTO autonomous_project_plan_edge(plan_id,workspace_id,project_id,from_node_key,to_node_key,dependency_type,required_artifact_type) VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,''))`, newPlanID, workspaceID, projectID, edge.From, edge.To, string(edge.Type), edge.RequiredArtifactType); err != nil {
			return stagedDocumentPlan{}, err
		}
	}
	if len(startedNodes) > 0 {
		if _, err := tx.Exec(ctx, `UPDATE autonomous_project_plan_node fresh SET materialized_issue_id=prior.materialized_issue_id,assigned_role=prior.assigned_role,assigned_agent_id=prior.assigned_agent_id,attempt=prior.attempt,status=prior.status,ready_at=prior.ready_at,started_at=prior.started_at,completed_at=prior.completed_at,blocked_category=prior.blocked_category,blocked_reason=prior.blocked_reason,evidence_bundle=prior.evidence_bundle,evidence_digest=prior.evidence_digest,human_review_required=prior.human_review_required,evidence_gate_enforced=prior.evidence_gate_enforced,updated_at=now() FROM autonomous_project_plan_node prior WHERE fresh.plan_id=$1 AND prior.plan_id=$2 AND fresh.node_key=prior.node_key AND (prior.status<>'pending' OR prior.materialized_issue_id IS NOT NULL)`, newPlanID, planID); err != nil {
			return stagedDocumentPlan{}, err
		}
	}
	var digest string
	if err := tx.QueryRow(ctx, `UPDATE autonomous_project_plan SET plan_digest=autonomous_project_plan_digest(id),updated_at=now() WHERE id=$1 RETURNING plan_digest`, newPlanID).Scan(&digest); err != nil {
		return stagedDocumentPlan{}, err
	}
	return stagedDocumentPlan{ID: util.UUIDToString(newPlanID), Revision: nextRevision, Digest: digest, BaseID: util.UUIDToString(planID), BaseRevision: revision, BaseDigest: baseDigest}, nil
}

func loadStartedDocumentPlanNodesTx(ctx context.Context, tx pgx.Tx, planID pgtype.UUID) (map[string]projectorchestration.NodeSpec, error) {
	rows, err := tx.Query(ctx, `SELECT node_key,is_epic,COALESCE(parent_epic_key,''),kind,title,description,priority,COALESCE(required_role_family,''),required_capabilities,acceptance_criteria,requirement_ids,risk_level,max_attempts FROM autonomous_project_plan_node WHERE plan_id=$1 AND (status<>'pending' OR materialized_issue_id IS NOT NULL)`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]projectorchestration.NodeSpec{}
	for rows.Next() {
		var n projectorchestration.NodeSpec
		var kind, risk string
		var caps, criteria, requirements []byte
		if err := rows.Scan(&n.Key, &n.IsEpic, &n.ParentEpicKey, &kind, &n.Title, &n.Description, &n.Priority, &n.RequiredRoleFamily, &caps, &criteria, &requirements, &risk, &n.MaxAttempts); err != nil {
			return nil, err
		}
		n.Kind = projectorchestration.NodeKind(kind)
		n.Risk = projectorchestration.RiskLevel(risk)
		if err := json.Unmarshal(caps, &n.RequiredCapabilities); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(criteria, &n.AcceptanceCriteria); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(requirements, &n.RequirementIDs); err != nil {
			return nil, err
		}
		out[n.Key] = n
	}
	return out, rows.Err()
}

func loadDocumentPlanEdgesTx(ctx context.Context, tx pgx.Tx, planID pgtype.UUID) ([]projectorchestration.EdgeSpec, error) {
	rows, err := tx.Query(ctx, `SELECT from_node_key,to_node_key,dependency_type,COALESCE(required_artifact_type,'') FROM autonomous_project_plan_edge WHERE plan_id=$1 ORDER BY from_node_key,to_node_key`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []projectorchestration.EdgeSpec{}
	for rows.Next() {
		var edge projectorchestration.EdgeSpec
		var kind string
		if err := rows.Scan(&edge.From, &edge.To, &kind, &edge.RequiredArtifactType); err != nil {
			return nil, err
		}
		edge.Type = projectorchestration.DependencyType(kind)
		out = append(out, edge)
	}
	return out, rows.Err()
}

func sameEdges(a, b []projectorchestration.EdgeSpec) bool {
	if len(a) != len(b) {
		return false
	}
	key := func(e projectorchestration.EdgeSpec) string {
		return e.From + "\x00" + e.To + "\x00" + string(e.Type) + "\x00" + e.RequiredArtifactType
	}
	keys := make([]string, 0, len(a))
	for _, e := range a {
		keys = append(keys, key(e))
	}
	sort.Strings(keys)
	other := make([]string, 0, len(b))
	for _, e := range b {
		other = append(other, key(e))
	}
	sort.Strings(other)
	return reflect.DeepEqual(keys, other)
}

func canonicalDocSyncPath(path string) bool {
	switch path {
	case projectorchestration.CanonicalPRDPath, projectorchestration.CanonicalArchitecturePath, projectorchestration.CanonicalTasksPath, projectorchestration.CanonicalContractPath:
		return true
	default:
		return false
	}
}

func loadCanonicalDocsInputTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID) (projectorchestration.CanonicalDocsInput, error) {
	var revisionID pgtype.UUID
	var specRevision int64
	var specRaw []byte
	var specDigest string
	err := tx.QueryRow(ctx, `
		SELECT r.id,r.revision,r.specification,autonomous_project_specification_digest(r.id)
		FROM autonomous_project_specification_head h JOIN autonomous_project_specification_revision r
		  ON r.id=h.specification_revision_id AND r.workspace_id=h.workspace_id AND r.project_id=h.project_id
		WHERE h.workspace_id=$1 AND h.project_id=$2
	`, workspaceID, projectID).Scan(&revisionID, &specRevision, &specRaw, &specDigest)
	if err != nil {
		return projectorchestration.CanonicalDocsInput{}, err
	}
	var specification projectorchestration.ProjectSpecification
	if err := json.Unmarshal(specRaw, &specification); err != nil {
		return projectorchestration.CanonicalDocsInput{}, err
	}
	if err := tx.QueryRow(ctx, `SELECT goal FROM autonomous_project_specification_revision WHERE id=$1`, revisionID).Scan(&specification.Goal); err != nil {
		return projectorchestration.CanonicalDocsInput{}, err
	}
	input := projectorchestration.CanonicalDocsInput{WorkspaceID: util.UUIDToString(workspaceID), ProjectID: util.UUIDToString(projectID), Specification: specification, SpecificationRev: specRevision, SpecificationDigest: specDigest}
	var planID pgtype.UUID
	var planRevision int64
	var goal, planDigest string
	var planSpecRaw, policyRaw []byte
	err = tx.QueryRow(ctx, `SELECT id,revision,goal,specification,policy,plan_digest FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2 AND status='active' ORDER BY revision DESC LIMIT 1`, workspaceID, projectID).Scan(&planID, &planRevision, &goal, &planSpecRaw, &policyRaw, &planDigest)
	if errors.Is(err, pgx.ErrNoRows) {
		return input, nil
	}
	if err != nil {
		return projectorchestration.CanonicalDocsInput{}, err
	}
	var plan projectorchestration.Plan
	plan.Goal = goal
	plan.SpecificationRevisionID = util.UUIDToString(revisionID)
	if err := json.Unmarshal(planSpecRaw, &plan.Specification); err != nil {
		return projectorchestration.CanonicalDocsInput{}, err
	}
	if err := json.Unmarshal(policyRaw, &plan.Policy); err != nil {
		return projectorchestration.CanonicalDocsInput{}, err
	}
	input.CompletedNodeKeys = map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT node_key,is_epic,parent_epic_key,requirement_ids,kind,title,description,priority,required_role_family,required_capabilities,acceptance_criteria,risk_level,max_attempts,status FROM autonomous_project_plan_node WHERE workspace_id=$1 AND project_id=$2 AND plan_id=$3 ORDER BY priority,node_key`, workspaceID, projectID, planID)
	if err != nil {
		return projectorchestration.CanonicalDocsInput{}, err
	}
	for rows.Next() {
		var node projectorchestration.NodeSpec
		var parent, role pgtype.Text
		var requirements, capabilities, criteria []byte
		var status string
		if err := rows.Scan(&node.Key, &node.IsEpic, &parent, &requirements, &node.Kind, &node.Title, &node.Description, &node.Priority, &role, &capabilities, &criteria, &node.Risk, &node.MaxAttempts, &status); err != nil {
			rows.Close()
			return projectorchestration.CanonicalDocsInput{}, err
		}
		node.ParentEpicKey, node.RequiredRoleFamily = parent.String, role.String
		if err := json.Unmarshal(requirements, &node.RequirementIDs); err != nil {
			rows.Close()
			return projectorchestration.CanonicalDocsInput{}, err
		}
		if err := json.Unmarshal(capabilities, &node.RequiredCapabilities); err != nil {
			rows.Close()
			return projectorchestration.CanonicalDocsInput{}, err
		}
		if err := json.Unmarshal(criteria, &node.AcceptanceCriteria); err != nil {
			rows.Close()
			return projectorchestration.CanonicalDocsInput{}, err
		}
		plan.Nodes = append(plan.Nodes, node)
		if status == "completed" {
			input.CompletedNodeKeys[node.Key] = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return projectorchestration.CanonicalDocsInput{}, err
	}
	rows.Close()
	edges, err := tx.Query(ctx, `SELECT from_node_key,to_node_key,dependency_type FROM autonomous_project_plan_edge WHERE workspace_id=$1 AND project_id=$2 AND plan_id=$3 ORDER BY from_node_key,to_node_key`, workspaceID, projectID, planID)
	if err != nil {
		return projectorchestration.CanonicalDocsInput{}, err
	}
	for edges.Next() {
		var edge projectorchestration.EdgeSpec
		if err := edges.Scan(&edge.From, &edge.To, &edge.Type); err != nil {
			edges.Close()
			return projectorchestration.CanonicalDocsInput{}, err
		}
		plan.Edges = append(plan.Edges, edge)
	}
	if err := edges.Err(); err != nil {
		edges.Close()
		return projectorchestration.CanonicalDocsInput{}, err
	}
	edges.Close()
	input.Plan, input.PlanID, input.PlanRevision, input.PlanDigest = plan, util.UUIDToString(planID), planRevision, planDigest
	return input, nil
}
