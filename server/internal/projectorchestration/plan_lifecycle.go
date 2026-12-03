package projectorchestration

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/util"
)

var ErrStaleDocumentPlanBase = errors.New("staged document plan base changed")

var ErrPlanApprovalRequired = errors.New("autonomous project plan requires explicit approval before work can start")

type PlanLifecycle struct {
	Status     string
	Digest     string
	ApprovedAt *time.Time
	ApprovedBy string
}

func FinalizePlanLifecycleTx(ctx context.Context, tx pgx.Tx, planID pgtype.UUID, plan Plan) (PlanLifecycle, error) {
	if tx == nil || !planID.Valid {
		return PlanLifecycle{}, errors.New("plan lifecycle requires a transaction and plan id")
	}
	var workspaceID, projectID, specificationRevisionID pgtype.UUID
	var sourceKind, sourceRevision string
	var revision int64
	if err := tx.QueryRow(ctx, `
		SELECT p.workspace_id, p.project_id, p.specification_revision_id,
		       r.source_kind, p.source_revision, p.revision
		FROM autonomous_project_plan p
		JOIN autonomous_project_specification_revision r
		  ON r.id = p.specification_revision_id
		 AND r.workspace_id = p.workspace_id
		 AND r.project_id = p.project_id
		WHERE p.id = $1
	`, planID).Scan(&workspaceID, &projectID, &specificationRevisionID, &sourceKind, &sourceRevision, &revision); err != nil {
		return PlanLifecycle{}, err
	}
	if strings.TrimSpace(plan.SpecificationRevisionID) != util.UUIDToString(specificationRevisionID) {
		return PlanLifecycle{}, errors.New("stored project plan specification revision does not match the planned revision")
	}
	var digest string
	if err := tx.QueryRow(ctx, `SELECT autonomous_project_plan_digest($1)`, planID).Scan(&digest); err != nil {
		return PlanLifecycle{}, err
	}
	lifecycle := PlanLifecycle{Status: "active", Digest: digest, ApprovedBy: "system_policy_engine"}
	autoApproved := !requiresHumanPlanApproval(plan, sourceKind, sourceRevision, revision)
	if autoApproved {
		approvedHead, err := planMatchesHumanApprovedSpecificationHeadTx(ctx, tx, workspaceID, projectID, planID, specificationRevisionID)
		if err != nil {
			return PlanLifecycle{}, err
		}
		autoApproved = approvedHead
	}
	if !autoApproved {
		lifecycle.Status = "awaiting_approval"
		lifecycle.ApprovedBy = ""
	}
	var approvedAt pgtype.Timestamptz
	var approvedBy pgtype.Text
	if err := tx.QueryRow(ctx, `
		UPDATE autonomous_project_plan
		SET plan_digest = $2,
		    status = $3,
		    approved_at = CASE WHEN $4 THEN now() ELSE NULL END,
		    approved_by = CASE WHEN $4 THEN $5 ELSE NULL END,
		    updated_at = now()
		WHERE id = $1
		RETURNING approved_at, approved_by
	`, planID, digest, lifecycle.Status, autoApproved, lifecycle.ApprovedBy).Scan(&approvedAt, &approvedBy); err != nil {
		return PlanLifecycle{}, err
	}
	lifecycle.ApprovedAt = nil
	if approvedAt.Valid {
		value := approvedAt.Time.UTC()
		lifecycle.ApprovedAt = &value
	}
	if approvedBy.Valid {
		lifecycle.ApprovedBy = approvedBy.String
	}
	if autoApproved {
		policyRef := "low_risk_replan_under_approved_spec"
		if err := RecordApprovalTx(ctx, tx, ApprovalEvent{
			WorkspaceID:     workspaceID,
			ProjectID:       projectID,
			IdempotencyKey:  "plan:system-approval:" + util.UUIDToString(planID) + ":" + digest,
			SubjectType:     "plan",
			SubjectID:       util.UUIDToString(planID),
			SubjectRevision: pgtype.Int8{Int64: revision, Valid: true},
			SubjectDigest:   digest,
			Decision:        "approved",
			ActorType:       "system",
			ActorDisplay:    "system_policy_engine",
			PolicyRef:       &policyRef,
			Rationale:       "Low-risk replan under the current human-approved specification",
			SourceEndpoint:  "system:plan_lifecycle",
			Origin:          "local",
		}); err != nil {
			return PlanLifecycle{}, fmt.Errorf("record system plan approval: %w", err)
		}
	}
	return lifecycle, nil
}

func planMatchesHumanApprovedSpecificationHeadTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID, planID, specificationRevisionID pgtype.UUID) (bool, error) {
	var approved bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM autonomous_project_plan p
			JOIN autonomous_project_specification_revision r
			  ON r.id=p.specification_revision_id
			 AND r.workspace_id=p.workspace_id
			 AND r.project_id=p.project_id
			JOIN autonomous_project_specification_head h
			  ON h.workspace_id=p.workspace_id
			 AND h.project_id=p.project_id
			 AND h.specification_revision_id=r.id
			 AND h.revision=r.revision
			WHERE p.id=$3
			  AND p.workspace_id=$1
			  AND p.project_id=$2
			  AND p.specification_revision_id=$4
			  AND autonomous_project_plan_matches_bound_specification(p.id)
			  AND COALESCE((
				SELECT e.decision='approved'
				   AND e.actor_type='human'
				   AND e.origin='local'
				   AND e.subject_digest=autonomous_project_specification_digest(r.id)
				FROM autonomous_project_approval_event e
				WHERE e.workspace_id=p.workspace_id
				  AND e.project_id=p.project_id
				  AND e.subject_type='specification_revision'
				  AND e.subject_id=r.id::text
				  AND e.subject_revision=r.revision
				ORDER BY e.acted_at DESC, e.id DESC
				LIMIT 1
			  ), FALSE)
		)
	`, workspaceID, projectID, planID, specificationRevisionID).Scan(&approved)
	if err != nil {
		return false, fmt.Errorf("verify approved specification head: %w", err)
	}
	return approved, nil
}

func ApprovePlanTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID, digest, approvedBy string) (bool, error) {
	return ApprovePlanTxWithSource(ctx, tx, workspaceID, projectID, digest, approvedBy,
		"/api/projects/:id/autonomous/plan/approve", "Approved the current plan after exact digest validation")
}

// ApprovePlanTxWithSource records an exact plan approval from a named human
// action while preserving the same digest, authority, and lifecycle checks.
func ApprovePlanTxWithSource(ctx context.Context, tx pgx.Tx, workspaceID, projectID pgtype.UUID, digest, approvedBy, sourceEndpoint, rationale string) (bool, error) {
	if tx == nil || !workspaceID.Valid || !projectID.Valid || digest == "" || approvedBy == "" {
		return false, errors.New("plan approval requires a transaction, project, digest and approver")
	}
	if strings.TrimSpace(sourceEndpoint) == "" || strings.TrimSpace(rationale) == "" {
		return false, errors.New("plan approval requires a source endpoint and rationale")
	}
	actorID, err := util.ParseUUID(approvedBy)
	if err != nil || !actorID.Valid {
		return false, errors.New("plan approver must be a valid user UUID")
	}
	approvedBy = util.UUIDToString(actorID)
	// Plan creation uses the same control-row lock, so approval always targets the latest revision.
	var locked bool
	if err := tx.QueryRow(ctx, `
		SELECT TRUE
		FROM autonomous_project_control
		WHERE workspace_id = $1 AND project_id = $2
		FOR UPDATE
	`, workspaceID, projectID).Scan(&locked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	var planID pgtype.UUID
	var revision int64
	var sourceRevision string
	var pendingStatus string
	err = tx.QueryRow(ctx, `SELECT id,revision,source_revision,status FROM autonomous_project_plan WHERE workspace_id=$1 AND project_id=$2 ORDER BY revision DESC LIMIT 1 FOR UPDATE`, workspaceID, projectID).Scan(&planID, &revision, &sourceRevision, &pendingStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if pendingStatus != "awaiting_approval" {
		return false, nil
	}
	if strings.HasPrefix(sourceRevision, "doc-sync:") {
		if err := verifyStagedDocumentPlanBaseTx(ctx, tx, workspaceID, projectID, planID); err != nil {
			return false, fmt.Errorf("%w: %v", ErrStaleDocumentPlanBase, err)
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE autonomous_project_plan p SET status='active',approved_at=now(),approved_by=$4,updated_at=now() WHERE p.id=$1 AND p.workspace_id=$2 AND p.project_id=$3 AND p.status='awaiting_approval' AND p.plan_digest=$5 AND p.plan_digest=autonomous_project_plan_digest(p.id) AND p.specification_revision_id IS NOT NULL AND autonomous_project_specification_approved(p.specification_revision_id)`, planID, workspaceID, projectID, approvedBy, digest)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if err := RecordApprovalTx(ctx, tx, ApprovalEvent{
		WorkspaceID:     workspaceID,
		ProjectID:       projectID,
		IdempotencyKey:  "plan:human-approval:" + util.UUIDToString(planID) + ":" + digest,
		SubjectType:     "plan",
		SubjectID:       util.UUIDToString(planID),
		SubjectRevision: pgtype.Int8{Int64: revision, Valid: true},
		SubjectDigest:   digest,
		Decision:        "approved",
		ActorType:       "human",
		ActorID:         actorID,
		ActorDisplay:    util.UUIDToString(actorID),
		Rationale:       rationale,
		SourceEndpoint:  sourceEndpoint,
		Origin:          "local",
	}); err != nil {
		return false, fmt.Errorf("record human plan approval: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE autonomous_project_plan SET status='superseded',updated_at=now() WHERE workspace_id=$1 AND project_id=$2 AND id<>$3 AND revision<$4 AND status IN ('draft','active','blocked','awaiting_approval')`, workspaceID, projectID, planID, revision); err != nil {
		return false, fmt.Errorf("supersede prior plan revisions after approval: %w", err)
	}
	if err := refreshReadyTx(ctx, tx, planID); err != nil {
		return false, err
	}
	return true, nil
}

func verifyStagedDocumentPlanBaseTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID, candidateID pgtype.UUID) error {
	var inboxID int64
	var baseID pgtype.UUID
	var baseRevision int64
	var baseDigest string
	if err := tx.QueryRow(ctx, `SELECT id,staged_base_plan_id,staged_base_plan_revision,staged_base_plan_digest FROM autonomous_project_doc_sync_inbox WHERE workspace_id=$1 AND project_id=$2 AND staged_plan_id=$3 AND status='staged' FOR UPDATE`, workspaceID, projectID, candidateID).Scan(&inboxID, &baseID, &baseRevision, &baseDigest); err != nil {
		return errors.New("staged document proposal or base snapshot is missing")
	}
	var sourceRevision int64
	var sourceStatus, sourceDigest string
	if err := tx.QueryRow(ctx, `SELECT revision,status,plan_digest FROM autonomous_project_plan WHERE id=$1 AND workspace_id=$2 AND project_id=$3 FOR UPDATE`, baseID, workspaceID, projectID).Scan(&sourceRevision, &sourceStatus, &sourceDigest); err != nil {
		return errors.New("base plan revision is no longer available")
	}
	if sourceRevision != baseRevision || sourceDigest != baseDigest || (sourceStatus != "active" && sourceStatus != "awaiting_approval") {
		return errors.New("base plan revision changed or is no longer active")
	}
	var actualDigest string
	if err := tx.QueryRow(ctx, `SELECT autonomous_project_plan_digest($1)`, baseID).Scan(&actualDigest); err != nil {
		return err
	}
	if actualDigest != baseDigest {
		return errors.New("base plan digest no longer matches")
	}
	// Lock source and candidate nodes in stable order so task transitions cannot
	// race the execution-state comparison and approval commit.
	for _, id := range []pgtype.UUID{baseID, candidateID} {
		rows, err := tx.Query(ctx, `SELECT id FROM autonomous_project_plan_node WHERE plan_id=$1 ORDER BY node_key FOR UPDATE`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var nodeID pgtype.UUID
			if err := rows.Scan(&nodeID); err != nil {
				rows.Close()
				return err
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
	}
	load := func(id pgtype.UUID) ([]byte, error) {
		var snapshot []byte
		err := tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(jsonb_build_object('node_key',node_key,'logical_node_id',logical_node_id,'is_epic',is_epic,'parent_epic_key',parent_epic_key,'kind',kind,'title',title,'description',description,'priority',priority,'required_role_family',required_role_family,'required_capabilities',required_capabilities,'acceptance_criteria',acceptance_criteria,'requirement_ids',requirement_ids,'risk_level',risk_level,'max_attempts',max_attempts,'status',status,'materialized_issue_id',materialized_issue_id,'assigned_role',assigned_role,'assigned_agent_id',assigned_agent_id,'attempt',attempt,'ready_at',ready_at,'started_at',started_at,'completed_at',completed_at,'blocked_category',blocked_category,'blocked_reason',blocked_reason,'evidence_bundle',evidence_bundle,'evidence_digest',evidence_digest,'human_review_required',human_review_required,'evidence_gate_enforced',evidence_gate_enforced) ORDER BY node_key),'[]'::jsonb) FROM autonomous_project_plan_node WHERE plan_id=$1 AND (status NOT IN ('pending','ready') OR materialized_issue_id IS NOT NULL)`, id).Scan(&snapshot)
		return snapshot, err
	}
	baseState, err := load(baseID)
	if err != nil {
		return err
	}
	candidateState, err := load(candidateID)
	if err != nil {
		return err
	}
	if !bytes.Equal(baseState, candidateState) {
		return errors.New("started task or evidence state changed since the document plan was staged")
	}
	_ = inboxID
	return nil
}

func requiresHumanPlanApproval(plan Plan, sourceKind, sourceRevision string, revision int64) bool {
	if revision <= 1 || sourceKind == "change_request" || strings.HasPrefix(sourceRevision, "change-request:") {
		return true
	}
	for _, node := range plan.Nodes {
		if node.Risk != RiskLow || node.Kind == NodeMigration || node.Kind == NodeDeploy {
			return true
		}
	}
	return false
}
