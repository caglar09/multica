package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/teamprovision"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
)

func (h *Handler) claimProjectWriteBoundary(ctx context.Context, issue db.Issue, agentID pgtype.UUID) (*projectorchestration.ProjectWriteBoundary, error) {
	if !issue.ProjectID.Valid || !issue.AssigneeType.Valid || issue.AssigneeType.String != "agent" ||
		!issue.AssigneeID.Valid || issue.AssigneeID != agentID {
		return nil, errors.New("autonomous project write task is not assigned to its claimed agent")
	}
	var authorityRaw, forbiddenDepsRaw, nonGoalsRaw []byte
	var actorRole string
	err := h.DB.QueryRow(ctx, `
		SELECT m.authority_boundary,m.role,
		       COALESCE(p.specification->'architecture_contract'->'forbidden_deps','[]'::jsonb),
		       COALESCE(p.specification->'non_goals','[]'::jsonb)
		FROM autonomous_project_team t
		JOIN autonomous_project_team_member m ON m.team_id=t.id AND m.agent_id=$3
		JOIN autonomous_project_plan_node n ON n.workspace_id=t.workspace_id AND n.project_id=t.project_id
		  AND n.materialized_issue_id=$4
		JOIN autonomous_project_plan p ON p.id=n.plan_id AND p.workspace_id=n.workspace_id AND p.project_id=n.project_id
		WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.status='active' AND p.status='active'
		ORDER BY t.updated_at DESC,t.id,p.revision DESC
		LIMIT 1
	`, issue.WorkspaceID, issue.ProjectID, agentID, issue.ID).Scan(&authorityRaw, &actorRole, &forbiddenDepsRaw, &nonGoalsRaw)
	if err != nil {
		return nil, fmt.Errorf("load active project agent boundary: %w", err)
	}
	var authority teamprovision.RoleAuthorityBoundary
	if err := json.Unmarshal(authorityRaw, &authority); err != nil {
		return nil, fmt.Errorf("decode project agent boundary: %w", err)
	}
	if !authority.CanMutateRepo || len(authority.AllowedWriteGlobs) == 0 {
		return nil, errors.New("active project agent has no repository write authority")
	}
	var forbiddenDeps []string
	if err := json.Unmarshal(forbiddenDepsRaw, &forbiddenDeps); err != nil {
		return nil, fmt.Errorf("decode project forbidden dependencies: %w", err)
	}
	var nonGoals []string
	if err := json.Unmarshal(nonGoalsRaw, &nonGoals); err != nil {
		return nil, fmt.Errorf("decode project non-goals: %w", err)
	}
	qaOwnedTestFiles, err := loadQAAutoredTestFiles(ctx, h.DB, issue.WorkspaceID, issue.ProjectID)
	if err != nil {
		return nil, fmt.Errorf("load QA-authored test file ownership: %w", err)
	}
	return &projectorchestration.ProjectWriteBoundary{
		AllowedWriteGlobs: append([]string(nil), authority.AllowedWriteGlobs...),
		ForbiddenGlobs:    append([]string(nil), authority.ForbiddenGlobs...),
		ForbiddenDeps:     forbiddenDeps,
		NonGoals:          nonGoals,
		ActorRole:         actorRole,
		QAOwnedTestFiles:  qaOwnedTestFiles,
	}, nil
}

func loadQAAutoredTestFiles(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, workspaceID, projectID pgtype.UUID) ([]string, error) {
	rows, err := q.Query(ctx, `
		SELECT DISTINCT changed.path
		FROM autonomous_project_change_set cs
		JOIN autonomous_project_team_member qa ON qa.agent_id=cs.source_agent_id AND qa.role='qa_engineer'
		JOIN autonomous_project_team t ON t.id=qa.team_id AND t.workspace_id=cs.workspace_id AND t.project_id=cs.project_id
		CROSS JOIN LATERAL jsonb_array_elements_text(cs.changed_files) AS changed(path)
		WHERE cs.workspace_id=$1 AND cs.project_id=$2 AND cs.merge_status='merged'
		ORDER BY changed.path
	`, workspaceID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []string{}
	for rows.Next() {
		var file string
		if err := rows.Scan(&file); err != nil {
			return nil, err
		}
		if projectorchestration.IsTestPath(file) {
			files = append(files, file)
		}
	}
	return files, rows.Err()
}
