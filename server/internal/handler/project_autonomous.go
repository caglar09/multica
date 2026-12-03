package handler

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/service"
	"github.com/multica-ai/multica/server/internal/teamprovision"
	"github.com/multica-ai/multica/server/internal/util"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

type AutonomousControlResponse struct {
	Paused            bool    `json:"paused"`
	PausedAt          *string `json:"paused_at"`
	CancelledAt       *string `json:"cancelled_at"`
	ReplanRequestedAt *string `json:"replan_requested_at"`
	ReplanCompletedAt *string `json:"replan_completed_at"`
	LastError         *string `json:"last_error"`
}

type AutonomousProjectBootstrapResponse struct {
	AutonomyMode  string          `json:"autonomy_mode"`
	AutonomyLevel string          `json:"autonomy_level"`
	Brief         string          `json:"brief"`
	Knowledge     json.RawMessage `json:"knowledge"`
	Policy        json.RawMessage `json:"policy"`
	Budget        json.RawMessage `json:"budget"`
	Status        string          `json:"status"`
	UpdatedAt     string          `json:"updated_at"`
}

type AutonomousScopingResponse struct {
	Status            string                                     `json:"status"`
	ReadinessScore    int                                        `json:"readiness_score"`
	MissingDimensions []string                                   `json:"missing_dimensions"`
	TurnCount         int                                        `json:"turn_count"`
	Questions         []projectorchestration.ScopingQuestion     `json:"questions"`
	Specification     *projectorchestration.ProjectSpecification `json:"specification,omitempty"`
	SessionID         string                                     `json:"session_id,omitempty"`
	TaskID            string                                     `json:"task_id,omitempty"`
	PendingTaskID     string                                     `json:"pending_task_id,omitempty"`
}

type AutonomousTeamDraftResponse struct {
	Status                  string          `json:"status"`
	PlannerName             string          `json:"planner_name"`
	PlannerModel            *string         `json:"planner_model"`
	Plan                    json.RawMessage `json:"plan"`
	SelectionDigest         string          `json:"selection_digest"`
	DefaultRuntimeID        *string         `json:"default_runtime_id"`
	DefaultSkillIDs         []string        `json:"default_skill_ids"`
	CreatedAt               string          `json:"created_at"`
	UpdatedAt               string          `json:"updated_at"`
	ContinuationStartedAt   *string         `json:"continuation_started_at"`
	ContinuationCompletedAt *string         `json:"continuation_completed_at"`
}

type AutonomousRuntimeOptionResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Provider    string `json:"provider"`
	RuntimeMode string `json:"runtime_mode"`
	Status      string `json:"status"`
}

type AutonomousSkillOptionResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type AutonomousTeamMemberResponse struct {
	Role              string          `json:"role"`
	Family            string          `json:"family"`
	AgentID           string          `json:"agent_id"`
	AgentName         string          `json:"agent_name"`
	Capabilities      json.RawMessage `json:"capabilities"`
	Responsibilities  json.RawMessage `json:"responsibilities"`
	AuthorityBoundary json.RawMessage `json:"authority_boundary"`
	Reason            string          `json:"reason"`
	Active            bool            `json:"active"`
	CurrentTaskID     *string         `json:"current_task_id"`
	CurrentTaskTitle  *string         `json:"current_task_title"`
	CurrentTaskStatus *string         `json:"current_task_status"`
	CreatedAt         string          `json:"created_at"`
}

type AutonomousTeamResponse struct {
	ID            string                         `json:"id"`
	SquadID       string                         `json:"squad_id"`
	LeaderAgentID string                         `json:"leader_agent_id"`
	LeaderName    string                         `json:"leader_name"`
	Intent        string                         `json:"intent"`
	Status        string                         `json:"status"`
	PlannerName   string                         `json:"planner_name"`
	PlannerModel  *string                        `json:"planner_model"`
	PlanRevision  int64                          `json:"plan_revision"`
	LastPlannedAt *string                        `json:"last_planned_at"`
	UpdatedAt     string                         `json:"updated_at"`
	Members       []AutonomousTeamMemberResponse `json:"members"`
}

type AutonomousActionResponse struct {
	ID          string  `json:"id"`
	RunID       string  `json:"run_id"`
	ActionType  string  `json:"action_type"`
	Status      string  `json:"status"`
	Attempts    int     `json:"attempts"`
	MaxAttempts int     `json:"max_attempts"`
	LastError   *string `json:"last_error"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
}

type AutonomousWorkflowResponse struct {
	ID              string  `json:"id"`
	IssueID         string  `json:"issue_id"`
	IssueTitle      string  `json:"issue_title"`
	State           string  `json:"state"`
	Revision        int64   `json:"revision"`
	ReviewCycles    int     `json:"review_cycles"`
	OwnerAgentID    *string `json:"owner_agent_id"`
	OwnerAgentName  *string `json:"owner_agent_name"`
	ReviewerAgentID *string `json:"reviewer_agent_id"`
	ReviewerName    *string `json:"reviewer_agent_name"`
	PendingActions  int64   `json:"pending_actions"`
	FailedActions   int64   `json:"failed_actions"`
	UpdatedAt       string  `json:"updated_at"`
}

type AutonomousActivityResponse struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Title     string         `json:"title"`
	Detail    string         `json:"detail,omitempty"`
	IssueID   *string        `json:"issue_id,omitempty"`
	AgentID   *string        `json:"agent_id,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	CreatedAt string         `json:"created_at"`
}

type AutonomousDecisionResponse struct {
	ID             string          `json:"id"`
	SourceType     string          `json:"source_type"`
	SourceID       string          `json:"source_id"`
	SourceRevision string          `json:"source_revision"`
	PlannerName    string          `json:"planner_name"`
	PlannerModel   *string         `json:"planner_model"`
	Plan           json.RawMessage `json:"plan"`
	CreatedAt      string          `json:"created_at"`
}

type AutonomousProjectHealthResponse struct {
	Status          string `json:"status"`
	ActiveWorkflows int    `json:"active_workflows"`
	Blocked         int    `json:"blocked"`
	FailedActions   int64  `json:"failed_actions"`
	Waiting         int    `json:"waiting"`
	Resumable       int    `json:"resumable"`
}

type AutonomousDiagnosticResponse struct {
	Code         string         `json:"code"`
	Severity     string         `json:"severity"`
	Title        string         `json:"title"`
	Detail       string         `json:"detail"`
	NodeKey      *string        `json:"node_key,omitempty"`
	IssueID      *string        `json:"issue_id,omitempty"`
	IssueTitle   *string        `json:"issue_title,omitempty"`
	ActionID     *string        `json:"action_id,omitempty"`
	TaskID       *string        `json:"task_id,omitempty"`
	ResumeAction string         `json:"resume_action,omitempty"`
	CanResume    bool           `json:"can_resume"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	UpdatedAt    string         `json:"updated_at"`
}

type AutonomousBrainResponse struct {
	Enabled              bool    `json:"enabled"`
	RuntimeMode          string  `json:"runtime_mode"`
	RuntimeID            *string `json:"runtime_id"`
	Model                *string `json:"model"`
	ThinkingLevel        *string `json:"thinking_level"`
	ServiceTier          *string `json:"service_tier"`
	LearningMode         string  `json:"learning_mode"`
	ActiveMemories       int64   `json:"active_memories"`
	SupersededMemories   int64   `json:"superseded_memories"`
	PendingLearningJobs  int64   `json:"pending_learning_jobs"`
	DeferredLearningJobs int64   `json:"deferred_learning_jobs"`
}

type AutonomousProjectResponse struct {
	Partial            bool                                           `json:"partial"`
	MissingSections    []string                                       `json:"missing_sections"`
	Enabled            bool                                           `json:"enabled"`
	Control            AutonomousControlResponse                      `json:"control"`
	Health             AutonomousProjectHealthResponse                `json:"health"`
	Bootstrap          *AutonomousProjectBootstrapResponse            `json:"bootstrap"`
	Scoping            *AutonomousScopingResponse                     `json:"scoping,omitempty"`
	Draft              *AutonomousTeamDraftResponse                   `json:"draft"`
	Runtimes           []AutonomousRuntimeOptionResponse              `json:"runtimes"`
	Skills             []AutonomousSkillOptionResponse                `json:"skills"`
	Team               *AutonomousTeamResponse                        `json:"team"`
	Workflows          []AutonomousWorkflowResponse                   `json:"workflows"`
	Actions            []AutonomousActionResponse                     `json:"actions"`
	Activity           []AutonomousActivityResponse                   `json:"activity"`
	Decisions          []AutonomousDecisionResponse                   `json:"decisions"`
	Plan               *AutonomousProjectPlanResponse                 `json:"plan"`
	DeliverableReviews map[string]AutonomousDeliverableReviewResponse `json:"deliverable_reviews"`
	QualityGates       []AutonomousQualityGateResponse                `json:"quality_gates"`
	Deployments        []AutonomousProjectDeploymentResponse          `json:"deployments"`
	Escalations        []AutonomousEscalationResponse                 `json:"escalations"`
	Diagnostics        []AutonomousDiagnosticResponse                 `json:"diagnostics"`
	Budget             *AutonomousBudgetResponse                      `json:"budget"`
	Brain              *AutonomousBrainResponse                       `json:"brain"`
	Specification      *AutonomousProjectSpecificationResponse        `json:"specification"`
}

type AutonomousProjectSpecificationResponse struct {
	RevisionID      string                                     `json:"revision_id"`
	Revision        int64                                      `json:"revision"`
	Digest          string                                     `json:"digest"`
	SourceKind      string                                     `json:"source_kind"`
	Status          string                                     `json:"status"`
	IsProposal      bool                                       `json:"is_proposal"`
	ChangeRequestID *string                                    `json:"change_request_id"`
	Specification   json.RawMessage                            `json:"specification"`
	ApprovalHistory []AutonomousProjectApprovalHistoryResponse `json:"approval_history"`
}

type AutonomousProjectApprovalHistoryResponse struct {
	ID           string `json:"id"`
	Revision     *int64 `json:"revision"`
	Digest       string `json:"digest"`
	Decision     string `json:"decision"`
	ActorType    string `json:"actor_type"`
	ActorDisplay string `json:"actor_display"`
	Rationale    string `json:"rationale"`
	Origin       string `json:"origin"`
	ActedAt      string `json:"acted_at"`
}

func (h *Handler) loadAutonomousProjectSpecification(ctx context.Context, workspaceID, projectID pgtype.UUID) (*AutonomousProjectSpecificationResponse, error) {
	var result AutonomousProjectSpecificationResponse
	var proposalID, revisionID pgtype.UUID
	var revision int64
	var sourceKind, digest, status string
	var specification []byte
	var isProposal bool

	err := h.DB.QueryRow(ctx, `
		SELECT c.id,r.id,r.revision,r.source_kind,
		       jsonb_set(r.specification,'{goal}',to_jsonb(r.goal),true),
		       autonomous_project_specification_digest(r.id)
		FROM autonomous_project_change_request c
		JOIN autonomous_project_specification_revision r
		  ON r.id=c.proposed_specification_revision_id
		 AND r.workspace_id=c.workspace_id AND r.project_id=c.project_id
		WHERE c.workspace_id=$1 AND c.project_id=$2
		  AND c.source='project_director' AND c.request_type='requirement_change'
		  AND c.state='approval_required'
		  AND c.request_key='project-leader-specification:'||c.source_ref
		  AND c.proposal ? 'specification'
		  AND c.proposal->>'proposal_id'=c.source_ref
		  AND r.source_kind='change_request' AND r.source_ref=c.id::text
		ORDER BY c.updated_at DESC,c.created_at DESC,c.id DESC
		LIMIT 1
	`, workspaceID, projectID).Scan(&proposalID, &revisionID, &revision, &sourceKind, &specification, &digest)
	if err == nil {
		status = "awaiting_approval"
		isProposal = true
		proposalIDCopy := uuidToString(proposalID)
		result.ChangeRequestID = &proposalIDCopy
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	} else {
		err = h.DB.QueryRow(ctx, `
			SELECT r.id,r.revision,r.source_kind,
			       jsonb_set(r.specification,'{goal}',to_jsonb(r.goal),true),
			       autonomous_project_specification_digest(r.id)
			FROM autonomous_project_specification_head h
			JOIN autonomous_project_specification_revision r
			  ON r.id=h.specification_revision_id
			 AND r.workspace_id=h.workspace_id AND r.project_id=h.project_id
			WHERE h.workspace_id=$1 AND h.project_id=$2
		`, workspaceID, projectID).Scan(&revisionID, &revision, &sourceKind, &specification, &digest)
		if err == nil {
			status = "awaiting_approval"
			var decision pgtype.Text
			decisionErr := h.DB.QueryRow(ctx, `
				SELECT decision FROM autonomous_project_approval_event
				WHERE workspace_id=$1 AND project_id=$2 AND subject_type='specification_revision'
				  AND subject_id=$3 AND subject_digest=$4 AND origin='local'
				ORDER BY acted_at DESC,id DESC LIMIT 1
			`, workspaceID, projectID, uuidToString(revisionID), digest).Scan(&decision)
			if decisionErr == nil {
				status = decision.String
			} else if !errors.Is(decisionErr, pgx.ErrNoRows) {
				return nil, decisionErr
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		} else {
			// Keep the latest rejected proposal visible when it is the project's only specification.
			err = h.DB.QueryRow(ctx, `
				SELECT c.id,r.id,r.revision,r.source_kind,
				       jsonb_set(r.specification,'{goal}',to_jsonb(r.goal),true),
				       autonomous_project_specification_digest(r.id)
				FROM autonomous_project_change_request c
				JOIN autonomous_project_specification_revision r
				  ON r.id=c.proposed_specification_revision_id
				 AND r.workspace_id=c.workspace_id AND r.project_id=c.project_id
				WHERE c.workspace_id=$1 AND c.project_id=$2
				  AND c.source='project_director' AND c.request_type='requirement_change'
				  AND c.state='rejected'
				  AND c.request_key='project-leader-specification:'||c.source_ref
				  AND c.proposal ? 'specification'
				  AND c.proposal->>'proposal_id'=c.source_ref
				  AND r.source_kind='change_request' AND r.source_ref=c.id::text
				ORDER BY c.updated_at DESC,c.created_at DESC,c.id DESC
				LIMIT 1
			`, workspaceID, projectID).Scan(&proposalID, &revisionID, &revision, &sourceKind, &specification, &digest)
			if err == nil {
				status = "rejected"
				isProposal = true
				proposalIDCopy := uuidToString(proposalID)
				result.ChangeRequestID = &proposalIDCopy
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			} else {
				return nil, nil
			}
		}
	}

	result.RevisionID = uuidToString(revisionID)
	result.Revision = revision
	result.Digest = digest
	result.SourceKind = sourceKind
	result.Status = status
	result.IsProposal = isProposal
	result.Specification = append(json.RawMessage(nil), specification...)
	result.ApprovalHistory = []AutonomousProjectApprovalHistoryResponse{}
	rows, err := h.DB.Query(ctx, `
		SELECT id,subject_revision,subject_digest,decision,actor_type,actor_display,rationale,origin,acted_at
		FROM autonomous_project_approval_event
		WHERE workspace_id=$1 AND project_id=$2 AND subject_type='specification_revision'
		ORDER BY acted_at DESC,id DESC LIMIT 50
	`, workspaceID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item AutonomousProjectApprovalHistoryResponse
		var id pgtype.UUID
		var revision pgtype.Int8
		var actedAt time.Time
		if err := rows.Scan(&id, &revision, &item.Digest, &item.Decision, &item.ActorType, &item.ActorDisplay, &item.Rationale, &item.Origin, &actedAt); err != nil {
			return nil, err
		}
		item.ID = uuidToString(id)
		if revision.Valid {
			revisionValue := revision.Int64
			item.Revision = &revisionValue
		}
		item.ActedAt = actedAt.UTC().Format(time.RFC3339Nano)
		result.ApprovalHistory = append(result.ApprovalHistory, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &result, nil
}

type AutonomousProjectDeploymentResponse struct {
	ID             string  `json:"id"`
	Environment    string  `json:"environment"`
	Status         string  `json:"status"`
	CommitSHA      *string `json:"commit_sha"`
	ManifestDigest *string `json:"manifest_digest"`
	UpdatedAt      string  `json:"updated_at"`
}

func markAutonomousSnapshotPartial(resp *AutonomousProjectResponse, section string) {
	if resp == nil {
		return
	}
	resp.Partial = true
	for _, missing := range resp.MissingSections {
		if missing == section {
			return
		}
	}
	resp.MissingSections = append(resp.MissingSections, section)
}

type AutonomousProjectPlanNodeResponse struct {
	ID                   string          `json:"id"`
	Key                  string          `json:"key"`
	IsEpic               bool            `json:"is_epic"`
	ParentEpicKey        *string         `json:"parent_epic_key"`
	Kind                 string          `json:"kind"`
	Title                string          `json:"title"`
	Description          string          `json:"description"`
	Status               string          `json:"status"`
	Priority             int             `json:"priority"`
	Risk                 string          `json:"risk"`
	RequiredRoleFamily   *string         `json:"required_role_family"`
	RequiredCapabilities json.RawMessage `json:"required_capabilities"`
	AssignedRole         *string         `json:"assigned_role"`
	AssignedAgentID      *string         `json:"assigned_agent_id"`
	MaterializedIssueID  *string         `json:"materialized_issue_id"`
	Attempt              int             `json:"attempt"`
	MaxAttempts          int             `json:"max_attempts"`
	BlockedCategory      *string         `json:"blocked_category"`
	BlockedReason        *string         `json:"blocked_reason"`
	IssueStatus          *string         `json:"issue_status"`
	WorkflowState        *string         `json:"workflow_state"`
	AcceptanceCriteria   json.RawMessage `json:"acceptance_criteria"`
	RequirementIDs       json.RawMessage `json:"requirement_ids"`
	EvidenceBundle       json.RawMessage `json:"evidence_bundle,omitempty"`
	EvidenceDigest       *string         `json:"evidence_digest,omitempty"`
	HumanReviewRequired  bool            `json:"human_review_required"`
	UpdatedAt            string          `json:"updated_at"`
}

type AutonomousProjectPlanEdgeResponse struct {
	From string `json:"from"`
	To   string `json:"to"`
	Type string `json:"type"`
}

type AutonomousDeliverableReviewResponse struct {
	Status              string          `json:"status"`
	EvidenceDigest      string          `json:"evidence_digest"`
	RequiresHumanReview bool            `json:"requires_human_review"`
	Risk                string          `json:"risk"`
	DiffFiles           int             `json:"diff_files"`
	DiffLines           int             `json:"diff_lines"`
	Evidence            json.RawMessage `json:"evidence"`
}

type AutonomousProjectPlanResponse struct {
	ID            string                              `json:"id"`
	Revision      int64                               `json:"revision"`
	Goal          string                              `json:"goal"`
	Status        string                              `json:"status"`
	PlannerName   string                              `json:"planner_name"`
	PlannerModel  *string                             `json:"planner_model"`
	Specification json.RawMessage                     `json:"specification"`
	Policy        json.RawMessage                     `json:"policy"`
	PlanDigest    string                              `json:"plan_digest"`
	ApprovedAt    *string                             `json:"approved_at"`
	ApprovedBy    *string                             `json:"approved_by"`
	Nodes         []AutonomousProjectPlanNodeResponse `json:"nodes"`
	Edges         []AutonomousProjectPlanEdgeResponse `json:"edges"`
	UpdatedAt     string                              `json:"updated_at"`
}

type AutonomousQualityGateResponse struct {
	ID        string          `json:"id"`
	NodeID    string          `json:"node_id"`
	GateType  string          `json:"gate_type"`
	Status    string          `json:"status"`
	Required  bool            `json:"required"`
	Evidence  json.RawMessage `json:"evidence"`
	LastError *string         `json:"last_error"`
	UpdatedAt string          `json:"updated_at"`
}

type AutonomousEscalationResponse struct {
	ID         string          `json:"id"`
	NodeID     *string         `json:"node_id"`
	Category   string          `json:"category"`
	Status     string          `json:"status"`
	Severity   string          `json:"severity"`
	Summary    string          `json:"summary"`
	Context    json.RawMessage `json:"context"`
	Resolution json.RawMessage `json:"resolution,omitempty"`
	OpenedAt   string          `json:"opened_at"`
	ResolvedAt *string         `json:"resolved_at"`
}

type AutonomousBudgetResponse struct {
	TokenLimit          *int64 `json:"token_limit"`
	RuntimeSecondsLimit *int64 `json:"runtime_seconds_limit"`
	CostMicrounitsLimit *int64 `json:"cost_microunits_limit"`
	MaxParallelNodes    int    `json:"max_parallel_nodes"`
	MaxTotalAttempts    int    `json:"max_total_attempts"`
	TokensUsed          int64  `json:"tokens_used"`
	RuntimeSecondsUsed  int64  `json:"runtime_seconds_used"`
	CostMicrounitsUsed  int64  `json:"cost_microunits_used"`
	TotalAttempts       int    `json:"total_attempts"`
}

type autonomousActivitySortable struct {
	At   time.Time
	Item AutonomousActivityResponse
}

func nullableTimestampString(ts pgtype.Timestamptz) *string {
	if !ts.Valid {
		return nil
	}
	value := ts.Time.UTC().Format(time.RFC3339Nano)
	return &value
}

func nullableTextString(value pgtype.Text) *string {
	if !value.Valid {
		return nil
	}
	out := value.String
	return &out
}

func nullableUUIDString(value pgtype.UUID) *string {
	if !value.Valid {
		return nil
	}
	out := uuidToString(value)
	return &out
}

func (h *Handler) GetProjectAutonomousControlCenter(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	project, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{
		ID: projectID, WorkspaceID: workspaceID,
	})
	if err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}

	resp := AutonomousProjectResponse{
		Runtimes:           []AutonomousRuntimeOptionResponse{},
		Skills:             []AutonomousSkillOptionResponse{},
		Workflows:          []AutonomousWorkflowResponse{},
		Actions:            []AutonomousActionResponse{},
		Activity:           []AutonomousActivityResponse{},
		Decisions:          []AutonomousDecisionResponse{},
		DeliverableReviews: map[string]AutonomousDeliverableReviewResponse{},
		QualityGates:       []AutonomousQualityGateResponse{},
		Deployments:        []AutonomousProjectDeploymentResponse{},
		MissingSections:    []string{},
		Escalations:        []AutonomousEscalationResponse{},
		Diagnostics:        []AutonomousDiagnosticResponse{},
		Health:             AutonomousProjectHealthResponse{Status: "idle"},
	}

	var pausedAt, cancelledAt, replanRequestedAt, replanCompletedAt pgtype.Timestamptz
	var lastError pgtype.Text
	err = h.DB.QueryRow(r.Context(), `
		SELECT paused, paused_at, cancelled_at, replan_requested_at, replan_completed_at, last_error
		FROM autonomous_project_control
		WHERE workspace_id = $1 AND project_id = $2
	`, workspaceID, projectID).Scan(
		&resp.Control.Paused, &pausedAt, &cancelledAt, &replanRequestedAt, &replanCompletedAt, &lastError,
	)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous project control")
		return
	}
	resp.Control.PausedAt = nullableTimestampString(pausedAt)
	resp.Control.CancelledAt = nullableTimestampString(cancelledAt)
	resp.Control.ReplanRequestedAt = nullableTimestampString(replanRequestedAt)
	resp.Control.ReplanCompletedAt = nullableTimestampString(replanCompletedAt)
	resp.Control.LastError = nullableTextString(lastError)

	brain := AutonomousBrainResponse{
		Enabled:      true,
		RuntimeMode:  "inherit_mika",
		LearningMode: "adaptive",
	}
	var brainRuntimeID pgtype.UUID
	var brainModel, brainThinking, brainTier pgtype.Text
	brainErr := h.DB.QueryRow(r.Context(), `
		SELECT enabled, runtime_mode, runtime_id, model, thinking_level, service_tier, learning_mode
		FROM autonomous_project_brain_config
		WHERE workspace_id = $1 AND project_id = $2
	`, workspaceID, projectID).Scan(
		&brain.Enabled, &brain.RuntimeMode, &brainRuntimeID,
		&brainModel, &brainThinking, &brainTier, &brain.LearningMode,
	)
	if brainErr != nil && !errors.Is(brainErr, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load project brain configuration")
		return
	}
	brain.RuntimeID = nullableUUIDString(brainRuntimeID)
	brain.Model = nullableTextString(brainModel)
	brain.ThinkingLevel = nullableTextString(brainThinking)
	brain.ServiceTier = nullableTextString(brainTier)
	if err := h.DB.QueryRow(r.Context(), `
		SELECT
			COUNT(*) FILTER (WHERE status='active' AND superseded_by IS NULL),
			COUNT(*) FILTER (WHERE status='superseded' OR superseded_by IS NOT NULL)
		FROM autonomous_project_brain_entry
		WHERE workspace_id=$1 AND project_id=$2
	`, workspaceID, projectID).Scan(&brain.ActiveMemories, &brain.SupersededMemories); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project brain memory statistics")
		return
	}
	if err := h.DB.QueryRow(r.Context(), `
		SELECT
			COUNT(*) FILTER (WHERE status IN ('pending','running')),
			COUNT(*) FILTER (WHERE status='deferred')
		FROM autonomous_project_brain_learning_job
		WHERE workspace_id=$1 AND project_id=$2
	`, workspaceID, projectID).Scan(&brain.PendingLearningJobs, &brain.DeferredLearningJobs); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project brain learning statistics")
		return
	}
	resp.Brain = &brain

	var bootstrap AutonomousProjectBootstrapResponse
	var bootstrapKnowledge, bootstrapPolicy, bootstrapBudget []byte
	var bootstrapUpdatedAt time.Time
	bootstrapErr := h.DB.QueryRow(r.Context(), `
		SELECT autonomy_mode, autonomy_level, brief, knowledge, policy, budget, status, updated_at
		FROM autonomous_project_bootstrap
		WHERE workspace_id = $1 AND project_id = $2
	`, workspaceID, projectID).Scan(
		&bootstrap.AutonomyMode,
		&bootstrap.AutonomyLevel,
		&bootstrap.Brief,
		&bootstrapKnowledge,
		&bootstrapPolicy,
		&bootstrapBudget,
		&bootstrap.Status,
		&bootstrapUpdatedAt,
	)
	if bootstrapErr == nil {
		bootstrap.Knowledge = append(json.RawMessage(nil), bootstrapKnowledge...)
		bootstrap.Policy = append(json.RawMessage(nil), bootstrapPolicy...)
		bootstrap.Budget = append(json.RawMessage(nil), bootstrapBudget...)
		bootstrap.UpdatedAt = bootstrapUpdatedAt.UTC().Format(time.RFC3339Nano)
		resp.Bootstrap = &bootstrap
		if bootstrap.AutonomyMode == "autonomous" {
			resp.Enabled = true
		}
	} else if !errors.Is(bootstrapErr, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous project bootstrap")
		return
	}

	var scopingSpecJSON []byte
	var scopingTurns int
	var scopingStatus string
	var pendingTaskID pgtype.UUID
	scopingErr := h.DB.QueryRow(r.Context(), `
		SELECT draft_spec, turn_count, status, pending_task_id
		FROM autonomous_project_scoping_state
		WHERE workspace_id = $1 AND project_id = $2
	`, workspaceID, projectID).Scan(&scopingSpecJSON, &scopingTurns, &scopingStatus, &pendingTaskID)
	if scopingErr == nil {
		var specification projectorchestration.ProjectSpecification
		if err := json.Unmarshal(scopingSpecJSON, &specification); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode autonomous project scoping state")
			return
		}
		assessment := projectorchestration.AssessScoping(specification)
		if scopingStatus == "ready_for_approval" && !assessment.Ready {
			scopingStatus = "needs_input"
		}
		resp.Scoping = &AutonomousScopingResponse{
			Status: scopingStatus, ReadinessScore: assessment.ReadinessScore,
			MissingDimensions: assessment.MissingDimensions, TurnCount: scopingTurns,
			Questions: assessment.Questions, Specification: &specification,
			PendingTaskID: uuidToString(pendingTaskID),
		}
	} else if errors.Is(scopingErr, pgx.ErrNoRows) {
		assessment := projectorchestration.AssessScoping(projectorchestration.ProjectSpecification{})
		resp.Scoping = &AutonomousScopingResponse{
			Status: "needs_input", ReadinessScore: assessment.ReadinessScore,
			MissingDimensions: assessment.MissingDimensions, TurnCount: 0, Questions: assessment.Questions,
		}
	} else {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous project scoping state")
		return
	}

	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	userUUID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}

	var mikaRuntimeID pgtype.UUID
	mika, mikaErr := h.Queries.GetAgentBySystemKey(r.Context(), db.GetAgentBySystemKeyParams{
		WorkspaceID: workspaceID,
		SystemKey:   pgtype.Text{String: service.MikaSystemKey, Valid: true},
	})
	if mikaErr == nil && mika.RuntimeID.Valid {
		mikaRuntimeID = mika.RuntimeID
	}

	runtimeRows, runtimeErr := h.DB.Query(r.Context(), `
		SELECT id, COALESCE(NULLIF(custom_name, ''), name), provider, runtime_mode, status
		FROM agent_runtime
		WHERE workspace_id = $1
		  AND (owner_id = $2 OR visibility = 'public' OR id = $3)
		ORDER BY CASE WHEN id = $3 THEN 0 ELSE 1 END,
		         CASE WHEN status = 'online' THEN 0 ELSE 1 END,
		         provider, name
	`, workspaceID, userUUID, mikaRuntimeID)
	if runtimeErr != nil {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous runtime options")
		return
	}
	for runtimeRows.Next() {
		var runtime AutonomousRuntimeOptionResponse
		var runtimeID pgtype.UUID
		if err := runtimeRows.Scan(&runtimeID, &runtime.Name, &runtime.Provider, &runtime.RuntimeMode, &runtime.Status); err != nil {
			runtimeRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to decode autonomous runtime option")
			return
		}
		runtime.ID = uuidToString(runtimeID)
		resp.Runtimes = append(resp.Runtimes, runtime)
	}
	if err := runtimeRows.Err(); err != nil {
		runtimeRows.Close()
		writeError(w, http.StatusInternalServerError, "failed to load autonomous runtime options")
		return
	}
	runtimeRows.Close()

	skillRows, skillErr := h.DB.Query(r.Context(), `
		SELECT id, name, description
		FROM skill
		WHERE workspace_id = $1
		ORDER BY name ASC
	`, workspaceID)
	if skillErr != nil {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous skill options")
		return
	}
	for skillRows.Next() {
		var skill AutonomousSkillOptionResponse
		var skillID pgtype.UUID
		if err := skillRows.Scan(&skillID, &skill.Name, &skill.Description); err != nil {
			skillRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to decode autonomous skill option")
			return
		}
		skill.ID = uuidToString(skillID)
		resp.Skills = append(resp.Skills, skill)
	}
	if err := skillRows.Err(); err != nil {
		skillRows.Close()
		writeError(w, http.StatusInternalServerError, "failed to load autonomous skill options")
		return
	}
	skillRows.Close()

	var draftPlan []byte
	var draftPlannerName, draftStatus string
	var draftPlannerModel pgtype.Text
	var draftCreatedAt, draftUpdatedAt time.Time
	var draftConfirmedAt pgtype.Timestamptz
	var continuationTaskID pgtype.UUID
	var continuationStartedAt pgtype.Timestamptz
	var continuationCompletedAt pgtype.Timestamptz
	draftErr := h.DB.QueryRow(r.Context(), `
		SELECT plan, planner_name, planner_model, status, created_at, updated_at,
		       confirmed_at, continuation_task_id, continuation_started_at, continuation_completed_at
		FROM autonomous_project_team_draft
		WHERE workspace_id = $1 AND project_id = $2
	`, workspaceID, projectID).Scan(
		&draftPlan,
		&draftPlannerName,
		&draftPlannerModel,
		&draftStatus,
		&draftCreatedAt,
		&draftUpdatedAt,
		&draftConfirmedAt,
		&continuationTaskID,
		&continuationStartedAt,
		&continuationCompletedAt,
	)
	if draftErr != nil && !errors.Is(draftErr, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous team draft")
		return
	}
	if draftErr == nil && (draftStatus == "awaiting_configuration" || draftStatus == "provisioning" || draftStatus == "applied") {
		var selectionDigest string
		if err := h.DB.QueryRow(r.Context(), `SELECT autonomous_project_team_selection_digest($1)`, projectID).Scan(&selectionDigest); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to calculate autonomous team selection digest")
			return
		}
		defaultSkillIDs := make([]string, 0, len(resp.Skills))
		for _, skill := range resp.Skills {
			defaultSkillIDs = append(defaultSkillIDs, skill.ID)
		}
		resp.Enabled = true
		resp.Draft = &AutonomousTeamDraftResponse{
			Status:                  draftStatus,
			PlannerName:             draftPlannerName,
			PlannerModel:            nullableTextString(draftPlannerModel),
			Plan:                    append(json.RawMessage(nil), draftPlan...),
			SelectionDigest:         selectionDigest,
			DefaultRuntimeID:        nullableUUIDString(mikaRuntimeID),
			DefaultSkillIDs:         defaultSkillIDs,
			CreatedAt:               draftCreatedAt.UTC().Format(time.RFC3339Nano),
			UpdatedAt:               draftUpdatedAt.UTC().Format(time.RFC3339Nano),
			ContinuationStartedAt:   nullableTimestampString(continuationStartedAt),
			ContinuationCompletedAt: nullableTimestampString(continuationCompletedAt),
		}
	}

	var teamID, squadID pgtype.UUID
	var team AutonomousTeamResponse
	var plannerModel pgtype.Text
	var lastPlannedAt pgtype.Timestamptz
	var teamCreatedAt, teamUpdatedAt time.Time
	err = h.DB.QueryRow(r.Context(), `
		SELECT id, squad_id, intent, status, planner_name, planner_model,
		       plan_revision, last_planned_at, created_at, updated_at
		FROM autonomous_project_team
		WHERE workspace_id = $1 AND project_id = $2 AND status = 'active'
	`, workspaceID, projectID).Scan(
		&teamID, &squadID, &team.Intent, &team.Status, &team.PlannerName, &plannerModel,
		&team.PlanRevision, &lastPlannedAt, &teamCreatedAt, &teamUpdatedAt,
	)
	if err == nil {
		resp.Enabled = true
		team.ID = uuidToString(teamID)
		team.SquadID = uuidToString(squadID)
		var leaderID pgtype.UUID
		if err := h.DB.QueryRow(r.Context(), `
			SELECT s.leader_id, a.name
			FROM squad s
			JOIN agent a ON a.id = s.leader_id
			WHERE s.id = $1 AND s.workspace_id = $2
		`, squadID, workspaceID).Scan(&leaderID, &team.LeaderName); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load autonomous project team leader")
			return
		}
		team.LeaderAgentID = uuidToString(leaderID)
		team.PlannerModel = nullableTextString(plannerModel)
		team.LastPlannedAt = nullableTimestampString(lastPlannedAt)
		team.UpdatedAt = teamUpdatedAt.UTC().Format(time.RFC3339Nano)
		team.Members = []AutonomousTeamMemberResponse{}

		rows, queryErr := h.DB.Query(r.Context(), `
			SELECT
				m.role, m.role_family, m.agent_id, a.name,
				m.capabilities, m.responsibilities, m.authority_boundary, m.reason, m.active, m.created_at,
				active_task.id, active_issue.title, active_task.status
			FROM autonomous_project_team_member m
			JOIN agent a ON a.id = m.agent_id
			LEFT JOIN LATERAL (
				SELECT t.id, t.issue_id, t.status
				FROM agent_task_queue t
				JOIN issue ti ON ti.id = t.issue_id
				WHERE t.agent_id = m.agent_id
				  AND ti.project_id = $2
				  AND t.status IN ('queued','dispatched','running','waiting_local_directory','deferred')
				ORDER BY t.created_at DESC
				LIMIT 1
			) active_task ON TRUE
			LEFT JOIN issue active_issue ON active_issue.id = active_task.issue_id
			WHERE m.team_id = $1
			ORDER BY m.active DESC, m.created_at ASC, m.role ASC
		`, teamID, projectID)
		if queryErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to load autonomous project team")
			return
		}
		for rows.Next() {
			var member AutonomousTeamMemberResponse
			var agentID, taskID pgtype.UUID
			var taskTitle, taskStatus pgtype.Text
			var capabilities, responsibilities, authorityBoundary []byte
			var createdAt time.Time
			if scanErr := rows.Scan(
				&member.Role, &member.Family, &agentID, &member.AgentName,
				&capabilities, &responsibilities, &authorityBoundary, &member.Reason, &member.Active, &createdAt,
				&taskID, &taskTitle, &taskStatus,
			); scanErr != nil {
				rows.Close()
				writeError(w, http.StatusInternalServerError, "failed to decode autonomous team member")
				return
			}
			member.AgentID = uuidToString(agentID)
			member.Capabilities = append(json.RawMessage(nil), capabilities...)
			member.Responsibilities = append(json.RawMessage(nil), responsibilities...)
			member.AuthorityBoundary = append(json.RawMessage(nil), authorityBoundary...)
			member.CurrentTaskID = nullableUUIDString(taskID)
			member.CurrentTaskTitle = nullableTextString(taskTitle)
			member.CurrentTaskStatus = nullableTextString(taskStatus)
			member.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
			team.Members = append(team.Members, member)
		}
		rows.Close()
		resp.Team = &team
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous project team")
		return
	}

	// Project OS projection: durable plan/DAG, evidence, escalations and budget.
	var projectPlanID pgtype.UUID
	var projectPlan AutonomousProjectPlanResponse
	var projectPlanModel pgtype.Text
	var specJSON, policyJSON []byte
	var planDigest string
	var planApprovedAt pgtype.Timestamptz
	var planApprovedBy pgtype.Text
	var projectPlanUpdatedAt time.Time
	planErr := h.DB.QueryRow(r.Context(), `
		SELECT id, revision, goal, status, planner_name, planner_model,
		       specification, policy, plan_digest, approved_at, approved_by, updated_at
		FROM autonomous_project_plan
		WHERE workspace_id = $1 AND project_id = $2
		ORDER BY revision DESC
		LIMIT 1
	`, workspaceID, projectID).Scan(
		&projectPlanID, &projectPlan.Revision, &projectPlan.Goal, &projectPlan.Status,
		&projectPlan.PlannerName, &projectPlanModel, &specJSON, &policyJSON, &planDigest,
		&planApprovedAt, &planApprovedBy, &projectPlanUpdatedAt,
	)
	if planErr == nil {
		resp.Enabled = true
		projectPlan.ID = uuidToString(projectPlanID)
		projectPlan.PlannerModel = nullableTextString(projectPlanModel)
		projectPlan.Specification = append(json.RawMessage(nil), specJSON...)
		projectPlan.Policy = append(json.RawMessage(nil), policyJSON...)
		projectPlan.PlanDigest = planDigest
		projectPlan.ApprovedAt = nullableTimestampString(planApprovedAt)
		projectPlan.ApprovedBy = nullableTextString(planApprovedBy)
		projectPlan.UpdatedAt = projectPlanUpdatedAt.UTC().Format(time.RFC3339Nano)
		projectPlan.Nodes = []AutonomousProjectPlanNodeResponse{}
		projectPlan.Edges = []AutonomousProjectPlanEdgeResponse{}

		nodeRows, queryErr := h.DB.Query(r.Context(), `
			SELECT n.id, n.node_key, n.is_epic, n.parent_epic_key, n.kind, n.title, n.description, n.status, n.priority, n.risk_level,
			       n.required_role_family, n.assigned_role, n.assigned_agent_id,
			       n.materialized_issue_id, n.attempt, n.max_attempts,
			       n.blocked_category, n.blocked_reason, i.status, wr.state,
			       n.acceptance_criteria, n.requirement_ids, n.required_capabilities,
			       n.evidence_bundle, n.evidence_digest, n.human_review_required, n.updated_at
			FROM autonomous_project_plan_node n
			LEFT JOIN issue i ON i.id = n.materialized_issue_id
			LEFT JOIN autonomous_workflow_run wr
			  ON wr.issue_id = n.materialized_issue_id
			 AND wr.workspace_id = n.workspace_id
			 AND wr.project_id = n.project_id
			 AND wr.workflow_name = 'software-development'
			WHERE n.plan_id = $1
			ORDER BY n.priority DESC, n.created_at ASC
		`, projectPlanID)
		if queryErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to load autonomous project plan nodes")
			return
		}
		for nodeRows.Next() {
			var node AutonomousProjectPlanNodeResponse
			var nodeID, agentID, issueID pgtype.UUID
			var parentEpicKey, family, assignedRole, blockedCategory, blockedReason, issueStatus, workflowState pgtype.Text
			var criteria, requirementIDs, requiredCapabilities, evidenceBundleJSON []byte
			var evidenceDigest pgtype.Text
			var updatedAt time.Time
			if err := nodeRows.Scan(
				&nodeID, &node.Key, &node.IsEpic, &parentEpicKey, &node.Kind, &node.Title, &node.Description, &node.Status, &node.Priority, &node.Risk,
				&family, &assignedRole, &agentID, &issueID, &node.Attempt, &node.MaxAttempts,
				&blockedCategory, &blockedReason, &issueStatus, &workflowState,
				&criteria, &requirementIDs, &requiredCapabilities, &evidenceBundleJSON,
				&evidenceDigest, &node.HumanReviewRequired, &updatedAt,
			); err != nil {
				nodeRows.Close()
				writeError(w, http.StatusInternalServerError, "failed to decode autonomous project plan node")
				return
			}
			node.ID = uuidToString(nodeID)
			node.ParentEpicKey = nullableTextString(parentEpicKey)
			node.RequiredRoleFamily = nullableTextString(family)
			node.AssignedRole = nullableTextString(assignedRole)
			node.AssignedAgentID = nullableUUIDString(agentID)
			node.MaterializedIssueID = nullableUUIDString(issueID)
			node.BlockedCategory = nullableTextString(blockedCategory)
			node.BlockedReason = nullableTextString(blockedReason)
			node.IssueStatus = nullableTextString(issueStatus)
			node.WorkflowState = nullableTextString(workflowState)
			node.AcceptanceCriteria = append(json.RawMessage(nil), criteria...)
			node.RequirementIDs = append(json.RawMessage(nil), requirementIDs...)
			node.RequiredCapabilities = append(json.RawMessage(nil), requiredCapabilities...)
			if len(evidenceBundleJSON) > 0 && string(evidenceBundleJSON) != "{}" {
				node.EvidenceBundle = append(json.RawMessage(nil), evidenceBundleJSON...)
				node.EvidenceDigest = nullableTextString(evidenceDigest)
				var bundle projectorchestration.TaskEvidenceBundle
				if err := json.Unmarshal(evidenceBundleJSON, &bundle); err != nil {
					nodeRows.Close()
					writeError(w, http.StatusInternalServerError, "failed to decode autonomous task evidence")
					return
				}
				resp.DeliverableReviews[node.ID] = AutonomousDeliverableReviewResponse{
					Status: node.Status, EvidenceDigest: evidenceDigest.String, RequiresHumanReview: node.HumanReviewRequired,
					Risk: node.Risk, DiffFiles: len(bundle.DeveloperHandoff.ChangedFiles),
					DiffLines: bundle.DeveloperHandoff.DiffLines, Evidence: append(json.RawMessage(nil), evidenceBundleJSON...),
				}
			}
			node.UpdatedAt = updatedAt.UTC().Format(time.RFC3339Nano)
			projectPlan.Nodes = append(projectPlan.Nodes, node)
		}
		nodeRows.Close()

		edgeRows, queryErr := h.DB.Query(r.Context(), `
			SELECT from_node_key, to_node_key, dependency_type
			FROM autonomous_project_plan_edge
			WHERE plan_id = $1
			ORDER BY created_at ASC
		`, projectPlanID)
		if queryErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to load autonomous project plan edges")
			return
		}
		for edgeRows.Next() {
			var edge AutonomousProjectPlanEdgeResponse
			if edgeRows.Scan(&edge.From, &edge.To, &edge.Type) == nil {
				projectPlan.Edges = append(projectPlan.Edges, edge)
			}
		}
		edgeRows.Close()
		resp.Plan = &projectPlan
	} else if !errors.Is(planErr, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous project plan")
		return
	}
	resp.Specification, err = h.loadAutonomousProjectSpecification(r.Context(), workspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous project specification approval state")
		return
	}

	gateRows, gateErr := h.DB.Query(r.Context(), `
		SELECT g.id, g.node_id, g.gate_type, g.status, g.required,
		       g.evidence, g.last_error, g.updated_at
		FROM autonomous_project_quality_gate_run g
		WHERE g.workspace_id = $1 AND g.project_id = $2
		ORDER BY g.updated_at DESC
		LIMIT 100
	`, workspaceID, projectID)
	if gateErr != nil {
		markAutonomousSnapshotPartial(&resp, "quality_gates")
	} else {
		for gateRows.Next() {
			var gate AutonomousQualityGateResponse
			var id, nodeID pgtype.UUID
			var lastError pgtype.Text
			var evidence []byte
			var updatedAt time.Time
			if scanErr := gateRows.Scan(&id, &nodeID, &gate.GateType, &gate.Status, &gate.Required,
				&evidence, &lastError, &updatedAt); scanErr != nil {
				markAutonomousSnapshotPartial(&resp, "quality_gates")
				continue
			}
			gate.ID = uuidToString(id)
			gate.NodeID = uuidToString(nodeID)
			gate.Evidence = append(json.RawMessage(nil), evidence...)
			gate.LastError = nullableTextString(lastError)
			gate.UpdatedAt = updatedAt.UTC().Format(time.RFC3339Nano)
			resp.QualityGates = append(resp.QualityGates, gate)
		}
		if rowsErr := gateRows.Err(); rowsErr != nil {
			markAutonomousSnapshotPartial(&resp, "quality_gates")
		}
		gateRows.Close()
	}

	deploymentRows, deploymentErr := h.DB.Query(r.Context(), `
		SELECT d.id, d.environment, d.status, rm.commit_sha,
		       d.release_manifest_digest,
		       COALESCE(d.completed_at, d.started_at, d.created_at)
		FROM autonomous_project_deployment d
		LEFT JOIN autonomous_project_release_manifest rm
		  ON rm.manifest_id = d.release_manifest_id
		 AND rm.manifest_digest = d.release_manifest_digest
		 AND rm.workspace_id = d.workspace_id
		 AND rm.project_id = d.project_id
		WHERE d.workspace_id = $1 AND d.project_id = $2
		ORDER BY COALESCE(d.completed_at, d.started_at, d.created_at) DESC
		LIMIT 20
	`, workspaceID, projectID)
	if deploymentErr != nil {
		markAutonomousSnapshotPartial(&resp, "deployments")
	} else {
		for deploymentRows.Next() {
			var item AutonomousProjectDeploymentResponse
			var id pgtype.UUID
			var commitSHA, manifestDigest pgtype.Text
			var updatedAt time.Time
			if scanErr := deploymentRows.Scan(
				&id, &item.Environment, &item.Status, &commitSHA, &manifestDigest, &updatedAt,
			); scanErr != nil {
				markAutonomousSnapshotPartial(&resp, "deployments")
				continue
			}
			item.ID = uuidToString(id)
			item.CommitSHA = nullableTextString(commitSHA)
			item.ManifestDigest = nullableTextString(manifestDigest)
			item.UpdatedAt = updatedAt.UTC().Format(time.RFC3339Nano)
			resp.Deployments = append(resp.Deployments, item)
		}
		if rowsErr := deploymentRows.Err(); rowsErr != nil {
			markAutonomousSnapshotPartial(&resp, "deployments")
		}
		deploymentRows.Close()
	}

	escalationRows, escalationErr := h.DB.Query(r.Context(), `
		SELECT id, node_id, category, status, severity, summary, context,
		       resolution, opened_at, resolved_at
		FROM autonomous_project_escalation
		WHERE workspace_id = $1 AND project_id = $2
		ORDER BY CASE WHEN status IN ('open','acknowledged') THEN 0 ELSE 1 END,
		         opened_at DESC
		LIMIT 100
	`, workspaceID, projectID)
	if escalationErr != nil {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous escalations")
		return
	}
	for escalationRows.Next() {
		var item AutonomousEscalationResponse
		var id, nodeID pgtype.UUID
		var contextJSON, resolutionJSON []byte
		var openedAt time.Time
		var resolvedAt pgtype.Timestamptz
		if escalationRows.Scan(&id, &nodeID, &item.Category, &item.Status, &item.Severity,
			&item.Summary, &contextJSON, &resolutionJSON, &openedAt, &resolvedAt) == nil {
			item.ID = uuidToString(id)
			item.NodeID = nullableUUIDString(nodeID)
			item.Context = append(json.RawMessage(nil), contextJSON...)
			if len(resolutionJSON) > 0 {
				item.Resolution = append(json.RawMessage(nil), resolutionJSON...)
			}
			item.OpenedAt = openedAt.UTC().Format(time.RFC3339Nano)
			item.ResolvedAt = nullableTimestampString(resolvedAt)
			resp.Escalations = append(resp.Escalations, item)
		}
	}
	escalationRows.Close()

	var tokenLimit, runtimeLimit, costLimit pgtype.Int8
	var budget AutonomousBudgetResponse
	budgetErr := h.DB.QueryRow(r.Context(), `
		SELECT token_limit, runtime_seconds_limit, cost_microunits_limit,
		       max_parallel_nodes, max_total_attempts, tokens_used,
		       runtime_seconds_used, cost_microunits_used, total_attempts
		FROM autonomous_project_budget
		WHERE workspace_id = $1 AND project_id = $2
	`, workspaceID, projectID).Scan(
		&tokenLimit, &runtimeLimit, &costLimit, &budget.MaxParallelNodes,
		&budget.MaxTotalAttempts, &budget.TokensUsed, &budget.RuntimeSecondsUsed,
		&budget.CostMicrounitsUsed, &budget.TotalAttempts,
	)
	if budgetErr == nil {
		if tokenLimit.Valid {
			v := tokenLimit.Int64
			budget.TokenLimit = &v
		}
		if runtimeLimit.Valid {
			v := runtimeLimit.Int64
			budget.RuntimeSecondsLimit = &v
		}
		if costLimit.Valid {
			v := costLimit.Int64
			budget.CostMicrounitsLimit = &v
		}
		resp.Budget = &budget
	} else if !errors.Is(budgetErr, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous project budget")
		return
	}

	rows, err := h.DB.Query(r.Context(), `
		SELECT
			wr.id, wr.issue_id, i.title, wr.state, wr.revision, wr.review_cycles,
			wr.owner_agent_id, owner.name, wr.reviewer_agent_id, reviewer.name,
			COALESCE(actions.pending_count, 0),
			COALESCE(actions.failed_count, 0),
			wr.updated_at
		FROM autonomous_workflow_run wr
		JOIN issue i ON i.id = wr.issue_id
		LEFT JOIN agent owner ON owner.id = wr.owner_agent_id
		LEFT JOIN agent reviewer ON reviewer.id = wr.reviewer_agent_id
		LEFT JOIN LATERAL (
			SELECT
				COUNT(*) FILTER (WHERE status IN ('pending','running')) AS pending_count,
				COUNT(*) FILTER (WHERE status = 'failed') AS failed_count
			FROM autonomous_workflow_action a
			WHERE a.run_id = wr.id
		) actions ON TRUE
		WHERE wr.workspace_id = $1 AND wr.project_id = $2
		ORDER BY wr.updated_at DESC
		LIMIT 200
	`, workspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous workflows")
		return
	}
	var totalFailed int64
	for rows.Next() {
		var run AutonomousWorkflowResponse
		var id, issueID, ownerID, reviewerID pgtype.UUID
		var ownerName, reviewerName pgtype.Text
		var updatedAt time.Time
		if err := rows.Scan(
			&id, &issueID, &run.IssueTitle, &run.State, &run.Revision, &run.ReviewCycles,
			&ownerID, &ownerName, &reviewerID, &reviewerName,
			&run.PendingActions, &run.FailedActions, &updatedAt,
		); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "failed to decode autonomous workflow")
			return
		}
		run.ID = uuidToString(id)
		run.IssueID = uuidToString(issueID)
		run.OwnerAgentID = nullableUUIDString(ownerID)
		run.OwnerAgentName = nullableTextString(ownerName)
		run.ReviewerAgentID = nullableUUIDString(reviewerID)
		run.ReviewerName = nullableTextString(reviewerName)
		run.UpdatedAt = updatedAt.UTC().Format(time.RFC3339Nano)
		resp.Workflows = append(resp.Workflows, run)
		totalFailed += run.FailedActions
		if run.State == "blocked" {
			resp.Health.Blocked++
		} else if run.State != "done" && run.State != "cancelled" {
			resp.Health.ActiveWorkflows++
		}
	}
	rows.Close()
	resp.Health.FailedActions = totalFailed

	actionRows, err := h.DB.Query(r.Context(), `
		SELECT a.id, a.run_id, a.action_type, a.status, a.attempts,
		       a.max_attempts, a.last_error, a.created_at, a.updated_at
		FROM autonomous_workflow_action a
		JOIN autonomous_workflow_run wr ON wr.id = a.run_id
		WHERE wr.workspace_id = $1 AND wr.project_id = $2
		  AND a.status IN ('pending','running','failed')
		ORDER BY a.updated_at DESC
		LIMIT 100
	`, workspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load autonomous workflow actions")
		return
	}
	for actionRows.Next() {
		var action AutonomousActionResponse
		var id, runID pgtype.UUID
		var lastError pgtype.Text
		var createdAt, updatedAt time.Time
		if err := actionRows.Scan(
			&id, &runID, &action.ActionType, &action.Status, &action.Attempts,
			&action.MaxAttempts, &lastError, &createdAt, &updatedAt,
		); err != nil {
			actionRows.Close()
			writeError(w, http.StatusInternalServerError, "failed to decode autonomous workflow action")
			return
		}
		action.ID = uuidToString(id)
		action.RunID = uuidToString(runID)
		action.LastError = nullableTextString(lastError)
		action.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
		action.UpdatedAt = updatedAt.UTC().Format(time.RFC3339Nano)
		resp.Actions = append(resp.Actions, action)
	}
	actionRows.Close()

	diagnostics, diagErr := h.loadAutonomousDiagnostics(
		r.Context(), workspaceID, projectID, resp.Plan, resp.Workflows,
		resp.Actions, resp.Escalations, resp.Control.Paused,
	)
	if diagErr != nil {
		writeError(w, http.StatusInternalServerError, "failed to diagnose autonomous project state")
		return
	}
	resp.Diagnostics = diagnostics
	for _, diagnostic := range diagnostics {
		resp.Health.Waiting++
		if diagnostic.CanResume {
			resp.Health.Resumable++
		}
		if diagnostic.Severity == "warning" || diagnostic.Severity == "error" {
			resp.Health.Status = "attention"
		}
	}

	switch {
	case resp.Control.Paused:
		resp.Health.Status = "paused"
	case resp.Health.Status == "attention" || resp.Health.Blocked > 0 || totalFailed > 0:
		resp.Health.Status = "attention"
	case resp.Health.ActiveWorkflows > 0:
		resp.Health.Status = "running"
	case resp.Plan != nil && (resp.Plan.Status == "active" || resp.Plan.Status == "blocked"):
		resp.Health.Status = "running"
	case resp.Enabled:
		resp.Health.Status = "ready"
	}

	sortable := make([]autonomousActivitySortable, 0, 128)
	if project.CreatedAt.Valid {
		projectIDString := uuidToString(project.ID)
		sortable = append(sortable, autonomousActivitySortable{
			At: project.CreatedAt.Time,
			Item: AutonomousActivityResponse{
				ID:        "project-created:" + projectIDString,
				Type:      "project.created",
				Title:     "Project created",
				Detail:    project.Title,
				CreatedAt: project.CreatedAt.Time.UTC().Format(time.RFC3339Nano),
			},
		})
	}
	if draftErr == nil {
		sortable = append(sortable, autonomousActivitySortable{
			At: draftCreatedAt,
			Item: AutonomousActivityResponse{
				ID:        "team-draft:" + uuidToString(projectID),
				Type:      "team.planned",
				Title:     "Autonomous team plan prepared",
				Detail:    draftPlannerName,
				CreatedAt: draftCreatedAt.UTC().Format(time.RFC3339Nano),
			},
		})
		if draftConfirmedAt.Valid {
			sortable = append(sortable, autonomousActivitySortable{
				At: draftConfirmedAt.Time,
				Item: AutonomousActivityResponse{
					ID:        "team-confirmed:" + uuidToString(projectID),
					Type:      "team.confirmed",
					Title:     "Team configuration approved",
					Detail:    "Creating the autonomous team.",
					CreatedAt: draftConfirmedAt.Time.UTC().Format(time.RFC3339Nano),
				},
			})
		}
		if draftStatus == "provisioning" {
			sortable = append(sortable, autonomousActivitySortable{
				At: draftUpdatedAt,
				Item: AutonomousActivityResponse{
					ID:        "team-provisioning:" + uuidToString(projectID),
					Type:      "team.provisioning",
					Title:     "Autonomous team is being created",
					Detail:    "Agents, their runtimes and the project leader are being configured.",
					CreatedAt: draftUpdatedAt.UTC().Format(time.RFC3339Nano),
				},
			})
		}
		if continuationTaskID.Valid {
			var status, agentName string
			var taskError pgtype.Text
			var createdAt time.Time
			var completedAt pgtype.Timestamptz
			if err := h.DB.QueryRow(r.Context(), `
				SELECT t.status, a.name, t.error, t.created_at, t.completed_at
				FROM agent_task_queue t
				JOIN agent a ON a.id = t.agent_id
				WHERE t.id = $1
			`, continuationTaskID).Scan(&status, &agentName, &taskError, &createdAt, &completedAt); err == nil {
				at := createdAt
				if completedAt.Valid {
					at = completedAt.Time
				}
				detail := agentName
				if taskError.Valid && strings.TrimSpace(taskError.String) != "" {
					detail += " · " + taskError.String
				}
				sortable = append(sortable, autonomousActivitySortable{
					At: at,
					Item: AutonomousActivityResponse{
						ID:        "backlog-creation:" + uuidToString(continuationTaskID) + ":" + status,
						Type:      "backlog." + status,
						Title:     "Project task creation · " + status,
						Detail:    detail,
						CreatedAt: at.UTC().Format(time.RFC3339Nano),
					},
				})
			}
		}
		if continuationCompletedAt.Valid && !continuationTaskID.Valid {
			sortable = append(sortable, autonomousActivitySortable{
				At: continuationCompletedAt.Time,
				Item: AutonomousActivityResponse{
					ID:        "backlog-created:" + uuidToString(projectID),
					Type:      "backlog.completed",
					Title:     "Project task creation completed",
					CreatedAt: continuationCompletedAt.Time.UTC().Format(time.RFC3339Nano),
				},
			})
		}
	}
	var plannerTaskID, plannerAgentID pgtype.UUID
	var plannerStatus, plannerAgentName string
	var plannerTaskError pgtype.Text
	var plannerCreatedAt time.Time
	var plannerStartedAt, plannerCompletedAt pgtype.Timestamptz
	if err := h.DB.QueryRow(r.Context(), `
		SELECT t.id, t.status, a.id, a.name, t.error, t.created_at, t.started_at, t.completed_at
		FROM agent_task_queue t
		JOIN chat_session s ON s.id = t.chat_session_id
		JOIN agent a ON a.id = t.agent_id
		JOIN autonomous_project_team_member tm
		  ON tm.agent_id = a.id AND tm.role = 'product_manager' AND tm.active = TRUE
		JOIN autonomous_project_team team
		  ON team.id = tm.team_id AND team.workspace_id = s.workspace_id
		 AND team.project_id = s.project_id AND team.status = 'active'
		WHERE s.workspace_id = $1
		  AND s.project_id = $2
		  AND s.session_kind = 'autonomous_project_planning'
		ORDER BY t.created_at DESC
		LIMIT 1
	`, workspaceID, projectID).Scan(
		&plannerTaskID,
		&plannerStatus,
		&plannerAgentID,
		&plannerAgentName,
		&plannerTaskError,
		&plannerCreatedAt,
		&plannerStartedAt,
		&plannerCompletedAt,
	); err == nil {
		at := plannerCreatedAt
		if plannerCompletedAt.Valid {
			at = plannerCompletedAt.Time
		} else if plannerStartedAt.Valid {
			at = plannerStartedAt.Time
		}
		detail := plannerAgentName
		if plannerTaskError.Valid && strings.TrimSpace(plannerTaskError.String) != "" {
			detail += " · " + plannerTaskError.String
		}
		plannerAgentIDString := uuidToString(plannerAgentID)
		sortable = append(sortable, autonomousActivitySortable{
			At: at,
			Item: AutonomousActivityResponse{
				ID:        "project-planning:" + uuidToString(plannerTaskID) + ":" + plannerStatus,
				Type:      "planning." + plannerStatus,
				Title:     "Project planning · " + plannerStatus,
				Detail:    detail,
				AgentID:   &plannerAgentIDString,
				Metadata:  map[string]any{"task_id": uuidToString(plannerTaskID)},
				CreatedAt: at.UTC().Format(time.RFC3339Nano),
			},
		})
	}
	if teamID.Valid && !teamCreatedAt.IsZero() {
		sortable = append(sortable, autonomousActivitySortable{
			At: teamCreatedAt,
			Item: AutonomousActivityResponse{
				ID:        "team-created:" + uuidToString(teamID),
				Type:      "team.created",
				Title:     "Technology Team created",
				Detail:    team.Intent,
				Metadata:  map[string]any{"squad_id": uuidToString(squadID)},
				CreatedAt: teamCreatedAt.UTC().Format(time.RFC3339Nano),
			},
		})
	}

	if teamID.Valid {
		memberRows, err := h.DB.Query(r.Context(), `
			SELECT m.role, m.role_family, m.agent_id, a.name, m.reason, m.created_at
			FROM autonomous_project_team_member m
			JOIN agent a ON a.id = m.agent_id
			WHERE m.team_id = $1
			ORDER BY m.created_at DESC
			LIMIT 100
		`, teamID)
		if err == nil {
			for memberRows.Next() {
				var role, family, name, reason string
				var agentID pgtype.UUID
				var createdAt time.Time
				if scanErr := memberRows.Scan(&role, &family, &agentID, &name, &reason, &createdAt); scanErr != nil {
					markAutonomousSnapshotPartial(&resp, "activity.team_members")
					continue
				} else {
					agentIDString := uuidToString(agentID)
					sortable = append(sortable, autonomousActivitySortable{
						At: createdAt,
						Item: AutonomousActivityResponse{
							ID:        "team-member:" + agentIDString,
							Type:      "team.member.added",
							Title:     name + " added to Technology Team",
							Detail:    reason,
							AgentID:   &agentIDString,
							Metadata:  map[string]any{"role": role, "family": family},
							CreatedAt: createdAt.UTC().Format(time.RFC3339Nano),
						},
					})
				}
			}
			if rowsErr := memberRows.Err(); rowsErr != nil {
				markAutonomousSnapshotPartial(&resp, "activity.team_members")
			}
			memberRows.Close()
		} else {
			markAutonomousSnapshotPartial(&resp, "activity.team_members")
		}

		decisionRows, err := h.DB.Query(r.Context(), `
			SELECT id, source_type, source_id, source_revision, planner_name,
			       planner_model, plan, created_at
			FROM autonomous_project_team_analysis
			WHERE team_id = $1
			ORDER BY created_at DESC
			LIMIT 100
		`, teamID)
		if err == nil {
			for decisionRows.Next() {
				var decision AutonomousDecisionResponse
				var id, sourceID pgtype.UUID
				var plannerModel pgtype.Text
				var plan []byte
				var createdAt time.Time
				if scanErr := decisionRows.Scan(
					&id, &decision.SourceType, &sourceID, &decision.SourceRevision,
					&decision.PlannerName, &plannerModel, &plan, &createdAt,
				); scanErr != nil {
					markAutonomousSnapshotPartial(&resp, "decisions")
					continue
				} else {
					decision.ID = uuidToString(id)
					decision.SourceID = uuidToString(sourceID)
					decision.PlannerModel = nullableTextString(plannerModel)
					decision.Plan = append(json.RawMessage(nil), plan...)
					decision.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
					resp.Decisions = append(resp.Decisions, decision)

					detail := decision.PlannerName
					if decision.PlannerModel != nil && *decision.PlannerModel != "" {
						detail += " · " + *decision.PlannerModel
					}
					sortable = append(sortable, autonomousActivitySortable{
						At: createdAt,
						Item: AutonomousActivityResponse{
							ID:     "decision:" + decision.ID,
							Type:   "team.planned",
							Title:  "LLM team plan evaluated",
							Detail: detail,
							Metadata: map[string]any{
								"source_type":     decision.SourceType,
								"source_id":       decision.SourceID,
								"source_revision": decision.SourceRevision,
							},
							CreatedAt: decision.CreatedAt,
						},
					})
				}
			}
			if rowsErr := decisionRows.Err(); rowsErr != nil {
				markAutonomousSnapshotPartial(&resp, "decisions")
			}
			decisionRows.Close()
		} else {
			markAutonomousSnapshotPartial(&resp, "decisions")
		}
	}

	eventRows, err := h.DB.Query(r.Context(), `
		SELECT pe.event_id, pe.event_type, wr.issue_id, i.title, pe.created_at
		FROM autonomous_workflow_processed_event pe
		JOIN autonomous_workflow_run wr ON wr.id = pe.run_id
		JOIN issue i ON i.id = wr.issue_id
		WHERE wr.workspace_id = $1 AND wr.project_id = $2
		ORDER BY pe.created_at DESC
		LIMIT 150
	`, workspaceID, projectID)
	if err == nil {
		for eventRows.Next() {
			var eventID, eventType, issueTitle string
			var issueID pgtype.UUID
			var createdAt time.Time
			if scanErr := eventRows.Scan(&eventID, &eventType, &issueID, &issueTitle, &createdAt); scanErr != nil {
				markAutonomousSnapshotPartial(&resp, "activity.workflow_events")
				continue
			} else {
				issueIDString := uuidToString(issueID)
				sortable = append(sortable, autonomousActivitySortable{
					At: createdAt,
					Item: AutonomousActivityResponse{
						ID:        "workflow-event:" + eventID,
						Type:      eventType,
						Title:     strings.ReplaceAll(eventType, ".", " "),
						Detail:    issueTitle,
						IssueID:   &issueIDString,
						CreatedAt: createdAt.UTC().Format(time.RFC3339Nano),
					},
				})
			}
		}
		if rowsErr := eventRows.Err(); rowsErr != nil {
			markAutonomousSnapshotPartial(&resp, "activity.workflow_events")
		}
		eventRows.Close()
	} else {
		markAutonomousSnapshotPartial(&resp, "activity.workflow_events")
	}

	taskRows, err := h.DB.Query(r.Context(), `
		SELECT t.id, t.agent_id, a.name, t.issue_id, i.title, t.status,
		       t.failure_reason, t.error, t.fire_at, t.retry_of_task_id, t.rerun_of_task_id,
		       t.created_at, t.completed_at
		FROM agent_task_queue t
		JOIN issue i ON i.id = t.issue_id
		JOIN agent a ON a.id = t.agent_id
		WHERE i.workspace_id = $1 AND i.project_id = $2
		ORDER BY COALESCE(t.completed_at, t.created_at) DESC
		LIMIT 100
	`, workspaceID, projectID)
	if err == nil {
		for taskRows.Next() {
			var taskID, agentID, issueID, retryOf, rerunOf pgtype.UUID
			var agentName, issueTitle, status string
			var failureReason, taskError pgtype.Text
			var fireAt, completedAt pgtype.Timestamptz
			var createdAt time.Time
			if scanErr := taskRows.Scan(
				&taskID, &agentID, &agentName, &issueID, &issueTitle, &status,
				&failureReason, &taskError, &fireAt, &retryOf, &rerunOf,
				&createdAt, &completedAt,
			); scanErr != nil {
				markAutonomousSnapshotPartial(&resp, "activity.tasks")
				continue
			} else {
				at := createdAt
				if completedAt.Valid {
					at = completedAt.Time
				}
				taskIDString := uuidToString(taskID)
				agentIDString := uuidToString(agentID)
				issueIDString := uuidToString(issueID)
				detail := issueTitle
				if failureReason.Valid && strings.TrimSpace(failureReason.String) != "" {
					detail += " · " + failureReason.String
				}
				if taskError.Valid && strings.TrimSpace(taskError.String) != "" {
					detail += " · " + taskError.String
				}
				metadata := map[string]any{"task_id": taskIDString}
				if failureReason.Valid {
					metadata["failure_reason"] = failureReason.String
				}
				if fireAt.Valid {
					metadata["fire_at"] = fireAt.Time.UTC().Format(time.RFC3339Nano)
				}
				if retryOf.Valid {
					metadata["retry_of_task_id"] = uuidToString(retryOf)
				}
				if rerunOf.Valid {
					metadata["rerun_of_task_id"] = uuidToString(rerunOf)
				}
				sortable = append(sortable, autonomousActivitySortable{
					At: at,
					Item: AutonomousActivityResponse{
						ID:        "task:" + taskIDString + ":" + status,
						Type:      "task." + status,
						Title:     agentName + " · " + status,
						Detail:    detail,
						IssueID:   &issueIDString,
						AgentID:   &agentIDString,
						Metadata:  metadata,
						CreatedAt: at.UTC().Format(time.RFC3339Nano),
					},
				})
			}
		}
		if rowsErr := taskRows.Err(); rowsErr != nil {
			markAutonomousSnapshotPartial(&resp, "activity.tasks")
		}
		taskRows.Close()
	} else {
		markAutonomousSnapshotPartial(&resp, "activity.tasks")
	}

	sort.SliceStable(sortable, func(i, j int) bool { return sortable[i].At.After(sortable[j].At) })
	if len(sortable) > 200 {
		sortable = sortable[:200]
	}
	resp.Activity = make([]AutonomousActivityResponse, len(sortable))
	for i := range sortable {
		resp.Activity[i] = sortable[i].Item
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) loadAutonomousDiagnostics(
	ctx context.Context,
	workspaceID, projectID pgtype.UUID,
	plan *AutonomousProjectPlanResponse,
	workflows []AutonomousWorkflowResponse,
	actions []AutonomousActionResponse,
	escalations []AutonomousEscalationResponse,
	paused bool,
) ([]AutonomousDiagnosticResponse, error) {
	out := make([]AutonomousDiagnosticResponse, 0, 16)
	now := time.Now().UTC()
	add := func(item AutonomousDiagnosticResponse) {
		if item.UpdatedAt == "" {
			item.UpdatedAt = now.Format(time.RFC3339Nano)
		}
		out = append(out, item)
	}

	if paused {
		add(AutonomousDiagnosticResponse{
			Code: "project_paused", Severity: "info",
			Title:     "Autonomous project is paused",
			Detail:    "Scheduling is intentionally stopped. Resume the project to continue from durable state.",
			CanResume: true, ResumeAction: "resume_project",
		})
	}

	workflowByIssue := make(map[string]AutonomousWorkflowResponse, len(workflows))
	for _, run := range workflows {
		workflowByIssue[run.IssueID] = run
	}
	nodeByKey := map[string]AutonomousProjectPlanNodeResponse{}
	blockers := map[string][]string{}
	if plan != nil {
		for _, node := range plan.Nodes {
			nodeByKey[node.Key] = node
		}
		for _, edge := range plan.Edges {
			if edge.Type != "hard" && edge.Type != "artifact" {
				continue
			}
			dep, ok := nodeByKey[edge.From]
			if !ok || dep.Status == "completed" || dep.Status == "cancelled" {
				continue
			}
			blockers[edge.To] = append(blockers[edge.To], edge.From+" ("+dep.Status+")")
		}
	}

	type taskState struct {
		ID            string
		Status        string
		FailureReason string
		Error         string
		Attempt       int
		MaxAttempts   int
		FireAt        *time.Time
		At            time.Time
	}
	tasksByIssue := map[string]taskState{}
	if plan != nil {
		planID, err := util.ParseUUID(plan.ID)
		if err != nil {
			return nil, fmt.Errorf("parse autonomous project plan id: %w", err)
		}
		rows, err := h.DB.Query(ctx, `
			SELECT DISTINCT ON (t.issue_id)
			       t.id, t.issue_id, t.status, COALESCE(t.failure_reason, ''),
			       COALESCE(t.error, ''), t.attempt, t.max_attempts, t.fire_at,
			       COALESCE(t.completed_at, t.started_at, t.dispatched_at, t.created_at)
			FROM agent_task_queue t
			JOIN autonomous_project_plan_node n ON n.materialized_issue_id = t.issue_id
			WHERE n.plan_id = $1
			ORDER BY t.issue_id, t.created_at DESC
		`, planID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var taskID, issueID pgtype.UUID
			var state taskState
			var fireAt pgtype.Timestamptz
			if err := rows.Scan(
				&taskID, &issueID, &state.Status, &state.FailureReason, &state.Error,
				&state.Attempt, &state.MaxAttempts, &fireAt, &state.At,
			); err != nil {
				rows.Close()
				return nil, err
			}
			state.ID = uuidToString(taskID)
			if fireAt.Valid {
				v := fireAt.Time.UTC()
				state.FireAt = &v
			}
			tasksByIssue[uuidToString(issueID)] = state
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}

	if plan != nil {
		for _, node := range plan.Nodes {
			nodeKey := node.Key
			title := node.Title
			issueID := node.MaterializedIssueID
			updatedAt, _ := time.Parse(time.RFC3339Nano, node.UpdatedAt)
			age := now.Sub(updatedAt)
			if updatedAt.IsZero() {
				age = 0
			}
			var latest taskState
			if issueID != nil {
				latest = tasksByIssue[*issueID]
			}

			// A scheduled retry is a healthy wait, but it must be visible.
			if latest.Status == "deferred" && latest.FireAt != nil {
				detail := "Automatic retry is deferred until " + latest.FireAt.Format(time.RFC3339)
				canResume := latest.FireAt.Before(now)
				action := ""
				if canResume {
					detail += ". The retry deadline has passed; repair and continue can wake reconciliation immediately."
					action = "restart_workflow"
				}
				add(AutonomousDiagnosticResponse{
					Code: "retry_scheduled", Severity: "info", Title: title,
					Detail: detail, NodeKey: &nodeKey, IssueID: issueID, IssueTitle: &title,
					CanResume: canResume, ResumeAction: action,
					Metadata:  map[string]any{"fire_at": latest.FireAt.Format(time.RFC3339Nano), "failure_reason": latest.FailureReason},
					UpdatedAt: latest.At.UTC().Format(time.RFC3339Nano),
				})
				continue
			}

			switch node.Status {
			case "pending":
				if deps := blockers[node.Key]; len(deps) > 0 {
					add(AutonomousDiagnosticResponse{
						Code: "dependency_wait", Severity: "info", Title: title,
						Detail:  "Waiting for: " + strings.Join(deps, ", "),
						NodeKey: &nodeKey, IssueID: issueID, IssueTitle: &title,
						Metadata: map[string]any{"blockers": deps}, UpdatedAt: node.UpdatedAt,
					})
				} else if age > 30*time.Second && plan.Status != "completed" {
					add(AutonomousDiagnosticResponse{
						Code: "scheduler_stall", Severity: "warning", Title: title,
						Detail:  "Node is pending with no unresolved hard dependency, but it was not promoted to ready.",
						NodeKey: &nodeKey, IssueID: issueID, IssueTitle: &title,
						CanResume: true, ResumeAction: "restart_workflow", UpdatedAt: node.UpdatedAt,
					})
				}
			case "ready":
				if !paused && age > 30*time.Second {
					add(AutonomousDiagnosticResponse{
						Code: "scheduler_stall", Severity: "warning", Title: title,
						Detail:  "Node is ready and eligible but has not been dispatched by the project conductor.",
						NodeKey: &nodeKey, IssueID: issueID, IssueTitle: &title,
						CanResume: true, ResumeAction: "restart_workflow", UpdatedAt: node.UpdatedAt,
					})
				}
			case "blocked":
				code := "node_blocked"
				detail := "Project node is blocked."
				if node.BlockedReason != nil && *node.BlockedReason != "" {
					detail = *node.BlockedReason
				}
				action := "restart_workflow"
				canResume := true
				var taskID *string
				if latest.Status == "failed" && latest.ID != "" &&
					latest.MaxAttempts > 0 && latest.Attempt >= latest.MaxAttempts {
					action = "rerun_issue"
					value := latest.ID
					taskID = &value
				}
				if node.BlockedCategory != nil {
					switch *node.BlockedCategory {
					case "approval":
						code, action, canResume = "approval_wait", "resolve_escalation", false
					case "dependency":
						code, action, canResume = "dependency_wait", "", false
					case "budget":
						code, action, canResume = "budget_exhausted", "replan", true
					case "external_dependency":
						code, action, canResume = "external_dependency", "restart_workflow", true
					case "technical_failure":
						code = "technical_failure"
					}
				}
				if latest.FailureReason == "agent_error.provider_quota_limit" {
					code = "provider_quota_wait"
					if latest.Error != "" {
						detail = latest.Error
					}
				}
				add(AutonomousDiagnosticResponse{
					Code: code, Severity: "warning", Title: title, Detail: detail,
					NodeKey: &nodeKey, IssueID: issueID, IssueTitle: &title,
					CanResume: canResume, ResumeAction: action, TaskID: taskID,
					Metadata: map[string]any{
						"failure_reason": latest.FailureReason,
						"attempt":        latest.Attempt,
						"max_attempts":   latest.MaxAttempts,
					},
					UpdatedAt: node.UpdatedAt,
				})
			case "running", "verification":
				if issueID == nil {
					if age > time.Minute {
						add(AutonomousDiagnosticResponse{
							Code: "state_mismatch", Severity: "error", Title: title,
							Detail:  "Node is active but has no materialized issue.",
							NodeKey: &nodeKey, IssueTitle: &title,
							CanResume: true, ResumeAction: "restart_workflow", UpdatedAt: node.UpdatedAt,
						})
					}
					continue
				}
				run, hasRun := workflowByIssue[*issueID]
				if hasRun && run.State == "blocked" {
					action := "restart_workflow"
					var taskID *string
					if latest.Status == "failed" && latest.ID != "" &&
						latest.MaxAttempts > 0 && latest.Attempt >= latest.MaxAttempts {
						action = "rerun_issue"
						value := latest.ID
						taskID = &value
					}
					add(AutonomousDiagnosticResponse{
						Code: "workflow_blocked", Severity: "warning", Title: title,
						Detail:  "Issue workflow is blocked and requires recovery before Project OS can advance.",
						NodeKey: &nodeKey, IssueID: issueID, IssueTitle: &title,
						TaskID: taskID, CanResume: true, ResumeAction: action, UpdatedAt: run.UpdatedAt,
					})
				} else if age > 2*time.Minute &&
					(latest.Status == "" || latest.Status == "failed" || latest.Status == "completed" || latest.Status == "cancelled") {
					add(AutonomousDiagnosticResponse{
						Code: "workflow_stall", Severity: "warning", Title: title,
						Detail:  "Node is active but there is no runnable agent task making progress.",
						NodeKey: &nodeKey, IssueID: issueID, IssueTitle: &title,
						CanResume: true, ResumeAction: "restart_workflow", UpdatedAt: node.UpdatedAt,
					})
				}
			case "completed":
				if node.IssueStatus != nil && *node.IssueStatus != "done" && *node.IssueStatus != "cancelled" {
					add(AutonomousDiagnosticResponse{
						Code: "state_mismatch", Severity: "warning", Title: title,
						Detail:  "Project node is completed but its issue is still " + *node.IssueStatus + ".",
						NodeKey: &nodeKey, IssueID: issueID, IssueTitle: &title,
						CanResume: true, ResumeAction: "restart_workflow", UpdatedAt: node.UpdatedAt,
					})
				}
			}
		}
	}

	for _, action := range actions {
		if action.Status != "failed" {
			continue
		}
		actionID := action.ID
		detail := action.ActionType + " failed"
		if action.LastError != nil && *action.LastError != "" {
			detail += ": " + *action.LastError
		}
		add(AutonomousDiagnosticResponse{
			Code: "workflow_action_failed", Severity: "error",
			Title: "Workflow action failed", Detail: detail,
			ActionID: &actionID, CanResume: true, ResumeAction: "retry_action",
			UpdatedAt: action.UpdatedAt,
		})
	}

	for _, escalation := range escalations {
		if escalation.Status != "open" && escalation.Status != "acknowledged" {
			continue
		}
		// Approval is intentionally human-owned. Other open escalations are also
		// surfaced even when the node-level diagnostic already exists because
		// this row is the operator's durable evidence/audit handle.
		code := "open_escalation"
		action := "restart_workflow"
		canResume := escalation.Category != "approval_required"
		if escalation.Category == "approval_required" {
			code = "approval_wait"
			action = "resolve_escalation"
		}
		add(AutonomousDiagnosticResponse{
			Code: code, Severity: "warning",
			Title:     escalation.Summary,
			Detail:    "Open escalation: " + escalation.Category,
			CanResume: canResume, ResumeAction: action,
			UpdatedAt: escalation.OpenedAt,
		})
	}

	// Detect the exact replan ownership leak that leaves an issue in Backlog
	// although no current plan can ever schedule it. The runtime repair should
	// normally retire these within one reconciliation pass; if it cannot, the
	// Control Center still explains the orphan instead of silently looking idle.
	if plan != nil {
		planID, err := util.ParseUUID(plan.ID)
		if err == nil {
			rows, err := h.DB.Query(ctx, `
				SELECT DISTINCT i.id, i.title, i.status, n.node_key, p.revision, i.updated_at
				FROM autonomous_project_plan_node n
				JOIN autonomous_project_plan p ON p.id = n.plan_id
				JOIN issue i ON i.id = n.materialized_issue_id
				WHERE p.workspace_id = $1
				  AND p.project_id = $2
				  AND p.status = 'superseded'
				  AND NOT EXISTS (
				      SELECT 1 FROM autonomous_project_plan_node current_node
				      WHERE current_node.plan_id = $3
				        AND current_node.materialized_issue_id = i.id
				  )
				  AND i.status NOT IN ('done','cancelled')
				ORDER BY i.updated_at DESC
			`, workspaceID, projectID, planID)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var issueID pgtype.UUID
				var issueTitle, issueStatus, nodeKey string
				var revision int64
				var updatedAt time.Time
				if err := rows.Scan(&issueID, &issueTitle, &issueStatus, &nodeKey, &revision, &updatedAt); err != nil {
					rows.Close()
					return nil, err
				}
				issueIDString := uuidToString(issueID)
				nodeKeyCopy := nodeKey
				titleCopy := issueTitle
				add(AutonomousDiagnosticResponse{
					Code: "stale_after_replan", Severity: "error", Title: issueTitle,
					Detail:  fmt.Sprintf("Issue is %s but is owned only by superseded plan revision %d; the current plan cannot schedule it.", issueStatus, revision),
					NodeKey: &nodeKeyCopy, IssueID: &issueIDString, IssueTitle: &titleCopy,
					CanResume: true, ResumeAction: "restart_workflow",
					Metadata:  map[string]any{"superseded_revision": revision, "issue_status": issueStatus},
					UpdatedAt: updatedAt.UTC().Format(time.RFC3339Nano),
				})
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return nil, err
			}
			rows.Close()
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		rank := func(severity string) int {
			switch severity {
			case "error":
				return 0
			case "warning":
				return 1
			default:
				return 2
			}
		}
		if rank(out[i].Severity) != rank(out[j].Severity) {
			return rank(out[i].Severity) < rank(out[j].Severity)
		}
		return out[i].UpdatedAt > out[j].UpdatedAt
	})
	return out, nil
}

func (h *Handler) requireAutonomousControlAdmin(
	w http.ResponseWriter,
	r *http.Request,
	workspaceID pgtype.UUID,
) (pgtype.UUID, bool) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return pgtype.UUID{}, false
	}
	userUUID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return pgtype.UUID{}, false
	}
	member, err := h.Queries.GetMemberByUserAndWorkspace(
		r.Context(),
		db.GetMemberByUserAndWorkspaceParams{
			UserID:      userUUID,
			WorkspaceID: workspaceID,
		},
	)
	if err != nil || (member.Role != "owner" && member.Role != "admin") {
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return pgtype.UUID{}, false
	}
	return userUUID, true
}

func requireAutonomousControlAdminTx(ctx context.Context, tx pgx.Tx, workspaceID, userID pgtype.UUID) error {
	var role string
	if err := tx.QueryRow(ctx, `
		SELECT role FROM member
		WHERE workspace_id=$1 AND user_id=$2
		FOR SHARE
	`, workspaceID, userID).Scan(&role); err != nil {
		return err
	}
	if role != "owner" && role != "admin" {
		return errors.New("workspace owner or admin required")
	}
	return nil
}

func requireAutonomousProjectScopeTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID) error {
	var scopedProjectID pgtype.UUID
	return tx.QueryRow(ctx, `
		SELECT id FROM project
		WHERE workspace_id=$1 AND id=$2
		FOR SHARE
	`, workspaceID, projectID).Scan(&scopedProjectID)
}

func (h *Handler) UpdateProjectAutonomousBrainConfig(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userUUID, ok := h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}

	var req struct {
		Enabled       bool   `json:"enabled"`
		RuntimeMode   string `json:"runtime_mode"`
		RuntimeID     string `json:"runtime_id"`
		Model         string `json:"model"`
		ThinkingLevel string `json:"thinking_level"`
		ServiceTier   string `json:"service_tier"`
		LearningMode  string `json:"learning_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid project brain configuration")
		return
	}
	req.RuntimeMode = strings.ToLower(strings.TrimSpace(req.RuntimeMode))
	req.LearningMode = strings.ToLower(strings.TrimSpace(req.LearningMode))
	if req.RuntimeMode == "" {
		req.RuntimeMode = "inherit_mika"
	}
	if req.LearningMode == "" {
		req.LearningMode = "adaptive"
	}
	if req.RuntimeMode != "inherit_mika" && req.RuntimeMode != "custom" {
		writeError(w, http.StatusBadRequest, "brain runtime_mode must be inherit_mika or custom")
		return
	}
	if req.LearningMode != "deterministic" && req.LearningMode != "assisted" && req.LearningMode != "adaptive" {
		writeError(w, http.StatusBadRequest, "brain learning_mode must be deterministic, assisted or adaptive")
		return
	}

	var runtimeID pgtype.UUID
	if req.RuntimeMode == "custom" {
		if strings.TrimSpace(req.RuntimeID) == "" {
			writeError(w, http.StatusBadRequest, "custom project brain runtime is required")
			return
		}
		var parsed bool
		runtimeID, parsed = parseUUIDOrBadRequest(w, req.RuntimeID, "runtime_id")
		if !parsed {
			return
		}
		var status, visibility string
		var ownerID pgtype.UUID
		if err := h.DB.QueryRow(r.Context(), `
			SELECT status, visibility, owner_id
			FROM agent_runtime
			WHERE id=$1 AND workspace_id=$2
		`, runtimeID, workspaceID).Scan(&status, &visibility, &ownerID); err != nil {
			writeError(w, http.StatusBadRequest, "selected brain runtime is not available in this workspace")
			return
		}
		if status != "online" {
			writeError(w, http.StatusConflict, "selected brain runtime must be online")
			return
		}
		if ownerID.Valid && ownerID != userUUID && visibility != "public" {
			writeError(w, http.StatusForbidden, "selected brain runtime is private to another member")
			return
		}
		model := strings.TrimSpace(req.Model)
		if model != "" {
			if catalog := h.cachedModelCatalog(r.Context(), uuidToString(runtimeID)); catalog != nil && catalog.Supported && len(catalog.Models) > 0 {
				found := false
				for _, candidate := range catalog.Models {
					if candidate.ID == model {
						found = true
						break
					}
				}
				if !found {
					writeError(w, http.StatusBadRequest, "selected brain model is not available on the selected runtime")
					return
				}
			}
		}
	} else {
		req.RuntimeID, req.Model, req.ThinkingLevel, req.ServiceTier = "", "", "", ""
	}

	_, err := h.DB.Exec(r.Context(), `
		INSERT INTO autonomous_project_brain_config (
			project_id, workspace_id, enabled, runtime_mode, runtime_id, model,
			thinking_level, service_tier, learning_mode, updated_by, updated_at
		)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),NULLIF($7,''),NULLIF($8,''),$9,$10,now())
		ON CONFLICT (project_id) DO UPDATE
		SET workspace_id=EXCLUDED.workspace_id,
		    enabled=EXCLUDED.enabled,
		    runtime_mode=EXCLUDED.runtime_mode,
		    runtime_id=EXCLUDED.runtime_id,
		    model=EXCLUDED.model,
		    thinking_level=EXCLUDED.thinking_level,
		    service_tier=EXCLUDED.service_tier,
		    learning_mode=EXCLUDED.learning_mode,
		    updated_by=EXCLUDED.updated_by,
		    updated_at=now()
	`, projectID, workspaceID, req.Enabled, req.RuntimeMode, runtimeID,
		strings.TrimSpace(req.Model), strings.TrimSpace(req.ThinkingLevel),
		strings.TrimSpace(req.ServiceTier), req.LearningMode, userUUID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update project brain configuration")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": true})
}

func (h *Handler) PauseProjectAutonomous(w http.ResponseWriter, r *http.Request) {
	h.setProjectAutonomousPaused(w, r, true)
}

func (h *Handler) CancelProjectAutonomous(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userUUID, ok := h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		INSERT INTO autonomous_project_control (project_id, workspace_id, cancelled_at, cancelled_by, updated_at)
		VALUES ($1, $2, now(), $3, now())
		ON CONFLICT (project_id) DO UPDATE
		SET workspace_id=EXCLUDED.workspace_id,
		    cancelled_at=COALESCE(autonomous_project_control.cancelled_at, now()),
		    cancelled_by=COALESCE(autonomous_project_control.cancelled_by, EXCLUDED.cancelled_by),
		    updated_at=now()
	`, projectID, workspaceID, userUUID)
	if err != nil {
		slog.Error("autonomous project terminal cancellation failed",
			"workspace_id", uuidToString(workspaceID), "project_id", uuidToString(projectID), "error", err)
		writeErrorCode(w, http.StatusInternalServerError, "autonomous_control_persist_failed", "autonomous project cancellation could not be persisted")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "autonomous project control changed concurrently; refresh and try again")
		return
	}
	err = h.cancelProjectAutonomousTasks(r.Context(), workspaceID, projectID)
	if err != nil {
		slog.Error("autonomous project cancellation failed to stop every task",
			"workspace_id", uuidToString(workspaceID), "project_id", uuidToString(projectID), "error", err)
		writeErrorCode(w, http.StatusInternalServerError, "autonomous_task_cancellation_failed", "project is cancelled, but some active tasks could not be cancelled; retry the cancellation")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
}

func (h *Handler) ResumeProjectAutonomous(w http.ResponseWriter, r *http.Request) {
	h.setProjectAutonomousPaused(w, r, false)
}

func (h *Handler) setProjectAutonomousPaused(w http.ResponseWriter, r *http.Request, paused bool) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userUUID, ok := h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		INSERT INTO autonomous_project_control (
			project_id, workspace_id, paused, paused_at, paused_by, updated_at
		)
		VALUES ($1, $2, $3, CASE WHEN $3 THEN now() ELSE NULL END,
		        CASE WHEN $3 THEN $4::uuid ELSE NULL::uuid END, now())
		ON CONFLICT (project_id) DO UPDATE
		SET workspace_id = EXCLUDED.workspace_id,
		    paused = EXCLUDED.paused,
		    paused_at = CASE WHEN EXCLUDED.paused THEN now() ELSE NULL END,
		    paused_by = CASE WHEN EXCLUDED.paused THEN EXCLUDED.paused_by ELSE NULL END,
		    updated_at = now()
		WHERE autonomous_project_control.cancelled_at IS NULL
	`, projectID, workspaceID, paused, userUUID)
	if err != nil {
		slog.Error("autonomous project control update failed",
			"workspace_id", uuidToString(workspaceID),
			"project_id", uuidToString(projectID),
			"paused", paused,
			"error", err,
		)
		writeErrorCode(
			w,
			http.StatusInternalServerError,
			"autonomous_control_persist_failed",
			"autonomous project pause state could not be persisted",
		)
		return
	}
	if tag.RowsAffected() == 0 {
		slog.Error("autonomous project control update affected no rows",
			"workspace_id", uuidToString(workspaceID),
			"project_id", uuidToString(projectID),
			"paused", paused,
		)
		writeError(w, http.StatusConflict, "autonomous project control changed concurrently; refresh and try again")
		return
	}
	if paused {
		err := h.cancelProjectAutonomousTasks(r.Context(), workspaceID, projectID)
		if err != nil {
			slog.Error("autonomous project pause failed to cancel tasks",
				"workspace_id", uuidToString(workspaceID), "project_id", uuidToString(projectID), "error", err)
			writeErrorCode(w, http.StatusInternalServerError, "autonomous_task_cancellation_failed", "project is paused, but some active tasks could not be cancelled; retry the pause")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"paused": true})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paused": false})
}

func (h *Handler) cancelProjectAutonomousTasks(ctx context.Context, workspaceID, projectID pgtype.UUID) error {
	rows, err := h.DB.Query(ctx, `
		SELECT DISTINCT n.materialized_issue_id
		FROM autonomous_project_plan_node n
		JOIN autonomous_project_plan p ON p.id=n.plan_id
		WHERE n.workspace_id=$1 AND p.project_id=$2
		  AND n.materialized_issue_id IS NOT NULL
	`, workspaceID, projectID)
	if err != nil {
		return fmt.Errorf("list project issues for task cancellation: %w", err)
	}
	var issueIDs []pgtype.UUID
	for rows.Next() {
		var issueID pgtype.UUID
		if err := rows.Scan(&issueID); err != nil {
			rows.Close()
			return fmt.Errorf("read project issue for task cancellation: %w", err)
		}
		issueIDs = append(issueIDs, issueID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("finish reading project issues for task cancellation: %w", err)
	}
	rows.Close()

	var cancellationErrors []error
	for _, issueID := range issueIDs {
		if h.TaskService == nil {
			cancellationErrors = append(cancellationErrors, errors.New("task service is unavailable"))
			continue
		}
		if err := h.TaskService.CancelTasksForIssue(ctx, issueID); err != nil {
			cancellationErrors = append(cancellationErrors, fmt.Errorf("cancel tasks for issue %s: %w", uuidToString(issueID), err))
			continue
		}
	}
	return errors.Join(cancellationErrors...)
}

func (h *Handler) rejectTerminalProjectCancellation(w http.ResponseWriter, ctx context.Context, workspaceID, projectID pgtype.UUID) bool {
	var cancelled bool
	err := h.DB.QueryRow(ctx, `
		SELECT cancelled_at IS NOT NULL
		FROM autonomous_project_control
		WHERE workspace_id=$1 AND project_id=$2
	`, workspaceID, projectID).Scan(&cancelled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read autonomous project control")
		return true
	}
	if cancelled {
		writeErrorCode(w, http.StatusConflict, "autonomous_project_cancelled", "autonomous project execution has been permanently cancelled")
		return true
	}
	return false
}

func (h *Handler) ConfirmProjectAutonomousTeam(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userUUID, ok := h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{
		ID:          projectID,
		WorkspaceID: workspaceID,
	}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if h.rejectTerminalProjectCancellation(w, r.Context(), workspaceID, projectID) {
		return
	}

	var req struct {
		SelectionDigest string `json:"selection_digest"`
		Assignments     []struct {
			Role      string   `json:"role"`
			RuntimeID string   `json:"runtime_id"`
			Model     string   `json:"model"`
			SkillMode string   `json:"skill_mode"`
			SkillIDs  []string `json:"skill_ids"`
		} `json:"assignments"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid autonomous team configuration")
		return
	}
	if len(req.SelectionDigest) != 64 {
		writeError(w, http.StatusBadRequest, "selection_digest is required")
		return
	}

	var draftPlan []byte
	var draftStatus string
	if err := h.DB.QueryRow(r.Context(), `
		SELECT plan, status
		FROM autonomous_project_team_draft
		WHERE workspace_id = $1 AND project_id = $2
	`, workspaceID, projectID).Scan(&draftPlan, &draftStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "autonomous team draft not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load autonomous team draft")
		return
	}
	if draftStatus != "awaiting_configuration" {
		writeError(w, http.StatusConflict, "autonomous team draft is not awaiting configuration")
		return
	}

	var planned struct {
		Roles []struct {
			Role string `json:"role"`
		} `json:"roles"`
	}
	if err := json.Unmarshal(draftPlan, &planned); err != nil || len(planned.Roles) == 0 {
		writeError(w, http.StatusInternalServerError, "autonomous team draft is invalid")
		return
	}

	type storedAssignment struct {
		RuntimeID string   `json:"runtime_id"`
		Model     string   `json:"model,omitempty"`
		SkillMode string   `json:"skill_mode"`
		SkillIDs  []string `json:"skill_ids"`
	}
	normalized := make(map[string]storedAssignment, len(req.Assignments))
	for _, assignment := range req.Assignments {
		role := strings.TrimSpace(assignment.Role)
		if role == "" || strings.TrimSpace(assignment.RuntimeID) == "" {
			writeError(w, http.StatusBadRequest, "every autonomous role requires a runtime")
			return
		}
		if _, duplicate := normalized[role]; duplicate {
			writeError(w, http.StatusBadRequest, "duplicate autonomous role assignment")
			return
		}

		runtimeID, ok := parseUUIDOrBadRequest(w, assignment.RuntimeID, "runtime_id")
		if !ok {
			return
		}
		var runtimeStatus, runtimeVisibility string
		var runtimeOwner pgtype.UUID
		if err := h.DB.QueryRow(r.Context(), `
			SELECT status, visibility, owner_id
			FROM agent_runtime
			WHERE id = $1 AND workspace_id = $2
		`, runtimeID, workspaceID).Scan(&runtimeStatus, &runtimeVisibility, &runtimeOwner); err != nil {
			writeError(w, http.StatusBadRequest, "selected runtime is not available in this workspace")
			return
		}
		if runtimeStatus != "online" {
			writeError(w, http.StatusConflict, "selected runtime must be online")
			return
		}
		if runtimeOwner.Valid && runtimeOwner != userUUID && runtimeVisibility != "public" {
			writeError(w, http.StatusForbidden, "selected runtime is private to another member")
			return
		}

		model := strings.TrimSpace(assignment.Model)
		if model != "" {
			if catalog := h.cachedModelCatalog(r.Context(), uuidToString(runtimeID)); catalog != nil && catalog.Supported && len(catalog.Models) > 0 {
				found := false
				for _, candidate := range catalog.Models {
					if candidate.ID == model {
						found = true
						break
					}
				}
				if !found {
					writeError(w, http.StatusBadRequest, "selected model is not available on the selected runtime")
					return
				}
			}
		}

		skillMode := strings.ToLower(strings.TrimSpace(assignment.SkillMode))
		if skillMode == "" {
			if len(assignment.SkillIDs) > 0 {
				// Backward compatibility with clients that predate skill_mode:
				// a non-empty skill_ids list was an explicit custom selection.
				skillMode = "custom"
			} else {
				skillMode = "inherit"
			}
		}
		if skillMode != "inherit" && skillMode != "custom" {
			writeError(w, http.StatusBadRequest, "skill_mode must be inherit or custom")
			return
		}

		skillIDs := make([]string, 0, len(assignment.SkillIDs))
		seenSkills := make(map[string]struct{}, len(assignment.SkillIDs))
		values := assignment.SkillIDs
		if skillMode == "inherit" {
			values = nil
		}
		for _, value := range values {
			skillID, ok := parseUUIDOrBadRequest(w, value, "skill_id")
			if !ok {
				return
			}
			canonical := uuidToString(skillID)
			if _, duplicate := seenSkills[canonical]; duplicate {
				continue
			}
			seenSkills[canonical] = struct{}{}
			var exists bool
			if err := h.DB.QueryRow(r.Context(), `
				SELECT EXISTS (
					SELECT 1 FROM skill WHERE id = $1 AND workspace_id = $2
				)
			`, skillID, workspaceID).Scan(&exists); err != nil || !exists {
				writeError(w, http.StatusBadRequest, "selected skill is not available in this workspace")
				return
			}
			skillIDs = append(skillIDs, canonical)
		}
		normalized[role] = storedAssignment{
			RuntimeID: uuidToString(runtimeID),
			Model:     model,
			SkillMode: skillMode,
			SkillIDs:  skillIDs,
		}
	}

	for _, role := range planned.Roles {
		if _, ok := normalized[role.Role]; !ok {
			writeError(w, http.StatusBadRequest, "every planned autonomous role must be configured")
			return
		}
	}
	if len(normalized) != len(planned.Roles) {
		writeError(w, http.StatusBadRequest, "configuration contains a role that is not in the autonomous team plan")
		return
	}

	selectionsJSON, err := json.Marshal(normalized)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode autonomous team configuration")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to confirm autonomous team configuration")
		return
	}
	defer tx.Rollback(r.Context())
	if err := requireAutonomousControlAdminTx(r.Context(), tx, workspaceID, userUUID); err != nil {
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return
	}
	if err := requireAutonomousProjectScopeTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	var lockedPlan []byte
	var lockedStatus string
	if err := tx.QueryRow(r.Context(), `
		SELECT plan, status
		FROM autonomous_project_team_draft
		WHERE workspace_id = $1 AND project_id = $2
		FOR UPDATE
	`, workspaceID, projectID).Scan(&lockedPlan, &lockedStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "autonomous team draft not found")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to lock autonomous team draft")
		}
		return
	}
	if lockedStatus != "awaiting_configuration" {
		writeError(w, http.StatusConflict, "autonomous team draft is not awaiting configuration")
		return
	}
	if string(lockedPlan) != string(draftPlan) {
		writeError(w, http.StatusConflict, "autonomous team draft changed; refresh and try again")
		return
	}
	var currentDigest string
	if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_team_selection_digest($1)`, projectID).Scan(&currentDigest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to calculate autonomous team selection digest")
		return
	}
	if req.SelectionDigest != currentDigest {
		writeError(w, http.StatusConflict, "autonomous team draft changed; refresh and try again")
		return
	}
	tag, err := tx.Exec(r.Context(), `
		UPDATE autonomous_project_team_draft
		SET selections = $3,
		    status = 'provisioning',
		    confirmed_at = now(),
		    confirmed_by = $4,
		    updated_at = now()
		WHERE workspace_id = $1
		  AND project_id = $2
		  AND status = 'awaiting_configuration'
		  AND NOT EXISTS (
			SELECT 1 FROM autonomous_project_control c
			WHERE c.workspace_id = $1
			  AND c.project_id = autonomous_project_team_draft.project_id
			  AND c.cancelled_at IS NOT NULL
		  )
	`, workspaceID, projectID, selectionsJSON, userUUID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to confirm autonomous team configuration")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "autonomous team configuration changed; refresh and try again")
		return
	}
	var selectionDigest string
	if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_team_selection_digest($1)`, projectID).Scan(&selectionDigest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to calculate autonomous team selection digest")
		return
	}
	if err := projectorchestration.RecordApprovalTx(r.Context(), tx, projectorchestration.ApprovalEvent{
		WorkspaceID: workspaceID, ProjectID: projectID,
		IdempotencyKey: "team-confirm:" + uuidToString(projectID) + ":" + selectionDigest,
		SubjectType:    "team_draft", SubjectID: uuidToString(projectID), SubjectDigest: selectionDigest,
		Decision: "approved", ActorType: "human", ActorID: userUUID, ActorDisplay: uuidToString(userUUID),
		Rationale:      "Confirmed the configured autonomous team selection",
		SourceEndpoint: "/api/projects/:id/autonomous/team/confirm", Origin: "local",
		OriginRef: selectionsJSON,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record autonomous team approval")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit autonomous team approval")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"provisioning": true})
}

// StartProjectAutonomousPlanning is the explicit human gate between team
// provisioning and task creation. The Project Manager conversation happens in
// the dedicated leader session; this action is the user's approval to turn the
// agreed scope into the durable task plan.
func (h *Handler) StartProjectAutonomousPlanning(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ApprovedProjectDescription string `json:"approved_project_description"`
	}
	if r.Body != nil {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		if err := decoder.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid planning start request")
			return
		} else if err == nil {
			var trailing any
			if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
				writeError(w, http.StatusBadRequest, "invalid planning start request")
				return
			}
		}
	}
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
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if h.rejectTerminalProjectCancellation(w, r.Context(), workspaceID, projectID) {
		return
	}

	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start project task planning")
		return
	}
	defer tx.Rollback(r.Context())
	if err := requireAutonomousControlAdminTx(r.Context(), tx, workspaceID, userID); err != nil {
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return
	}
	if err := requireAutonomousProjectScopeTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	scopingLockKey := "project-autonomous-scoping:" + uuidToString(workspaceID) + ":" + uuidToString(projectID)
	if _, err := tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", scopingLockKey); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to lock project scoping state")
		return
	}
	var scopingStatus string
	if err := tx.QueryRow(r.Context(), `
		SELECT status FROM autonomous_project_scoping_state
		WHERE workspace_id=$1 AND project_id=$2
	`, workspaceID, projectID).Scan(&scopingStatus); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to check project scoping status")
		return
	}
	if scopingStatus == "processing" {
		writeErrorCode(w, http.StatusConflict, "project_scoping_processing", "wait for the Project Manager to finish the current scope turn before starting planning")
		return
	}
	var specificationApproved bool
	if err := tx.QueryRow(r.Context(), `
		SELECT COALESCE((
			SELECT autonomous_project_specification_approved(h.specification_revision_id)
			FROM autonomous_project_specification_head h
			WHERE h.workspace_id = $1 AND h.project_id = $2
		), FALSE)
	`, workspaceID, projectID).Scan(&specificationApproved); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify project specification approval")
		return
	}
	if !specificationApproved && req.ApprovedProjectDescription != "" {
		lockKey := "autonomous-project-specification:" + uuidToString(workspaceID) + ":" + uuidToString(projectID)
		if _, err := tx.Exec(r.Context(), "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", lockKey); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to lock project specification")
			return
		}
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE((
				SELECT autonomous_project_specification_approved(h.specification_revision_id)
				FROM autonomous_project_specification_head h
				WHERE h.workspace_id=$1 AND h.project_id=$2
			), FALSE)
		`, workspaceID, projectID).Scan(&specificationApproved); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to verify project specification approval")
			return
		}
		if !specificationApproved {
			var hasScopingDraft bool
			if err := tx.QueryRow(r.Context(), `
				SELECT EXISTS (
					SELECT 1 FROM autonomous_project_scoping_state
					WHERE workspace_id=$1 AND project_id=$2 AND draft_spec <> '{}'::jsonb
				)
			`, workspaceID, projectID).Scan(&hasScopingDraft); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to check project scoping draft")
				return
			}
			if hasScopingDraft {
				writeError(w, http.StatusConflict, "approve the conversational project scoping draft before starting planning")
				return
			}
		}
	}
	if !specificationApproved && req.ApprovedProjectDescription != "" {
		var title, currentDescription string
		if err := tx.QueryRow(r.Context(), `
			SELECT title, COALESCE(description, '')
			FROM project
			WHERE id=$1 AND workspace_id=$2
			FOR SHARE
		`, projectID, workspaceID).Scan(&title, &currentDescription); err != nil {
			writeError(w, http.StatusNotFound, "project not found")
			return
		}
		if currentDescription == "" || req.ApprovedProjectDescription != currentDescription {
			writeErrorCode(w, http.StatusConflict, "project_scope_changed", "project description changed; review the current scope before starting planning")
			return
		}
		var hasSpecificationHistory bool
		if err := tx.QueryRow(r.Context(), `
			SELECT EXISTS (
				SELECT 1 FROM autonomous_project_specification_revision
				WHERE workspace_id=$1 AND project_id=$2
			)
		`, workspaceID, projectID).Scan(&hasSpecificationHistory); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to verify project specification history")
			return
		}
		if hasSpecificationHistory {
			writeError(w, http.StatusConflict, "review the current project specification before starting planning")
			return
		}
		spec := projectorchestration.ProjectSpecification{
			Goal:    strings.TrimSpace(title),
			Summary: currentDescription,
			Requirements: []projectorchestration.SpecificationRequirement{{
				ID: "REQ-1", Text: currentDescription,
				Rationale: "Preserve the exact project scope reviewed and approved by the project owner.",
				Source:    "project_description",
			}},
			DefinitionOfDone: []string{"The approved project description and its acceptance expectations are satisfied."},
		}
		if err := projectorchestration.ValidateProjectSpecification(spec); err != nil {
			writeError(w, http.StatusConflict, "project description cannot be used as an approved specification")
			return
		}
		encoded, err := json.Marshal(spec)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to encode approved project specification")
			return
		}
		var revision int64
		if err := tx.QueryRow(r.Context(), `
			SELECT COALESCE(MAX(revision),0)+1
			FROM autonomous_project_specification_revision
			WHERE workspace_id=$1 AND project_id=$2
		`, workspaceID, projectID).Scan(&revision); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to allocate project specification revision")
			return
		}
		var revisionID pgtype.UUID
		if err := tx.QueryRow(r.Context(), `
			INSERT INTO autonomous_project_specification_revision (
				workspace_id,project_id,revision,source_kind,source_ref,goal,specification
			) VALUES ($1,$2,$3,'project_bootstrap','approved-project-description',$4,$5)
			RETURNING id
		`, workspaceID, projectID, revision, spec.Goal, encoded).Scan(&revisionID); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save approved project specification")
			return
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO autonomous_project_specification_head(workspace_id,project_id,specification_revision_id,revision)
			VALUES($1,$2,$3,$4)
			ON CONFLICT(workspace_id,project_id) DO UPDATE
			SET specification_revision_id=EXCLUDED.specification_revision_id,revision=EXCLUDED.revision,updated_at=now()
		`, workspaceID, projectID, revisionID, revision); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to activate approved project specification")
			return
		}
		var specificationDigest string
		if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_specification_digest($1)`, revisionID).Scan(&specificationDigest); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to calculate project specification digest")
			return
		}
		if err := projectorchestration.RecordApprovalTx(r.Context(), tx, projectorchestration.ApprovalEvent{
			WorkspaceID: workspaceID, ProjectID: projectID,
			IdempotencyKey: "specification:approved-project-description:" + uuidToString(projectID),
			SubjectType:    "specification_revision", SubjectID: uuidToString(revisionID),
			SubjectRevision: pgtype.Int8{Int64: revision, Valid: true}, SubjectDigest: specificationDigest,
			Decision: "approved", ActorType: "human", ActorID: userID, ActorDisplay: uuidToString(userID),
			Rationale:      "Approved the exact project description shown in the scope review",
			SourceEndpoint: "/api/projects/:id/autonomous/planning/start", Origin: "local",
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to record project specification approval")
			return
		}
		specificationApproved = true
	}
	if !specificationApproved {
		writeError(w, http.StatusConflict, "approve the current project specification before starting planning")
		return
	}
	var draftStatus string
	if err := tx.QueryRow(r.Context(), `
		SELECT status FROM autonomous_project_team_draft
		WHERE workspace_id=$1 AND project_id=$2
		FOR UPDATE
	`, workspaceID, projectID).Scan(&draftStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "project task planning is not ready or has already started")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to lock project task planning state")
		}
		return
	}
	if draftStatus != "applied" {
		writeError(w, http.StatusConflict, "project task planning is not ready or has already started")
		return
	}
	tag, err := tx.Exec(r.Context(), `
		UPDATE autonomous_project_team_draft
		SET continuation_started_at = now(),
		    continuation_completed_at = NULL,
		    updated_at = now()
		WHERE workspace_id = $1
		  AND project_id = $2
		  AND status = 'applied'
		  AND confirmed_at IS NOT NULL
		  AND continuation_started_at IS NULL
		  AND EXISTS (
			SELECT 1 FROM autonomous_project_specification_head h
			WHERE h.workspace_id = $1
			  AND h.project_id = $2
			  AND autonomous_project_specification_approved(h.specification_revision_id)
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM autonomous_project_control c
			WHERE c.workspace_id = $1
			  AND c.project_id = autonomous_project_team_draft.project_id
			  AND c.cancelled_at IS NOT NULL
		  )
	`, workspaceID, projectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start project task planning")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "project task planning is not ready or has already started")
		return
	}
	var selectionDigest string
	if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_team_selection_digest($1)`, projectID).Scan(&selectionDigest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to calculate planning scope digest")
		return
	}
	if err := projectorchestration.RecordApprovalTx(r.Context(), tx, projectorchestration.ApprovalEvent{
		WorkspaceID: workspaceID, ProjectID: projectID,
		IdempotencyKey: "planning-start:" + uuidToString(projectID) + ":" + selectionDigest,
		SubjectType:    "planning_start", SubjectID: uuidToString(projectID), SubjectDigest: selectionDigest,
		Decision: "approved", ActorType: "human", ActorID: userID, ActorDisplay: uuidToString(userID),
		Rationale:      "Started planning for the confirmed autonomous team selection",
		SourceEndpoint: "/api/projects/:id/autonomous/planning/start", Origin: "local",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record planning start approval")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit project planning start")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"planning": true})
}

func (h *Handler) ReplanProjectAutonomous(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userUUID, ok := h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if h.rejectTerminalProjectCancellation(w, r.Context(), workspaceID, projectID) {
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		INSERT INTO autonomous_project_control (
			project_id, workspace_id, replan_requested_at, replan_requested_by,
			replan_completed_at, last_error, updated_at
		)
		VALUES ($1, $2, now(), $3, NULL, NULL, now())
		ON CONFLICT (project_id) DO UPDATE
		SET workspace_id = EXCLUDED.workspace_id,
		    replan_requested_at = now(),
		    replan_requested_by = EXCLUDED.replan_requested_by,
		    replan_completed_at = NULL,
		    last_error = NULL,
		    updated_at = now()
		WHERE autonomous_project_control.cancelled_at IS NULL
	`, projectID, workspaceID, userUUID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to request autonomous team replan")
		return
	}
	if tag.RowsAffected() == 0 {
		writeErrorCode(w, http.StatusConflict, "autonomous_project_cancelled", "autonomous project execution has been permanently cancelled")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"requested": true})
}

func (h *Handler) RestartProjectAutonomousWorkflow(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	_, ok = h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{
		ID:          projectID,
		WorkspaceID: workspaceID,
	}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if h.rejectTerminalProjectCancellation(w, r.Context(), workspaceID, projectID) {
		return
	}
	if h.AutonomousWorkflowRestart == nil {
		writeError(w, http.StatusServiceUnavailable, "autonomous workflow runtime is unavailable")
		return
	}
	if err := h.AutonomousWorkflowRestart(r.Context(), workspaceID, projectID); err != nil {
		if errors.Is(err, projectorchestration.ErrPlanApprovalRequired) {
			writeErrorCode(w, http.StatusConflict, "plan_approval_required", "approve the current project plan before restarting work")
			return
		}
		slog.Warn("autonomous workflow restart failed",
			"workspace_id", uuidToString(workspaceID),
			"project_id", uuidToString(projectID),
			"error", err,
		)
		detail := err.Error()
		if len(detail) > 2000 {
			detail = detail[:2000]
		}
		if _, persistErr := h.DB.Exec(r.Context(), `
			INSERT INTO autonomous_project_control (
				project_id, workspace_id, last_error, updated_at
			)
			VALUES ($1, $2, $3, now())
			ON CONFLICT (project_id) DO UPDATE
			SET workspace_id = EXCLUDED.workspace_id,
			    last_error = EXCLUDED.last_error,
			    updated_at = now()
		`, projectID, workspaceID, detail); persistErr != nil {
			slog.Warn("failed to persist autonomous repair error",
				"workspace_id", uuidToString(workspaceID),
				"project_id", uuidToString(projectID),
				"error", persistErr,
			)
		}
		code, message := autonomousRepairFailureCode(err)
		writeErrorCode(w, http.StatusInternalServerError, code, message)
		return
	}
	_, _ = h.DB.Exec(r.Context(), `
		UPDATE autonomous_project_control
		SET last_error = NULL, updated_at = now()
		WHERE project_id = $1 AND workspace_id = $2
	`, projectID, workspaceID)
	writeJSON(w, http.StatusOK, map[string]any{"restarted": true})
}

func autonomousRepairFailureCode(err error) (string, string) {
	if err == nil {
		return "autonomous_repair_failed", "autonomous project repair failed"
	}
	message := err.Error()
	switch {
	case strings.Contains(message, "repair autonomous project ownership before restart"):
		return "autonomous_repair_ownership_failed", "repair could not reconcile stale project-plan ownership"
	case strings.Contains(message, "release expired autonomous workflow action leases"):
		return "autonomous_repair_action_lease_failed", "repair could not release an expired workflow action"
	case strings.Contains(message, "query project workflows for restart"):
		return "autonomous_repair_workflow_state_failed", "repair could not read the project's workflow state"
	case strings.Contains(message, "query unstarted project workflows for restart"):
		return "autonomous_repair_unstarted_state_failed", "repair could not inspect project issues that have no workflow run"
	case strings.Contains(message, "refresh project readiness after restart"):
		return "autonomous_repair_readiness_failed", "repair could not recompute project dependency readiness"
	case strings.Contains(message, "resume project scheduling after restart"):
		return "autonomous_repair_scheduling_failed", "repair could not resume the project scheduler"
	default:
		return "autonomous_repair_failed", "autonomous project repair failed"
	}
}

func (h *Handler) RetryProjectAutonomousAction(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	actionID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "actionId"), "action id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	if _, ok := h.requireAutonomousControlAdmin(w, r, workspaceID); !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if h.rejectTerminalProjectCancellation(w, r.Context(), workspaceID, projectID) {
		return
	}
	tag, err := h.DB.Exec(r.Context(), `
		UPDATE autonomous_workflow_action a
		SET status = 'pending',
		    attempts = 0,
		    available_at = now(),
		    lease_token = NULL,
		    lease_expires_at = NULL,
		    last_error = NULL,
		    updated_at = now()
		FROM autonomous_workflow_run wr
		WHERE a.id = $1
		  AND a.run_id = wr.id
		  AND wr.project_id = $2
		  AND wr.workspace_id = $3
		  AND a.status = 'failed'
		  AND NOT EXISTS (
			SELECT 1 FROM autonomous_project_control c
			WHERE c.workspace_id = $3 AND c.project_id = $2 AND c.cancelled_at IS NOT NULL
		  )
	`, actionID, projectID, workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retry autonomous action")
		return
	}
	if tag.RowsAffected() == 0 {
		if h.rejectTerminalProjectCancellation(w, r.Context(), workspaceID, projectID) {
			return
		}
		writeError(w, http.StatusNotFound, "failed autonomous action not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"retried": true})
}

type productionReleaseApprovalContext struct {
	ApprovalScope     string `json:"approval_scope"`
	WorkspaceID       string `json:"workspace_id"`
	ProjectID         string `json:"project_id"`
	PlanID            string `json:"plan_id"`
	PlanRevision      int64  `json:"plan_revision"`
	NodeID            string `json:"node_id"`
	NodeKey           string `json:"node_key"`
	TargetEnvironment string `json:"target_environment"`
	ManifestID        string `json:"manifest_id"`
	ManifestDigest    string `json:"manifest_digest"`
}

func (h *Handler) ResolveProjectAutonomousEscalation(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	escalationID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "escalationId"), "escalation id")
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

	var req struct {
		Decision string `json:"decision"`
		Note     string `json:"note,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid escalation resolution")
		return
	}
	req.Decision = strings.ToLower(strings.TrimSpace(req.Decision))
	if req.Decision != "approved" && req.Decision != "rejected" {
		writeError(w, http.StatusBadRequest, "decision must be approved or rejected")
		return
	}
	rationale := strings.TrimSpace(req.Note)
	if rationale == "" {
		if req.Decision == "rejected" {
			rationale = "Rejected the requested escalation scope after review"
		} else {
			rationale = "Approved the current escalation scope after review"
		}
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start escalation resolution")
		return
	}
	defer tx.Rollback(r.Context())
	if err := requireAutonomousControlAdminTx(r.Context(), tx, workspaceID, userID); err != nil {
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return
	}
	if err := requireAutonomousProjectScopeTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	var contextJSON []byte
	var escalationPlanID, escalationNodeID pgtype.UUID
	if err := tx.QueryRow(r.Context(), `
		SELECT context, plan_id, node_id
		FROM autonomous_project_escalation
		WHERE id=$1 AND workspace_id=$2 AND project_id=$3
		  AND category='approval_required' AND status IN ('open','acknowledged')
		FOR UPDATE
	`, escalationID, workspaceID, projectID).Scan(&contextJSON, &escalationPlanID, &escalationNodeID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "open approval escalation not found")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to load approval scope")
		}
		return
	}
	var scope productionReleaseApprovalContext
	if err := json.Unmarshal(contextJSON, &scope); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decode approval scope")
		return
	}
	productionScoped := scope.ApprovalScope == "production_release"
	resolutionFields := map[string]any{
		"decision":    req.Decision,
		"note":        rationale,
		"resolved_by": uuidToString(userID),
	}
	var tag pgconn.CommandTag
	var subjectDigest string
	subjectRevision := pgtype.Int8{}
	if productionScoped {
		planID, planErr := util.ParseUUID(scope.PlanID)
		nodeID, nodeErr := util.ParseUUID(scope.NodeID)
		manifestID, manifestErr := util.ParseUUID(scope.ManifestID)
		if scope.WorkspaceID != uuidToString(workspaceID) || scope.ProjectID != uuidToString(projectID) ||
			planErr != nil || nodeErr != nil || manifestErr != nil ||
			!escalationPlanID.Valid || !escalationNodeID.Valid ||
			util.UUIDToString(escalationPlanID) != scope.PlanID || util.UUIDToString(escalationNodeID) != scope.NodeID ||
			scope.PlanRevision <= 0 || scope.NodeKey == "" || scope.TargetEnvironment != "production" ||
			len(scope.ManifestDigest) != 64 || strings.ToLower(scope.ManifestDigest) != scope.ManifestDigest {
			writeError(w, http.StatusConflict, "production approval scope is incomplete or stale")
			return
		}
		if _, err := hex.DecodeString(scope.ManifestDigest); err != nil {
			writeError(w, http.StatusConflict, "production approval manifest digest is invalid")
			return
		}
		var current bool
		if err := tx.QueryRow(r.Context(), `
			SELECT EXISTS (
				SELECT 1
				FROM autonomous_project_plan p
				JOIN autonomous_project_plan_node n
				  ON n.plan_id=p.id AND n.workspace_id=p.workspace_id AND n.project_id=p.project_id
				JOIN autonomous_project_release_manifest m
				  ON m.manifest_id=p.release_manifest_id AND m.manifest_digest=p.release_manifest_digest
				 AND m.workspace_id=p.workspace_id AND m.project_id=p.project_id AND m.plan_id=p.id
				WHERE p.id=$1 AND p.workspace_id=$2 AND p.project_id=$3
				  AND p.revision=$4 AND p.status IN ('active','blocked')
				  AND n.id=$5 AND n.node_key=$6 AND n.status='blocked'
				  AND p.release_manifest_id=$7 AND p.release_manifest_digest=$8
				  AND m.environment='production' AND m.manifest_id=$7 AND m.manifest_digest=$8
				FOR UPDATE OF p,n,m
			)
		`, planID, workspaceID, projectID, scope.PlanRevision, nodeID, scope.NodeKey, manifestID, scope.ManifestDigest).Scan(&current); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to verify current production release scope")
			return
		}
		if !current {
			writeError(w, http.StatusConflict, "production approval no longer matches the active manifest")
			return
		}
		subjectDigest = scope.ManifestDigest
		subjectRevision = pgtype.Int8{Int64: scope.PlanRevision, Valid: true}
		resolutionFields["approval_scope"] = scope.ApprovalScope
		resolutionFields["workspace_id"] = scope.WorkspaceID
		resolutionFields["project_id"] = scope.ProjectID
		resolutionFields["plan_id"] = scope.PlanID
		resolutionFields["plan_revision"] = scope.PlanRevision
		resolutionFields["node_id"] = scope.NodeID
		resolutionFields["target_environment"] = scope.TargetEnvironment
		resolutionFields["manifest_id"] = scope.ManifestID
		resolutionFields["manifest_digest"] = scope.ManifestDigest
		resolution, marshalErr := json.Marshal(resolutionFields)
		if marshalErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to encode production approval")
			return
		}
		tag, err = tx.Exec(r.Context(), `
			UPDATE autonomous_project_escalation
			SET status='resolved', resolution=$4, resolved_at=now()
			WHERE id=$1 AND workspace_id=$2 AND project_id=$3
			  AND category='approval_required' AND status IN ('open','acknowledged')
			  AND plan_id=$5 AND node_id=$6 AND context=$7::jsonb
			  AND EXISTS (
				SELECT 1
				FROM autonomous_project_plan p
				JOIN autonomous_project_plan_node n
				  ON n.plan_id=p.id AND n.workspace_id=p.workspace_id AND n.project_id=p.project_id
				JOIN autonomous_project_release_manifest m
				  ON m.manifest_id=p.release_manifest_id AND m.manifest_digest=p.release_manifest_digest
				WHERE p.id=$5 AND p.workspace_id=$2 AND p.project_id=$3 AND p.revision=$8
				  AND p.status IN ('active','blocked') AND p.release_manifest_id=$9 AND p.release_manifest_digest=$10
				  AND n.id=$6 AND n.node_key=$11 AND n.status='blocked'
				  AND m.environment='production' AND m.manifest_id=$9 AND m.manifest_digest=$10
			)
		`, escalationID, workspaceID, projectID, resolution, planID, nodeID, contextJSON,
			scope.PlanRevision, manifestID, scope.ManifestDigest, scope.NodeKey)
	} else {
		if err := tx.QueryRow(r.Context(), `
			SELECT encode(digest(convert_to(context::text, 'UTF8'), 'sha256'), 'hex')
			FROM autonomous_project_escalation
			WHERE id=$1 AND workspace_id=$2 AND project_id=$3
		`, escalationID, workspaceID, projectID).Scan(&subjectDigest); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to calculate escalation scope digest")
			return
		}
		resolution, marshalErr := json.Marshal(resolutionFields)
		if marshalErr != nil {
			writeError(w, http.StatusInternalServerError, "failed to encode escalation resolution")
			return
		}
		tag, err = tx.Exec(r.Context(), `
		UPDATE autonomous_project_escalation
		SET status = 'resolved',
		    resolution = $4,
		    resolved_at = now()
		WHERE id = $1
		  AND workspace_id = $2
		  AND project_id = $3
		  AND category = 'approval_required'
		  AND status IN ('open', 'acknowledged')
	`, escalationID, workspaceID, projectID, resolution)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to resolve autonomous escalation")
		return
	}
	if tag.RowsAffected() == 0 {
		if productionScoped {
			writeError(w, http.StatusConflict, "production approval scope changed before it could be recorded")
		} else {
			writeError(w, http.StatusNotFound, "open approval escalation not found")
		}
		return
	}
	if err := projectorchestration.RecordApprovalTx(r.Context(), tx, projectorchestration.ApprovalEvent{
		WorkspaceID: workspaceID, ProjectID: projectID,
		IdempotencyKey: "escalation-resolution:" + uuidToString(escalationID),
		SubjectType:    "escalation", SubjectID: uuidToString(escalationID), SubjectRevision: subjectRevision, SubjectDigest: subjectDigest,
		Decision: req.Decision, ActorType: "human", ActorID: userID, ActorDisplay: uuidToString(userID),
		Rationale: rationale, SourceEndpoint: "/api/projects/:id/autonomous/escalations/:escalationId/resolve", Origin: "local",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record escalation resolution")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit escalation resolution")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resolved": true, "decision": req.Decision, "approval_scope": scope.ApprovalScope})
}

func (h *Handler) ApproveProjectAutonomousPlan(w http.ResponseWriter, r *http.Request) {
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
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	var req struct {
		PlanDigest string `json:"plan_digest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid plan approval request")
		return
	}
	if len(req.PlanDigest) != 64 || strings.ToLower(req.PlanDigest) != req.PlanDigest {
		writeError(w, http.StatusBadRequest, "plan_digest must be a lowercase SHA-256 digest")
		return
	}
	if _, err := hex.DecodeString(req.PlanDigest); err != nil {
		writeError(w, http.StatusBadRequest, "plan_digest must be a lowercase SHA-256 digest")
		return
	}
	if h.TxStarter == nil {
		writeError(w, http.StatusServiceUnavailable, "plan approval is unavailable")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to begin plan approval")
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	approved, err := projectorchestration.ApprovePlanTx(
		r.Context(), tx, workspaceID, projectID, req.PlanDigest, uuidToString(userID),
	)
	if err != nil {
		if errors.Is(err, projectorchestration.ErrStaleDocumentPlanBase) {
			writeError(w, http.StatusConflict, "document plan changed while awaiting approval; refresh and stage a new revision")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to approve autonomous project plan")
		return
	}
	if !approved {
		writeError(w, http.StatusConflict, "plan changed or is no longer awaiting this digest")
		return
	}
	if err := adoptApprovedPlanDocSyncBaselineTx(r.Context(), tx, workspaceID, projectID, req.PlanDigest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to adopt approved task document baseline")
		return
	}
	if err := projectorchestration.EnqueueCanonicalDocRenderTx(r.Context(), tx, workspaceID, projectID,
		"plan-approved:"+req.PlanDigest, map[string]any{"plan_digest": req.PlanDigest}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to queue canonical project documents")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit plan approval")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"approved": true, "plan_digest": req.PlanDigest, "status": "active"})
}

type projectLeaderChatResponse struct {
	Session    db.ChatSession `json:"session"`
	Leader     map[string]any `json:"leader"`
	CanChat    bool           `json:"can_chat"`
	CanApprove bool           `json:"can_approve"`
}

func (h *Handler) GetProjectLeaderChat(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	creatorID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}
	if _, err := h.Queries.GetMemberByUserAndWorkspace(r.Context(), db.GetMemberByUserAndWorkspaceParams{UserID: creatorID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusForbidden, "workspace member required")
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if h.ProjectLeaderSession == nil {
		writeError(w, http.StatusServiceUnavailable, "project leader runtime is unavailable")
		return
	}
	session, leader, err := h.ProjectLeaderSession(r.Context(), workspaceID, projectID, creatorID)
	if err != nil {
		slog.Warn("ensure project leader chat failed", "project_id", uuidToString(projectID), "error", err)
		writeError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	canApprove := false
	if member, memberErr := h.Queries.GetMemberByUserAndWorkspace(r.Context(), db.GetMemberByUserAndWorkspaceParams{UserID: creatorID, WorkspaceID: workspaceID}); memberErr == nil {
		canApprove = member.Role == "owner" || member.Role == "admin"
	}
	writeJSON(w, http.StatusOK, projectLeaderChatResponse{Session: session, Leader: map[string]any{"id": uuidToString(leader.ID), "name": leader.Name, "status": leader.Status, "runtime_id": uuidToString(leader.RuntimeID), "model": leader.Model.String}, CanChat: true, CanApprove: canApprove})
}

func (h *Handler) ListProjectLeaderChanges(w http.ResponseWriter, r *http.Request) {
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
	limit := 20
	rows, err := h.DB.Query(r.Context(), `SELECT id,state,request_text,proposal,impact,base_plan_id,applied_plan_id,error,created_at,updated_at FROM autonomous_project_change_request WHERE workspace_id=$1 AND project_id=$2 AND source='project_director' ORDER BY created_at DESC LIMIT $3`, workspaceID, projectID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load project leader changes")
		return
	}
	defer rows.Close()
	items := make([]map[string]any, 0)
	for rows.Next() {
		var id pgtype.UUID
		var state, requestText string
		var proposal, impact []byte
		var basePlan, appliedPlan pgtype.UUID
		var errorText pgtype.Text
		var created, updated pgtype.Timestamptz
		if err := rows.Scan(&id, &state, &requestText, &proposal, &impact, &basePlan, &appliedPlan, &errorText, &created, &updated); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode project leader change")
			return
		}
		items = append(items, map[string]any{"id": uuidToString(id), "state": state, "request_text": requestText, "proposal": json.RawMessage(proposal), "impact": json.RawMessage(impact), "base_plan_id": uuidToString(basePlan), "applied_plan_id": uuidToString(appliedPlan), "error": errorText.String, "created_at": created.Time.UTC().Format(time.RFC3339Nano), "updated_at": updated.Time.UTC().Format(time.RFC3339Nano)})
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list project leader changes")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) ApproveProjectLeaderChange(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	changeID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "changeRequestId"), "change request id")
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
	if h.ProjectLeaderApprove == nil {
		writeError(w, http.StatusServiceUnavailable, "project leader runtime is unavailable")
		return
	}
	var req struct {
		IdempotencyKey string `json:"idempotency_key"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid approval request")
			return
		}
	}
	if err := h.ProjectLeaderApprove(r.Context(), workspaceID, projectID, changeID, userID, req.IdempotencyKey); err != nil {
		status := http.StatusInternalServerError
		if strings.Contains(strings.ToLower(err.Error()), "stale") || strings.Contains(strings.ToLower(err.Error()), "cannot") {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"change_request_id": uuidToString(changeID), "queued": true})
}

func (h *Handler) RejectProjectLeaderChange(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	changeID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "changeRequestId"), "change request id")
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
	var req struct {
		Reason string `json:"reason,omitempty"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid rejection request")
			return
		}
	}
	rationale := strings.TrimSpace(req.Reason)
	if rationale == "" {
		rationale = "Rejected by the project administrator after reviewing the change proposal"
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reject project leader change")
		return
	}
	defer tx.Rollback(r.Context())
	if err := requireAutonomousControlAdminTx(r.Context(), tx, workspaceID, userID); err != nil {
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return
	}
	if err := requireAutonomousProjectScopeTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if _, err := tx.Exec(r.Context(), `SELECT set_config('multica.approval_actor_type','human',true),set_config('multica.approval_actor_ref',$1,true)`, uuidToString(userID)); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to set change approval actor")
		return
	}
	var state string
	if err := tx.QueryRow(r.Context(), `
		SELECT state FROM autonomous_project_change_request
		WHERE id=$1 AND workspace_id=$2 AND project_id=$3 AND source='project_director'
		FOR UPDATE
	`, changeID, workspaceID, projectID).Scan(&state); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "change request not found")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to lock project leader change")
		}
		return
	}
	if state != "approval_required" {
		writeError(w, http.StatusConflict, "change request is not awaiting approval")
		return
	}
	tag, err := tx.Exec(r.Context(), `UPDATE autonomous_project_change_request SET state='rejected',error=$4,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND project_id=$3 AND source='project_director' AND state='approval_required'`, changeID, workspaceID, projectID, rationale)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reject project leader change")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusConflict, "change request is not awaiting approval")
		return
	}
	var proposalDigest string
	if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_change_proposal_digest($1)`, changeID).Scan(&proposalDigest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to calculate change proposal digest")
		return
	}
	if err := projectorchestration.RecordApprovalTx(r.Context(), tx, projectorchestration.ApprovalEvent{
		WorkspaceID: workspaceID, ProjectID: projectID,
		IdempotencyKey: "change-request-reject:" + uuidToString(changeID),
		SubjectType:    "change_request", SubjectID: uuidToString(changeID), SubjectDigest: proposalDigest,
		Decision: "rejected", ActorType: "human", ActorID: userID, ActorDisplay: uuidToString(userID),
		Rationale: rationale, SourceEndpoint: "/api/projects/:id/autonomous/change-requests/:changeRequestId/reject", Origin: "local",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record change request rejection")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit change request rejection")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rejected": true})
}

type projectSpecificationApprovalTarget struct {
	changeRequestID pgtype.UUID
	revisionID      pgtype.UUID
	revision        int64
	digest          string
}

func loadProjectSpecificationApprovalTargetTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID, changeRequestID pgtype.UUID) (projectSpecificationApprovalTarget, string, bool, error) {
	var target projectSpecificationApprovalTarget
	var state, requestType, source, requestKey string
	var revisionID pgtype.UUID
	var revision pgtype.Int8
	var sourceKind, sourceRef pgtype.Text
	var proposalMatches bool
	err := tx.QueryRow(ctx, `
		SELECT c.state,c.request_type,c.source,c.request_key,
		       r.id,r.revision,r.source_kind,r.source_ref,
		       c.request_key='project-leader-specification:'||c.source_ref
		         AND c.proposal ? 'specification'
		         AND c.proposal->>'proposal_id'=c.source_ref
		FROM autonomous_project_change_request c
		LEFT JOIN autonomous_project_specification_revision r
		  ON r.id=c.proposed_specification_revision_id
		 AND r.workspace_id=c.workspace_id AND r.project_id=c.project_id
		WHERE c.id=$1 AND c.workspace_id=$2 AND c.project_id=$3
		FOR UPDATE OF c
	`, changeRequestID, workspaceID, projectID).Scan(&state, &requestType, &source, &requestKey, &revisionID, &revision, &sourceKind, &sourceRef, &proposalMatches)
	if err != nil {
		return projectSpecificationApprovalTarget{}, "", false, err
	}
	eligible := source == "project_director" && requestType == "requirement_change" &&
		strings.HasPrefix(requestKey, "project-leader-specification:") && proposalMatches && revisionID.Valid && revision.Valid &&
		sourceKind.Valid && sourceKind.String == "change_request" && sourceRef.Valid &&
		sourceRef.String == uuidToString(changeRequestID)
	if !eligible {
		return projectSpecificationApprovalTarget{}, state, false, nil
	}
	target.revisionID = revisionID
	target.revision = revision.Int64
	if err := tx.QueryRow(ctx, `SELECT autonomous_project_specification_digest($1)`, revisionID).Scan(&target.digest); err != nil {
		return projectSpecificationApprovalTarget{}, state, false, err
	}
	return target, state, true, nil
}

func validProjectSpecificationDigest(digest string) bool {
	if len(digest) != 64 || strings.ToLower(digest) != digest {
		return false
	}
	_, err := hex.DecodeString(digest)
	return err == nil
}

func beginProjectSpecificationApprovalTx(w http.ResponseWriter, r *http.Request, h *Handler, workspaceID, projectID, userID pgtype.UUID) (pgx.Tx, bool) {
	if h.TxStarter == nil {
		writeError(w, http.StatusServiceUnavailable, "specification approval is unavailable")
		return nil, false
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to begin specification approval")
		return nil, false
	}
	if err := requireAutonomousControlAdminTx(r.Context(), tx, workspaceID, userID); err != nil {
		_ = tx.Rollback(r.Context())
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return nil, false
	}
	if err := requireAutonomousProjectScopeTx(r.Context(), tx, workspaceID, projectID); err != nil {
		_ = tx.Rollback(r.Context())
		writeError(w, http.StatusNotFound, "project not found")
		return nil, false
	}
	if _, err := tx.Exec(r.Context(), `SELECT set_config('multica.approval_actor_type','human',true),set_config('multica.approval_actor_ref',$1,true)`, uuidToString(userID)); err != nil {
		_ = tx.Rollback(r.Context())
		writeError(w, http.StatusInternalServerError, "failed to set specification approval actor")
		return nil, false
	}
	return tx, true
}

// ApproveProjectSpecification activates only a local Project Manager
// specification proposal after the administrator confirms its exact digest.
func (h *Handler) ApproveProjectSpecification(w http.ResponseWriter, r *http.Request) {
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
	var req struct {
		ChangeRequestID     string `json:"change_request_id"`
		SpecificationDigest string `json:"specification_digest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid specification approval request")
		return
	}
	changeRequestID, ok := parseUUIDOrBadRequest(w, req.ChangeRequestID, "change request id")
	if !ok {
		return
	}
	if !validProjectSpecificationDigest(req.SpecificationDigest) {
		writeError(w, http.StatusBadRequest, "specification_digest must be a lowercase SHA-256 digest")
		return
	}
	tx, ok := beginProjectSpecificationApprovalTx(w, r, h, workspaceID, projectID, userID)
	if !ok {
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	lockKey := "autonomous-project-specification:" + uuidToString(workspaceID) + ":" + uuidToString(projectID)
	if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to lock project specification")
		return
	}
	target, state, eligible, err := loadProjectSpecificationApprovalTargetTx(r.Context(), tx, workspaceID, projectID, changeRequestID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "specification proposal not found")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to load specification proposal")
		}
		return
	}
	if !eligible {
		writeError(w, http.StatusNotFound, "local specification proposal not found")
		return
	}
	if state != "approval_required" {
		writeError(w, http.StatusConflict, "specification proposal is not awaiting approval")
		return
	}
	if target.digest != req.SpecificationDigest {
		writeError(w, http.StatusConflict, "specification changed; review the current digest")
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE autonomous_project_change_request SET state='approved',error=NULL,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND project_id=$3 AND state='approval_required'`, changeRequestID, workspaceID, projectID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to approve specification proposal")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO autonomous_project_specification_head(workspace_id,project_id,specification_revision_id,revision)
		VALUES($1,$2,$3,$4)
		ON CONFLICT(workspace_id,project_id) DO UPDATE SET
		  specification_revision_id=EXCLUDED.specification_revision_id,
		  revision=EXCLUDED.revision,updated_at=now()
	`, workspaceID, projectID, target.revisionID, target.revision); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to activate project specification")
		return
	}
	if err := projectorchestration.RecordApprovalTx(r.Context(), tx, projectorchestration.ApprovalEvent{
		WorkspaceID: workspaceID, ProjectID: projectID,
		IdempotencyKey: "project-spec-approve:" + uuidToString(changeRequestID),
		SubjectType:    "specification_revision", SubjectID: uuidToString(target.revisionID),
		SubjectRevision: pgtype.Int8{Int64: target.revision, Valid: true}, SubjectDigest: target.digest,
		Decision: "approved", ActorType: "human", ActorID: userID, ActorDisplay: uuidToString(userID),
		Rationale:      "Approved the exact reviewed specification digest",
		SourceEndpoint: "/api/projects/:id/autonomous/spec/approve", Origin: "local",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record specification approval")
		return
	}
	if err := adoptApprovedSpecificationDocSyncBaselineTx(r.Context(), tx, workspaceID, projectID, changeRequestID, target.revision); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to adopt approved specification document baseline")
		return
	}
	if err := projectorchestration.EnqueueCanonicalDocRenderTx(r.Context(), tx, workspaceID, projectID,
		"spec-approved:"+target.digest, map[string]any{"specification_digest": target.digest, "revision": target.revision}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to queue canonical project documents")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit specification approval")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"approved": true, "change_request_id": uuidToString(changeRequestID),
		"specification_revision_id": uuidToString(target.revisionID),
		"specification_revision":    target.revision, "specification_digest": target.digest,
	})
}

// RejectProjectSpecification records the administrator's reason and delivers
// it to the Project Manager session as part of the same transaction.
func (h *Handler) RejectProjectSpecification(w http.ResponseWriter, r *http.Request) {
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
	var req struct {
		ChangeRequestID     string `json:"change_request_id"`
		SpecificationDigest string `json:"specification_digest"`
		Reason              string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid specification rejection request")
		return
	}
	changeRequestID, ok := parseUUIDOrBadRequest(w, req.ChangeRequestID, "change request id")
	if !ok {
		return
	}
	if !validProjectSpecificationDigest(req.SpecificationDigest) {
		writeError(w, http.StatusBadRequest, "specification_digest must be a lowercase SHA-256 digest")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		writeError(w, http.StatusBadRequest, "reason is required")
		return
	}
	tx, ok := beginProjectSpecificationApprovalTx(w, r, h, workspaceID, projectID, userID)
	if !ok {
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	target, state, eligible, err := loadProjectSpecificationApprovalTargetTx(r.Context(), tx, workspaceID, projectID, changeRequestID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "specification proposal not found")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to load specification proposal")
		}
		return
	}
	if !eligible {
		writeError(w, http.StatusNotFound, "local specification proposal not found")
		return
	}
	if state != "approval_required" {
		writeError(w, http.StatusConflict, "specification proposal is not awaiting approval")
		return
	}
	if target.digest != req.SpecificationDigest {
		writeError(w, http.StatusConflict, "specification changed; review the current digest")
		return
	}
	var sessionID pgtype.UUID
	if err := tx.QueryRow(r.Context(), `
		SELECT id FROM chat_session
		WHERE workspace_id=$1 AND project_id=$2 AND session_kind='autonomous_project_leader' AND status='active'
		ORDER BY created_at DESC,id DESC LIMIT 1 FOR UPDATE
	`, workspaceID, projectID).Scan(&sessionID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "project manager session is unavailable")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to load project manager session")
		}
		return
	}
	if _, err := tx.Exec(r.Context(), `UPDATE autonomous_project_change_request SET state='rejected',error=$4,updated_at=now() WHERE id=$1 AND workspace_id=$2 AND project_id=$3 AND state='approval_required'`, changeRequestID, workspaceID, projectID, reason); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reject specification proposal")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO chat_message (chat_session_id,role,content,message_kind)
		VALUES ($1,'user',$2,'message')
	`, sessionID, "System notification: Your project specification proposal was rejected by a workspace administrator. Reason: "+reason); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to deliver rejection to project manager")
		return
	}
	if err := projectorchestration.RecordApprovalTx(r.Context(), tx, projectorchestration.ApprovalEvent{
		WorkspaceID: workspaceID, ProjectID: projectID,
		IdempotencyKey: "project-spec-reject:" + uuidToString(changeRequestID),
		SubjectType:    "specification_revision", SubjectID: uuidToString(target.revisionID),
		SubjectRevision: pgtype.Int8{Int64: target.revision, Valid: true}, SubjectDigest: target.digest,
		Decision: "rejected", ActorType: "human", ActorID: userID, ActorDisplay: uuidToString(userID),
		Rationale: reason, SourceEndpoint: "/api/projects/:id/autonomous/spec/reject", Origin: "local",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record specification rejection")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit specification rejection")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"rejected": true, "change_request_id": uuidToString(changeRequestID),
		"specification_revision_id": uuidToString(target.revisionID),
		"specification_revision":    target.revision, "specification_digest": target.digest,
	})
}

func (h *Handler) UpdateProjectAutonomousTeamDraft(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userUUID, ok := h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	var req struct {
		Plan teamprovision.Plan `json:"plan"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid autonomous team draft")
		return
	}
	if err := teamprovision.ValidatePlan(req.Plan); err != nil {
		writeError(w, http.StatusBadRequest, "team requires a project manager, an engineering role, and an independent verification role")
		return
	}
	planJSON, err := json.Marshal(req.Plan)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid autonomous team draft")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update autonomous team draft")
		return
	}
	defer tx.Rollback(r.Context())
	if err := requireAutonomousControlAdminTx(r.Context(), tx, workspaceID, userUUID); err != nil {
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return
	}
	if err := requireAutonomousProjectScopeTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	var status string
	if err := tx.QueryRow(r.Context(), `
		SELECT status FROM autonomous_project_team_draft
		WHERE workspace_id = $1 AND project_id = $2 FOR UPDATE
	`, workspaceID, projectID).Scan(&status); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusNotFound, "autonomous team draft not found")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to lock autonomous team draft")
		}
		return
	}
	if status != "awaiting_configuration" {
		writeError(w, http.StatusConflict, "autonomous team draft is no longer editable")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		UPDATE autonomous_project_team_draft
		SET plan = $3, selections = '{}'::jsonb, updated_at = now()
		WHERE workspace_id = $1 AND project_id = $2 AND status = 'awaiting_configuration'
	`, workspaceID, projectID, planJSON); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save autonomous team draft")
		return
	}
	var digest string
	if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_team_selection_digest($1)`, projectID).Scan(&digest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to calculate autonomous team selection digest")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit autonomous team draft")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan": req.Plan, "selection_digest": digest})
}

func (h *Handler) UpdateProjectAutonomousPlanDraft(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userUUID, ok := h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	if _, err := h.Queries.GetProjectInWorkspace(r.Context(), db.GetProjectInWorkspaceParams{ID: projectID, WorkspaceID: workspaceID}); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	var req struct {
		PlanDigest string                          `json:"plan_digest"`
		Nodes      []projectorchestration.NodeSpec `json:"nodes"`
		Edges      []projectorchestration.EdgeSpec `json:"edges"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil || len(req.PlanDigest) != 64 {
		writeError(w, http.StatusBadRequest, "plan_digest, nodes, and edges are required")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update autonomous project plan")
		return
	}
	defer tx.Rollback(r.Context())
	if err := requireAutonomousControlAdminTx(r.Context(), tx, workspaceID, userUUID); err != nil {
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return
	}
	if err := requireAutonomousProjectScopeTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	var planID pgtype.UUID
	var revision int64
	var goal, status, currentDigest string
	var specificationJSON, policyJSON []byte
	var specRevisionID pgtype.UUID
	var approvedAt pgtype.Timestamptz
	err = tx.QueryRow(r.Context(), `
		SELECT id, revision, goal, status, plan_digest, specification, policy,
		       specification_revision_id, approved_at
		FROM autonomous_project_plan
		WHERE workspace_id = $1 AND project_id = $2
		ORDER BY revision DESC LIMIT 1 FOR UPDATE
	`, workspaceID, projectID).Scan(
		&planID, &revision, &goal, &status, &currentDigest, &specificationJSON,
		&policyJSON, &specRevisionID, &approvedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "autonomous project plan not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to lock autonomous project plan")
		return
	}
	if status != "awaiting_approval" || approvedAt.Valid {
		writeError(w, http.StatusConflict, "autonomous project plan is no longer editable")
		return
	}
	var canonicalDigest string
	if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_plan_digest($1)`, planID).Scan(&canonicalDigest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to calculate current plan digest")
		return
	}
	if req.PlanDigest != currentDigest || currentDigest != canonicalDigest {
		writeError(w, http.StatusConflict, "autonomous project plan changed; refresh and try again")
		return
	}
	var spec projectorchestration.Specification
	var policy projectorchestration.Policy
	if err := json.Unmarshal(specificationJSON, &spec); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decode autonomous project specification")
		return
	}
	if err := json.Unmarshal(policyJSON, &policy); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decode autonomous project policy")
		return
	}
	plan := projectorchestration.Plan{
		Version: projectorchestration.CurrentPlanVersion, Goal: goal, Specification: spec,
		Policy: policy, Nodes: req.Nodes, Edges: req.Edges,
		SpecificationRevisionID: uuidToString(specRevisionID),
	}
	if err := projectorchestration.ValidatePlan(plan, projectorchestration.DefaultMaxNodes); err != nil {
		writeError(w, http.StatusBadRequest, "invalid autonomous project plan")
		return
	}
	if err := projectorchestration.ValidateRequirementCoverage(plan); err != nil {
		writeError(w, http.StatusBadRequest, "plan must cover each requirement with implementation and verification tasks")
		return
	}
	var hasMaterializedNodes bool
	if err := tx.QueryRow(r.Context(), `
		SELECT EXISTS (
			SELECT 1 FROM autonomous_project_plan_node
			WHERE plan_id = $1 AND (status <> 'pending' OR materialized_issue_id IS NOT NULL)
		)
	`, planID).Scan(&hasMaterializedNodes); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify autonomous project plan is still a draft")
		return
	}
	if hasMaterializedNodes {
		writeError(w, http.StatusConflict, "autonomous project plan contains started or materialized tasks")
		return
	}
	if _, err := tx.Exec(r.Context(), `DELETE FROM autonomous_project_plan_edge WHERE plan_id = $1`, planID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to replace autonomous project dependencies")
		return
	}
	if _, err := tx.Exec(r.Context(), `DELETE FROM autonomous_project_plan_node WHERE plan_id = $1`, planID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to replace autonomous project tasks")
		return
	}
	for _, node := range plan.Nodes {
		capabilities, _ := json.Marshal(node.RequiredCapabilities)
		criteria, _ := json.Marshal(node.AcceptanceCriteria)
		requirementIDs, _ := json.Marshal(node.RequirementIDs)
		maxAttempts := node.MaxAttempts
		if maxAttempts <= 0 {
			maxAttempts = 3
		}
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO autonomous_project_plan_node (
				plan_id, workspace_id, project_id, node_key, is_epic, parent_epic_key,
				kind, title, description, priority, required_role_family,
				required_capabilities, acceptance_criteria, requirement_ids, risk_level, max_attempts
			) VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9,$10,NULLIF($11,''),$12,$13,$14,$15,$16)
		`, planID, workspaceID, projectID, node.Key, node.IsEpic, node.ParentEpicKey,
			string(node.Kind), node.Title, node.Description, node.Priority, node.RequiredRoleFamily,
			capabilities, criteria, requirementIDs, string(node.Risk), maxAttempts); err != nil {
			writeError(w, http.StatusBadRequest, "failed to save autonomous project task")
			return
		}
	}
	for _, edge := range plan.Edges {
		if _, err := tx.Exec(r.Context(), `
			INSERT INTO autonomous_project_plan_edge (
				plan_id, workspace_id, project_id, from_node_key, to_node_key,
				dependency_type, required_artifact_type
			) VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''))
		`, planID, workspaceID, projectID, edge.From, edge.To, string(edge.Type), edge.RequiredArtifactType); err != nil {
			writeError(w, http.StatusBadRequest, "failed to save autonomous project dependencies")
			return
		}
	}
	var newDigest string
	if err := tx.QueryRow(r.Context(), `
		UPDATE autonomous_project_plan
		SET plan_digest = autonomous_project_plan_digest(id), updated_at = now()
		WHERE id = $1
		RETURNING plan_digest
	`, planID).Scan(&newDigest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update autonomous project plan digest")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit autonomous project plan draft")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": true, "plan_digest": newDigest, "revision": revision})
}

func (h *Handler) ApproveProjectAutonomousDeliverable(w http.ResponseWriter, r *http.Request) {
	h.decideProjectAutonomousDeliverable(w, r, true)
}

func (h *Handler) RejectProjectAutonomousDeliverable(w http.ResponseWriter, r *http.Request) {
	h.decideProjectAutonomousDeliverable(w, r, false)
}

func (h *Handler) decideProjectAutonomousDeliverable(w http.ResponseWriter, r *http.Request, approve bool) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userUUID, ok := h.requireAutonomousControlAdmin(w, r, workspaceID)
	if !ok {
		return
	}
	nodeID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "nodeId"), "node id")
	if !ok {
		return
	}
	var req struct {
		EvidenceDigest string `json:"evidence_digest"`
		Rationale      string `json:"rationale"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.EvidenceDigest) != 64 {
		writeError(w, http.StatusBadRequest, "evidence_digest is required")
		return
	}
	decision := "approved"
	endpoint := "/api/projects/:id/autonomous/nodes/:nodeId/approve-deliverable"
	rationale := "Approved the verified task deliverable"
	if !approve {
		decision, endpoint = "rejected", "/api/projects/:id/autonomous/nodes/:nodeId/reject-deliverable"
		rationale = strings.TrimSpace(req.Rationale)
		if rationale == "" {
			writeError(w, http.StatusBadRequest, "rejection rationale is required")
			return
		}
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record deliverable decision")
		return
	}
	defer tx.Rollback(r.Context())
	if err := requireAutonomousControlAdminTx(r.Context(), tx, workspaceID, userUUID); err != nil {
		writeError(w, http.StatusForbidden, "workspace owner or admin required")
		return
	}
	if err := requireAutonomousProjectScopeTx(r.Context(), tx, workspaceID, projectID); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	var nodeStatus string
	var storedDigest string
	var requiresHumanReview bool
	var planRevision int64
	err = tx.QueryRow(r.Context(), `
		SELECT n.status, n.evidence_digest, n.human_review_required, p.revision
		FROM autonomous_project_plan_node n
		JOIN autonomous_project_plan p ON p.id = n.plan_id
		WHERE n.id = $1 AND n.workspace_id = $2 AND n.project_id = $3
		FOR UPDATE OF n
	`, nodeID, workspaceID, projectID).Scan(&nodeStatus, &storedDigest, &requiresHumanReview, &planRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "deliverable review not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load deliverable review")
		return
	}
	var canonicalDigest string
	if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_node_evidence_digest($1)`, nodeID).Scan(&canonicalDigest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify deliverable evidence")
		return
	}
	if !requiresHumanReview || nodeStatus != "awaiting_human_review" ||
		storedDigest == "" || storedDigest != canonicalDigest || req.EvidenceDigest != canonicalDigest {
		writeError(w, http.StatusConflict, "deliverable evidence changed or is no longer awaiting review")
		return
	}
	if err := projectorchestration.RecordApprovalTx(r.Context(), tx, projectorchestration.ApprovalEvent{
		WorkspaceID: workspaceID, ProjectID: projectID,
		IdempotencyKey: "task-deliverable:" + uuidToString(nodeID) + ":" + canonicalDigest + ":" + decision,
		SubjectType:    "task_deliverable", SubjectID: uuidToString(nodeID),
		SubjectRevision: pgtype.Int8{Int64: planRevision, Valid: true}, SubjectDigest: canonicalDigest,
		Decision: decision, ActorType: "human", ActorID: userUUID, ActorDisplay: uuidToString(userUUID),
		Rationale: rationale, SourceEndpoint: endpoint, Origin: "local",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record deliverable approval decision")
		return
	}
	if approve {
		_, err = tx.Exec(r.Context(), `
			UPDATE autonomous_project_plan_node SET status = 'ready', ready_at = now(), updated_at = now()
			WHERE id = $1 AND status = 'awaiting_human_review'
		`, nodeID)
	} else {
		_, err = tx.Exec(r.Context(), `
			UPDATE autonomous_project_plan_node
			SET status = 'running', blocked_reason = $2, evidence_bundle = '{}'::jsonb,
			    evidence_digest = NULL, updated_at = now()
			WHERE id = $1 AND status = 'awaiting_human_review'
		`, nodeID, rationale)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to apply deliverable decision")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit deliverable decision")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decision": decision, "node_id": uuidToString(nodeID), "evidence_digest": canonicalDigest})
}

type projectScopingTurnRequest struct {
	Message       string                                     `json:"message"`
	Specification *projectorchestration.ProjectSpecification `json:"specification,omitempty"`
}

type approveProjectAutonomousScopingRequest struct {
	Specification projectorchestration.ProjectSpecification `json:"specification"`
}

type approveProjectAutonomousScopingResponse struct {
	Approved                bool   `json:"approved"`
	SpecificationRevisionID string `json:"specification_revision_id"`
	SpecificationRevision   int64  `json:"specification_revision"`
	SpecificationDigest     string `json:"specification_digest"`
}

func canonicalScopingSpecification(spec projectorchestration.ProjectSpecification) ([]byte, error) {
	canonical := spec
	canonical.Personas = canonicalEmptyStrings(spec.Personas)
	canonical.ScopeIn = canonicalEmptyStrings(spec.ScopeIn)
	canonical.Requirements = canonicalEmptyRequirements(spec.Requirements)
	canonical.NonFunctionalRequirements = canonicalEmptyStrings(spec.NonFunctionalRequirements)
	canonical.Constraints = canonicalEmptyStrings(spec.Constraints)
	canonical.NonGoals = canonicalEmptyStrings(spec.NonGoals)
	canonical.DeferredFeatures = canonicalEmptyStrings(spec.DeferredFeatures)
	canonical.DefinitionOfDone = canonicalEmptyStrings(spec.DefinitionOfDone)
	canonical.AcceptanceExpectations = canonicalEmptyStrings(spec.AcceptanceExpectations)
	canonical.ArchitectureContract.TargetPlatforms = canonicalEmptyStrings(canonical.ArchitectureContract.TargetPlatforms)
	canonical.ArchitectureContract.TechnologyStack = canonicalEmptyStrings(canonical.ArchitectureContract.TechnologyStack)
	canonical.ArchitectureContract.DirectoryStructure = canonicalEmptyStrings(canonical.ArchitectureContract.DirectoryStructure)
	canonical.ArchitectureContract.ForbiddenDeps = canonicalEmptyStrings(canonical.ArchitectureContract.ForbiddenDeps)
	canonical.ArchitectureContract.ActiveADRs = canonicalEmptyStrings(canonical.ArchitectureContract.ActiveADRs)
	return json.Marshal(canonical)
}

func canonicalEmptyStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	return values
}

func canonicalEmptyRequirements(values []projectorchestration.SpecificationRequirement) []projectorchestration.SpecificationRequirement {
	if len(values) == 0 {
		return nil
	}
	return values
}

// ApproveProjectAutonomousScoping activates only the exact ready draft that
// the workspace owner or admin reviewed in the project control center.
func (h *Handler) ApproveProjectAutonomousScoping(w http.ResponseWriter, r *http.Request) {
	projectID, ok := parseUUIDOrBadRequest(w, chi.URLParam(r, "id"), "project id")
	if !ok {
		return
	}
	workspaceID, ok := parseUUIDOrBadRequest(w, h.resolveWorkspaceID(r), "workspace id")
	if !ok {
		return
	}
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
	userUUID, ok := parseUUIDOrBadRequest(w, userID, "user id")
	if !ok {
		return
	}
	var req approveProjectAutonomousScopingRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid scoping approval request")
		return
	}
	if err := projectorchestration.ValidateProjectSpecification(req.Specification); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	assessment := projectorchestration.AssessScoping(req.Specification)
	if !assessment.Ready {
		writeError(w, http.StatusBadRequest, "project specification is not ready for approval")
		return
	}
	requestJSON, err := canonicalScopingSpecification(req.Specification)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project specification")
		return
	}
	specJSON, err := json.Marshal(req.Specification)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project specification")
		return
	}

	tx, ok := beginProjectSpecificationApprovalTx(w, r, h, workspaceID, projectID, userUUID)
	if !ok {
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	lockKey := "autonomous-project-specification:" + uuidToString(workspaceID) + ":" + uuidToString(projectID)
	if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to lock project specification")
		return
	}
	var storedJSON []byte
	var turnCount int
	var state string
	if err := tx.QueryRow(r.Context(), `
		SELECT draft_spec,turn_count,status
		FROM autonomous_project_scoping_state
		WHERE workspace_id=$1 AND project_id=$2
		FOR UPDATE
	`, workspaceID, projectID).Scan(&storedJSON, &turnCount, &state); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusConflict, "project has no scoping draft awaiting approval")
		} else {
			writeError(w, http.StatusInternalServerError, "failed to load project scoping draft")
		}
		return
	}
	if state != "ready_for_approval" && state != "approved" {
		writeError(w, http.StatusConflict, "project scoping draft is not awaiting approval")
		return
	}
	var storedSpec projectorchestration.ProjectSpecification
	if err := json.Unmarshal(storedJSON, &storedSpec); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decode project scoping draft")
		return
	}
	storedCanonical, err := canonicalScopingSpecification(storedSpec)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to canonicalize project scoping draft")
		return
	}
	if !bytes.Equal(requestJSON, storedCanonical) {
		writeError(w, http.StatusConflict, "project scoping draft changed; review the current draft")
		return
	}
	if state == "approved" {
		var revisionID pgtype.UUID
		var revision int64
		var digest string
		var approved bool
		err := tx.QueryRow(r.Context(), `
			SELECT r.id,r.revision,autonomous_project_specification_digest(r.id),
			       autonomous_project_specification_approved(r.id)
			FROM autonomous_project_specification_head h
			JOIN autonomous_project_specification_revision r
			  ON r.id=h.specification_revision_id AND r.workspace_id=h.workspace_id AND r.project_id=h.project_id
			WHERE h.workspace_id=$1 AND h.project_id=$2 AND r.goal=$3 AND r.specification=$4::jsonb
			FOR UPDATE OF h
		`, workspaceID, projectID, req.Specification.Goal, specJSON).Scan(&revisionID, &revision, &digest, &approved)
		if err != nil || !approved {
			writeError(w, http.StatusConflict, "project scoping draft no longer matches the approved specification")
			return
		}
		if err := tx.Commit(r.Context()); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to confirm project specification approval")
			return
		}
		writeJSON(w, http.StatusOK, approveProjectAutonomousScopingResponse{
			Approved: true, SpecificationRevisionID: uuidToString(revisionID),
			SpecificationRevision: revision, SpecificationDigest: digest,
		})
		return
	}
	var existingHead pgtype.UUID
	if err := tx.QueryRow(r.Context(), `
		SELECT specification_revision_id FROM autonomous_project_specification_head
		WHERE workspace_id=$1 AND project_id=$2
		FOR UPDATE
	`, workspaceID, projectID).Scan(&existingHead); err == nil {
		writeError(w, http.StatusConflict, "project already has an approved specification; submit a change proposal")
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to check current project specification")
		return
	}

	var revision int64
	if err := tx.QueryRow(r.Context(), `
		SELECT COALESCE(MAX(revision),0)+1
		FROM autonomous_project_specification_revision
		WHERE workspace_id=$1 AND project_id=$2
	`, workspaceID, projectID).Scan(&revision); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to allocate project specification revision")
		return
	}
	sourceRef := fmt.Sprintf("scoping-turn:%d", turnCount)
	var revisionID pgtype.UUID
	if err := tx.QueryRow(r.Context(), `
		INSERT INTO autonomous_project_specification_revision (
			workspace_id,project_id,revision,source_kind,source_ref,goal,specification
		) VALUES ($1,$2,$3,'project_bootstrap',$4,$5,$6)
		RETURNING id
	`, workspaceID, projectID, revision, sourceRef, req.Specification.Goal, specJSON).Scan(&revisionID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create approved project specification revision")
		return
	}
	var digest string
	if err := tx.QueryRow(r.Context(), `SELECT autonomous_project_specification_digest($1)`, revisionID).Scan(&digest); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to calculate project specification digest")
		return
	}
	if err := projectorchestration.RecordApprovalTx(r.Context(), tx, projectorchestration.ApprovalEvent{
		WorkspaceID: workspaceID, ProjectID: projectID,
		IdempotencyKey: fmt.Sprintf("project-scoping-approve:%d", turnCount),
		SubjectType:    "specification_revision", SubjectID: uuidToString(revisionID),
		SubjectRevision: pgtype.Int8{Int64: revision, Valid: true}, SubjectDigest: digest,
		Decision: "approved", ActorType: "human", ActorID: userUUID, ActorDisplay: uuidToString(userUUID),
		Rationale:      "Approved the exact reviewed project scoping draft",
		SourceEndpoint: "/api/projects/:id/autonomous/scoping/approve", Origin: "local",
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to record project specification approval")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		INSERT INTO autonomous_project_specification_head(workspace_id,project_id,specification_revision_id,revision)
		VALUES($1,$2,$3,$4)
		ON CONFLICT(workspace_id,project_id) DO UPDATE SET
			specification_revision_id=EXCLUDED.specification_revision_id,
			revision=EXCLUDED.revision,updated_at=now()
	`, workspaceID, projectID, revisionID, revision); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to activate project specification")
		return
	}
	if _, err := tx.Exec(r.Context(), `
		UPDATE autonomous_project_scoping_state
		SET status='approved',updated_at=now()
		WHERE workspace_id=$1 AND project_id=$2 AND status='ready_for_approval'
	`, workspaceID, projectID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to mark project scoping draft approved")
		return
	}
	if err := projectorchestration.EnqueueCanonicalDocRenderTx(r.Context(), tx, workspaceID, projectID,
		"scoping-spec-approved:"+digest, map[string]any{"specification_digest": digest, "revision": revision}); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to queue canonical project documents")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit project specification approval")
		return
	}
	writeJSON(w, http.StatusOK, approveProjectAutonomousScopingResponse{
		Approved: true, SpecificationRevisionID: uuidToString(revisionID),
		SpecificationRevision: revision, SpecificationDigest: digest,
	})
}

func (h *Handler) SubmitProjectAutonomousScopingTurn(w http.ResponseWriter, r *http.Request) {
	userID, ok := requireUserID(w, r)
	if !ok {
		return
	}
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
	var req projectScopingTurnRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || strings.TrimSpace(req.Message) == "" {
		writeError(w, http.StatusBadRequest, "scoping turn requires a message")
		return
	}
	var specification projectorchestration.ProjectSpecification
	if req.Specification != nil {
		specification = *req.Specification
	} else {
		var raw []byte
		err := h.DB.QueryRow(r.Context(), `
			SELECT draft_spec FROM autonomous_project_scoping_state
			WHERE workspace_id = $1 AND project_id = $2
		`, workspaceID, projectID).Scan(&raw)
		if err == nil {
			if err := json.Unmarshal(raw, &specification); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to decode autonomous project scoping state")
				return
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "failed to load autonomous project scoping state")
			return
		}
		if strings.TrimSpace(specification.Goal) == "" {
			specification.Goal = strings.TrimSpace(req.Message)
		}
	}
	if h.ProjectLeaderSession == nil || h.TaskService == nil {
		writeError(w, http.StatusServiceUnavailable, "project leader scoping is unavailable")
		return
	}
	session, agent, err := h.ProjectLeaderSession(r.Context(), workspaceID, projectID, parseUUID(userID))
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "failed to open project leader session")
		return
	}
	assessment := projectorchestration.AssessScoping(specification)
	specJSON, err := json.Marshal(specification)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid project specification")
		return
	}
	missingJSON, _ := json.Marshal(assessment.MissingDimensions)
	questionsJSON, _ := json.Marshal(assessment.Questions)
	if h.TxStarter == nil {
		writeError(w, http.StatusServiceUnavailable, "project scoping transactions are unavailable")
		return
	}
	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start autonomous project scoping turn")
		return
	}
	defer tx.Rollback(r.Context())
	lockKey := "project-autonomous-scoping:" + uuidToString(workspaceID) + ":" + uuidToString(projectID)
	if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to lock autonomous project scoping turn")
		return
	}
	var turnCount int
	err = tx.QueryRow(r.Context(), `
		INSERT INTO autonomous_project_scoping_state (
			workspace_id, project_id, readiness_score, missing_dimensions,
			turn_count, draft_spec, questions, status, pending_task_id, updated_at
		)
		VALUES ($1, $2, $3, $4, 1, $5, $6, 'processing', NULL, now())
		ON CONFLICT (workspace_id, project_id) DO UPDATE
		SET readiness_score = EXCLUDED.readiness_score,
		    missing_dimensions = EXCLUDED.missing_dimensions,
		    turn_count = autonomous_project_scoping_state.turn_count + 1,
		    draft_spec = EXCLUDED.draft_spec,
		    questions = EXCLUDED.questions,
		    status = EXCLUDED.status,
		    pending_task_id = EXCLUDED.pending_task_id,
		    updated_at = now()
		RETURNING turn_count
	`, workspaceID, projectID, assessment.ReadinessScore, missingJSON, specJSON, questionsJSON).Scan(&turnCount)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start autonomous project scoping turn")
		return
	}
	// Keep the project lock through enqueue and task linking so a fast completion
	// waits until its pending task ID is durable.
	sent, err := h.TaskService.SendDirectChatMessage(
		r.Context(), session, agent, parseUUID(userID), strings.TrimSpace(req.Message), nil,
		"member", parseUUID(userID),
	)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "failed to send scoping turn to project leader")
		return
	}
	_, err = tx.Exec(r.Context(), `
		UPDATE autonomous_project_scoping_state SET pending_task_id=$3,updated_at=now()
		WHERE workspace_id=$1 AND project_id=$2 AND status='processing'
	`, workspaceID, projectID, sent.Task.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to link autonomous project scoping task")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save autonomous project scoping task")
		return
	}
	var status string
	var pendingTaskID pgtype.UUID
	var persistedSpecJSON, persistedMissingJSON, persistedQuestionsJSON []byte
	var readinessScore, persistedTurnCount int
	if err := h.DB.QueryRow(r.Context(), `
		SELECT status,pending_task_id,draft_spec,readiness_score,missing_dimensions,questions,turn_count
		FROM autonomous_project_scoping_state
		WHERE workspace_id=$1 AND project_id=$2
	`, workspaceID, projectID).Scan(&status, &pendingTaskID, &persistedSpecJSON, &readinessScore,
		&persistedMissingJSON, &persistedQuestionsJSON, &persistedTurnCount); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reload autonomous project scoping state")
		return
	}
	var persistedSpecification projectorchestration.ProjectSpecification
	var persistedMissing []string
	var persistedQuestions []projectorchestration.ScopingQuestion
	if err := json.Unmarshal(persistedSpecJSON, &persistedSpecification); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decode autonomous project scoping state")
		return
	}
	_ = json.Unmarshal(persistedMissingJSON, &persistedMissing)
	_ = json.Unmarshal(persistedQuestionsJSON, &persistedQuestions)
	writeJSON(w, http.StatusOK, AutonomousScopingResponse{
		Status: status, ReadinessScore: readinessScore,
		MissingDimensions: persistedMissing, TurnCount: persistedTurnCount,
		Questions: persistedQuestions, Specification: &persistedSpecification,
		SessionID: uuidToString(session.ID), TaskID: uuidToString(sent.Task.ID), PendingTaskID: uuidToString(pendingTaskID),
	})
}
