package workflowruntime

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/teamprovision"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

var errProjectAgentAuthorityMissing = errors.New("active project agent write authority is missing")

func (r *Runtime) verifyProjectTaskWriteBoundary(ctx context.Context, issue db.Issue, agentID pgtype.UUID, commit projectorchestration.TaskCommit, proof *projectorchestration.GuardrailVerification) error {
	if !issue.ProjectID.Valid || !issue.AssigneeType.Valid || issue.AssigneeType.String != "agent" ||
		!issue.AssigneeID.Valid || issue.AssigneeID != agentID {
		return fmt.Errorf("%w: task assignee is not the completing project agent", errProjectAgentAuthorityMissing)
	}
	var raw json.RawMessage
	var actorRole string
	err := r.pool.QueryRow(ctx, `
		SELECT m.authority_boundary,m.role
		FROM autonomous_project_team t
		JOIN autonomous_project_team_member m ON m.team_id=t.id
		WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.status='active'
		  AND m.agent_id=$3 AND m.active=TRUE
		ORDER BY t.updated_at DESC, t.id
		LIMIT 1
	`, issue.WorkspaceID, issue.ProjectID, agentID).Scan(&raw, &actorRole)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: no active team member for agent %s", errProjectAgentAuthorityMissing, agentID.String())
	}
	if err != nil {
		return fmt.Errorf("load project agent write authority: %w", err)
	}
	var boundary teamprovision.RoleAuthorityBoundary
	if err := json.Unmarshal(raw, &boundary); err != nil {
		return fmt.Errorf("decode project agent write authority: %w", err)
	}
	var specification struct {
		NonGoals             []string `json:"non_goals"`
		ArchitectureContract struct {
			ForbiddenDeps []string `json:"forbidden_deps"`
		} `json:"architecture_contract"`
	}
	var specificationRaw []byte
	if err := r.pool.QueryRow(ctx, `
		SELECT specification FROM autonomous_project_plan
		WHERE workspace_id=$1 AND project_id=$2 AND id=$3
	`, issue.WorkspaceID, issue.ProjectID, commit.PlanID).Scan(&specificationRaw); err != nil {
		return fmt.Errorf("load project architecture contract for guardrail check: %w", err)
	}
	if err := json.Unmarshal(specificationRaw, &specification); err != nil {
		return fmt.Errorf("decode project architecture contract for guardrail check: %w", err)
	}
	writeBoundary := projectorchestration.ProjectWriteBoundary{
		AllowedWriteGlobs: boundary.AllowedWriteGlobs,
		ForbiddenGlobs:    boundary.ForbiddenGlobs,
		ForbiddenDeps:     specification.ArchitectureContract.ForbiddenDeps,
		NonGoals:          specification.NonGoals,
		ActorRole:         actorRole,
	}
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT changed.path
		FROM autonomous_project_change_set cs
		JOIN autonomous_project_team_member qa ON qa.agent_id=cs.source_agent_id AND qa.role='qa_engineer'
		JOIN autonomous_project_team t ON t.id=qa.team_id AND t.workspace_id=cs.workspace_id AND t.project_id=cs.project_id
		CROSS JOIN LATERAL jsonb_array_elements_text(cs.changed_files) AS changed(path)
		WHERE cs.workspace_id=$1 AND cs.project_id=$2 AND cs.merge_status='merged'
		ORDER BY changed.path
	`, issue.WorkspaceID, issue.ProjectID)
	if err != nil {
		return fmt.Errorf("load QA-authored test ownership: %w", err)
	}
	for rows.Next() {
		var file string
		if err := rows.Scan(&file); err != nil {
			rows.Close()
			return fmt.Errorf("read QA-authored test ownership: %w", err)
		}
		if projectorchestration.IsTestPath(file) {
			writeBoundary.QAOwnedTestFiles = append(writeBoundary.QAOwnedTestFiles, file)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("read QA-authored test ownership: %w", err)
	}
	rows.Close()
	if proof == nil || !proof.Passed || proof.BaseSHA != commit.BaseSHA || proof.CommitSHA != commit.CommitSHA ||
		!validSHA256(proof.DiffDigest) || proof.PolicyDigest != projectorchestration.ProjectWriteBoundaryDigest(writeBoundary) ||
		!equalStringSets(proof.ChangedFiles, commit.ChangedFiles) {
		return fmt.Errorf("%w: daemon guardrail proof is missing, stale, or does not bind this change set", errProjectAgentAuthorityMissing)
	}
	if err := projectorchestration.VerifyQAOwnedTestFileGuardrail(commit.ChangedFiles, writeBoundary.QAOwnedTestFiles, writeBoundary.ActorRole); err != nil {
		return err
	}
	return projectorchestration.VerifyWorktreeGuardrails(commit.ChangedFiles, writeBoundary.AllowedWriteGlobs, writeBoundary.ForbiddenGlobs)
}

func validSHA256(value string) bool {
	if len(value) != 64 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func equalStringSets(left, right []string) bool {
	left = append([]string(nil), left...)
	right = append([]string(nil), right...)
	sort.Strings(left)
	sort.Strings(right)
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
