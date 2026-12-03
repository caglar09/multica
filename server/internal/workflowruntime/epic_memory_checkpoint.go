package workflowruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/multica-ai/multica/server/internal/projectorchestration"
	"github.com/multica-ai/multica/server/internal/util"
)

const epicCheckpointMaxEvidenceBytes = 96 << 10

type epicCheckpointNodeEvidence struct {
	NodeKey            string          `json:"node_key"`
	Kind               string          `json:"kind"`
	Title              string          `json:"title"`
	Description        string          `json:"description,omitempty"`
	RequirementIDs     []string        `json:"requirement_ids"`
	AcceptanceCriteria []string        `json:"acceptance_criteria"`
	Implementation     json.RawMessage `json:"implementation,omitempty"`
	Review             json.RawMessage `json:"review,omitempty"`
}

type epicCheckpointEvidence struct {
	Kind                    string                       `json:"kind"`
	PlanID                  string                       `json:"plan_id"`
	PlanRevision            int64                        `json:"plan_revision"`
	PlanDigest              string                       `json:"plan_digest"`
	SpecificationRevisionID string                       `json:"specification_revision_id"`
	EpicKey                 string                       `json:"epic_key"`
	EpicTitle               string                       `json:"epic_title"`
	EpicDescription         string                       `json:"epic_description,omitempty"`
	CompletedNodes          []epicCheckpointNodeEvidence `json:"completed_nodes"`
	MemoryContract          map[string]any               `json:"memory_contract"`
}

func (r *Runtime) enqueueEpicMemoryCheckpoints(
	ctx context.Context,
	workspaceID, projectID pgtype.UUID,
) (bool, error) {
	if r == nil || r.projectStore == nil {
		return false, nil
	}
	cfg, err := r.projectStore.GetBrainConfig(ctx, workspaceID, projectID)
	if err != nil {
		return false, fmt.Errorf("load Epic checkpoint brain configuration: %w", err)
	}
	if !cfg.Enabled {
		return false, nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT p.id, p.revision, p.plan_digest, p.specification_revision_id,
		       e.id, e.node_key
		FROM autonomous_project_plan p
		JOIN autonomous_project_plan_node e
		  ON e.plan_id=p.id AND e.workspace_id=p.workspace_id AND e.project_id=p.project_id
		WHERE p.workspace_id=$1 AND p.project_id=$2
		  AND p.status IN ('active','blocked')
		  AND e.is_epic=TRUE AND e.status='completed'
		  AND EXISTS (
		      SELECT 1 FROM autonomous_project_plan_node child
		      WHERE child.plan_id=e.plan_id AND child.parent_epic_key=e.node_key
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM autonomous_project_plan_node child
		      WHERE child.plan_id=e.plan_id AND child.parent_epic_key=e.node_key
		        AND child.status <> 'completed'
		  )
		  AND p.revision=(
		      SELECT max(latest.revision) FROM autonomous_project_plan latest
		      WHERE latest.workspace_id=p.workspace_id AND latest.project_id=p.project_id
		        AND latest.status IN ('active','blocked')
		  )
		ORDER BY e.node_key
	`, workspaceID, projectID)
	if err != nil {
		return false, fmt.Errorf("list completed Epics for memory checkpoints: %w", err)
	}
	type completedEpic struct {
		planID, epicID pgtype.UUID
		planRevision   int64
		planDigest     string
		specRevision   pgtype.UUID
		epicKey        string
	}
	epics := make([]completedEpic, 0, 4)
	for rows.Next() {
		var epic completedEpic
		if err := rows.Scan(&epic.planID, &epic.planRevision, &epic.planDigest, &epic.specRevision, &epic.epicID, &epic.epicKey); err != nil {
			rows.Close()
			return false, err
		}
		epics = append(epics, epic)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return false, err
	}
	rows.Close()
	for _, epic := range epics {
		key := epicCheckpointSourceID(epic.planDigest, epic.epicKey)
		var exists bool
		if err := r.pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM autonomous_project_brain_entry
				WHERE workspace_id=$1 AND project_id=$2 AND entry_type='memory_checkpoint'
				  AND source_type='epic_memory_checkpoint' AND source_id=$3
				  AND status='active' AND superseded_by IS NULL AND governance_state='current'
			)
		`, workspaceID, projectID, key).Scan(&exists); err != nil {
			return false, fmt.Errorf("check persisted Epic memory checkpoint: %w", err)
		}
		if exists {
			continue
		}
		payload := epicMemoryCheckpointJobPayload{
			PlanID: util.UUIDToString(epic.planID), PlanRevision: epic.planRevision,
			PlanDigest: epic.planDigest, SpecificationRevisionID: util.UUIDToString(epic.specRevision),
			EpicNodeID: util.UUIDToString(epic.epicID), EpicKey: epic.epicKey,
		}
		jobKey := util.UUIDToString(epic.planID) + ":" + epic.planDigest + ":" + epic.epicKey
		if err := r.enqueueControlPlaneJob(ctx, workspaceID, projectID, controlPlaneJobEpicMemory, jobKey, payload, 45, 3); err != nil {
			return false, err
		}
		var status string
		if err := r.pool.QueryRow(ctx, `
			SELECT status FROM autonomous_control_plane_job
			WHERE workspace_id=$1 AND project_id=$2 AND job_type=$3 AND idempotency_key=$4
		`, workspaceID, projectID, controlPlaneJobEpicMemory, jobKey).Scan(&status); err != nil {
			return false, fmt.Errorf("read Epic checkpoint job state: %w", err)
		}
		if status == "completed" {
			if err := r.recordEpicCheckpointEscalation(ctx, workspaceID, projectID, epic.planID, epic.epicKey, "completed job did not persist a memory checkpoint"); err != nil {
				return false, err
			}
			return true, nil
		}
		return true, nil
	}
	return false, nil
}

func epicCheckpointSourceID(planDigest, epicKey string) string {
	return strings.TrimSpace(planDigest) + ":" + strings.TrimSpace(epicKey)
}

func (r *Runtime) executeEpicMemoryCheckpointJob(ctx context.Context, job controlPlaneJob) (any, error) {
	if r.projectStore == nil {
		return nil, errors.New("project store is unavailable for Epic memory checkpoint")
	}
	var payload epicMemoryCheckpointJobPayload
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return nil, err
	}
	planID, err := util.ParseUUID(payload.PlanID)
	if err != nil || !planID.Valid {
		return nil, errors.New("Epic memory checkpoint plan ID is invalid")
	}
	epicID, err := util.ParseUUID(payload.EpicNodeID)
	if err != nil || !epicID.Valid {
		return nil, errors.New("Epic memory checkpoint node ID is invalid")
	}
	specRevisionID, err := util.ParseUUID(payload.SpecificationRevisionID)
	if err != nil || !specRevisionID.Valid || payload.PlanRevision <= 0 || payload.PlanDigest == "" || payload.EpicKey == "" {
		return nil, errors.New("Epic memory checkpoint binding is incomplete")
	}
	var currentRevision int64
	var currentDigest string
	var currentSpecID pgtype.UUID
	var planStatus string
	err = r.pool.QueryRow(ctx, `
		SELECT revision,plan_digest,specification_revision_id,status
		FROM autonomous_project_plan WHERE id=$1 AND workspace_id=$2 AND project_id=$3
	`, planID, job.WorkspaceID, job.ProjectID).Scan(&currentRevision, &currentDigest, &currentSpecID, &planStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return map[string]any{"status": "stale_plan_skipped"}, nil
	}
	if err != nil {
		return nil, err
	}
	if currentRevision != payload.PlanRevision || currentDigest != payload.PlanDigest || currentSpecID != specRevisionID ||
		(planStatus != "active" && planStatus != "blocked") {
		return map[string]any{"status": "stale_plan_skipped"}, nil
	}
	var epicTitle, epicDescription string
	if err := r.pool.QueryRow(ctx, `
		SELECT title,description FROM autonomous_project_plan_node
		WHERE id=$1 AND plan_id=$2 AND workspace_id=$3 AND project_id=$4
		  AND is_epic=TRUE AND status='completed'
	`, epicID, planID, job.WorkspaceID, job.ProjectID).Scan(&epicTitle, &epicDescription); err != nil {
		return nil, fmt.Errorf("load completed Epic for checkpoint: %w", err)
	}
	evidence, err := r.loadEpicCheckpointEvidence(ctx, job, payload, epicTitle, epicDescription)
	if err != nil {
		if escalationErr := r.recordEpicCheckpointEscalation(ctx, job.WorkspaceID, job.ProjectID, planID, payload.EpicKey, err.Error()); escalationErr != nil {
			return nil, errors.Join(err, escalationErr)
		}
		return nil, err
	}
	cfg, err := r.projectStore.GetBrainConfig(ctx, job.WorkspaceID, job.ProjectID)
	if err != nil {
		return nil, err
	}
	var candidate projectorchestration.MemoryCandidate
	var provider, model string
	if cfg.LearningMode == "deterministic" {
		candidate = deterministicEpicCheckpointCandidate(evidence)
		provider, model = "deterministic", "deterministic"
	} else {
		if r.brainExecutor == nil {
			return nil, errors.New("project BrainExecutor is unavailable for completed Epic checkpoint")
		}
		encodedEvidence, err := json.Marshal(evidence)
		if err != nil {
			return nil, err
		}
		result, err := r.brainExecutor.Execute(ctx, cfg, encodedEvidence)
		if err != nil {
			if escalationErr := r.recordEpicCheckpointEscalation(ctx, job.WorkspaceID, job.ProjectID, planID, payload.EpicKey, err.Error()); escalationErr != nil {
				return nil, errors.Join(err, escalationErr)
			}
			return nil, err
		}
		provider, model = result.Provider, result.Model
		memories, err := decodeBrainMemories(result.Output)
		if err != nil || len(memories) != 1 {
			if err == nil {
				err = errors.New("BrainExecutor must return one Epic memory checkpoint")
			}
			if escalationErr := r.recordEpicCheckpointEscalation(ctx, job.WorkspaceID, job.ProjectID, planID, payload.EpicKey, err.Error()); escalationErr != nil {
				return nil, errors.Join(err, escalationErr)
			}
			return nil, err
		}
		candidate = memories[0]
	}
	if err := validateEpicCheckpointCandidate(candidate, payload.EpicKey, epicCheckpointNodeKeys(evidence.CompletedNodes)); err != nil {
		if escalationErr := r.recordEpicCheckpointEscalation(ctx, job.WorkspaceID, job.ProjectID, planID, payload.EpicKey, err.Error()); escalationErr != nil {
			return nil, errors.Join(err, escalationErr)
		}
		return nil, err
	}
	evidenceJSON, err := json.Marshal(map[string]any{
		"plan_id": payload.PlanID, "plan_revision": payload.PlanRevision,
		"plan_digest": payload.PlanDigest, "epic_key": payload.EpicKey,
		"completed_node_keys": epicCheckpointNodeKeys(evidence.CompletedNodes),
	})
	if err != nil {
		return nil, err
	}
	source := projectorchestration.MemorySource{
		SourceType: "epic_memory_checkpoint", SourceID: epicCheckpointSourceID(payload.PlanDigest, payload.EpicKey),
		CreatedByType: "agent", Authority: projectorchestration.AuthorityAgentInference,
		Evidence: evidenceJSON, ObservedAt: time.Now().UTC(),
	}
	retention, err := r.projectStore.RetainMemoryGoverned(ctx, job.WorkspaceID, job.ProjectID, candidate, source)
	if err != nil {
		failure := fmt.Errorf("persist Epic memory checkpoint: %w", err)
		if escalationErr := r.recordEpicCheckpointEscalation(ctx, job.WorkspaceID, job.ProjectID, planID, payload.EpicKey, failure.Error()); escalationErr != nil {
			return nil, errors.Join(failure, escalationErr)
		}
		return nil, failure
	}
	if err := r.projectStore.AssessMemoryImpact(ctx, job.WorkspaceID, job.ProjectID, candidate, retention, source); err != nil {
		failure := fmt.Errorf("assess Epic memory checkpoint impact: %w", err)
		if escalationErr := r.recordEpicCheckpointEscalation(ctx, job.WorkspaceID, job.ProjectID, planID, payload.EpicKey, failure.Error()); escalationErr != nil {
			return nil, errors.Join(failure, escalationErr)
		}
		return nil, failure
	}
	return map[string]any{
		"status": "persisted", "epic_key": payload.EpicKey,
		"memory_entry_id": util.UUIDToString(retention.EntryID), "provider": provider, "model": model,
	}, nil
}

func (r *Runtime) loadEpicCheckpointEvidence(
	ctx context.Context,
	job controlPlaneJob,
	payload epicMemoryCheckpointJobPayload,
	epicTitle, epicDescription string,
) (epicCheckpointEvidence, error) {
	evidence := epicCheckpointEvidence{
		Kind: "epic_memory_checkpoint", PlanID: payload.PlanID, PlanRevision: payload.PlanRevision,
		PlanDigest: payload.PlanDigest, SpecificationRevisionID: payload.SpecificationRevisionID,
		EpicKey: payload.EpicKey, EpicTitle: epicTitle, EpicDescription: epicDescription,
		CompletedNodes: make([]epicCheckpointNodeEvidence, 0, 8),
		MemoryContract: map[string]any{
			"canonical_key": "epic-checkpoint." + payload.EpicKey,
			"type":          "memory_checkpoint", "maximum_summary_characters": 1600,
			"supported_only_by_completed_node_evidence": true,
		},
	}
	rows, err := r.pool.Query(ctx, `
		SELECT n.node_key,n.kind,n.title,n.description,n.requirement_ids,n.acceptance_criteria,
		       COALESCE((SELECT content FROM autonomous_project_artifact a
		                 WHERE a.plan_id=n.plan_id AND a.node_id=n.id AND a.artifact_type='implementation_handoff'
	                   AND a.status='active' AND a.valid=TRUE ORDER BY a.created_at DESC,a.id DESC LIMIT 1),'{}'::jsonb),
		       COALESCE((SELECT content FROM autonomous_project_artifact a
		                 WHERE a.plan_id=n.plan_id AND a.node_id=n.id AND a.artifact_type='review'
		                   AND a.status='active' AND a.valid=TRUE ORDER BY a.created_at DESC,a.id DESC LIMIT 1),'{}'::jsonb)
		FROM autonomous_project_plan_node n
		WHERE n.plan_id=$1 AND n.workspace_id=$2 AND n.project_id=$3
		  AND n.parent_epic_key=$4 AND n.status='completed'
		ORDER BY n.node_key LIMIT 121
	`, payload.PlanID, job.WorkspaceID, job.ProjectID, payload.EpicKey)
	if err != nil {
		return evidence, fmt.Errorf("load completed Epic child evidence: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var node epicCheckpointNodeEvidence
		var requirements, criteria, implementation, review []byte
		if err := rows.Scan(&node.NodeKey, &node.Kind, &node.Title, &node.Description,
			&requirements, &criteria, &implementation, &review); err != nil {
			return evidence, err
		}
		if err := json.Unmarshal(requirements, &node.RequirementIDs); err != nil {
			return evidence, err
		}
		if err := json.Unmarshal(criteria, &node.AcceptanceCriteria); err != nil {
			return evidence, err
		}
		node.Implementation = compactEpicArtifact(implementation, "result", "summary", "decisions", "architecture_choices", "changed_files", "risks", "blockers")
		node.Review = compactEpicArtifact(review, "result", "verdict", "summary", "goal_alignment_score", "requirement_attestations", "findings")
		evidence.CompletedNodes = append(evidence.CompletedNodes, node)
	}
	if err := rows.Err(); err != nil {
		return evidence, err
	}
	if len(evidence.CompletedNodes) == 0 {
		return evidence, errors.New("completed Epic has no completed child evidence")
	}
	if len(evidence.CompletedNodes) > 120 {
		return evidence, errors.New("completed Epic exceeds the 120-node checkpoint evidence limit")
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		return evidence, err
	}
	if len(encoded) > epicCheckpointMaxEvidenceBytes {
		return evidence, fmt.Errorf("Epic checkpoint evidence exceeds %d bytes", epicCheckpointMaxEvidenceBytes)
	}
	return evidence, nil
}

func compactEpicArtifact(raw []byte, wrapper string, fields ...string) json.RawMessage {
	var outer map[string]json.RawMessage
	if json.Unmarshal(raw, &outer) != nil {
		return nil
	}
	var object map[string]json.RawMessage
	if wrapper != "" && len(outer[wrapper]) > 0 {
		if json.Unmarshal(outer[wrapper], &object) != nil {
			return nil
		}
	} else {
		object = outer
	}
	selected := make(map[string]json.RawMessage)
	for _, field := range fields {
		if value := object[field]; len(value) > 0 {
			selected[field] = value
		}
	}
	if len(selected) == 0 {
		return nil
	}
	encoded, err := json.Marshal(selected)
	if err != nil {
		return nil
	}
	return encoded
}

func validateEpicCheckpointCandidate(candidate projectorchestration.MemoryCandidate, epicKey string, expectedNodeKeys []string) error {
	wantKey := "epic-checkpoint." + strings.TrimSpace(epicKey)
	if candidate.Type != "memory_checkpoint" || candidate.CanonicalKey != wantKey || strings.TrimSpace(candidate.Subject) == "" ||
		!json.Valid(candidate.Content) || len(candidate.Content) > 8000 || candidate.Confidence < 0.7 || candidate.Importance < 0.7 {
		return errors.New("BrainExecutor returned an invalid Epic memory checkpoint")
	}
	var content struct {
		Summary             string   `json:"summary"`
		CompletedNodeKeys   []string `json:"completed_node_keys"`
		Decisions           []string `json:"decisions"`
		ArchitectureChoices []string `json:"architecture_choices"`
		OpenRisks           []string `json:"open_risks"`
	}
	if err := json.Unmarshal(candidate.Content, &content); err != nil || strings.TrimSpace(content.Summary) == "" || len(content.CompletedNodeKeys) == 0 {
		return errors.New("BrainExecutor Epic checkpoint must include a summary and completed node keys")
	}
	if len(content.Summary) > 1600 || len(content.Decisions)+len(content.ArchitectureChoices)+len(content.OpenRisks) > 30 {
		return errors.New("BrainExecutor Epic checkpoint exceeds its content limits")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(candidate.Content, &fields); err != nil {
		return err
	}
	for key := range fields {
		switch key {
		case "summary", "completed_node_keys", "decisions", "architecture_choices", "open_risks":
		default:
			return fmt.Errorf("BrainExecutor Epic checkpoint contains unsupported field %q", key)
		}
	}
	want := make(map[string]struct{}, len(expectedNodeKeys))
	for _, key := range expectedNodeKeys {
		want[key] = struct{}{}
	}
	got := make(map[string]struct{}, len(content.CompletedNodeKeys))
	for _, key := range content.CompletedNodeKeys {
		if _, ok := want[key]; !ok {
			return fmt.Errorf("BrainExecutor Epic checkpoint names unknown completed node %q", key)
		}
		got[key] = struct{}{}
	}
	if len(got) != len(want) || len(content.CompletedNodeKeys) != len(want) {
		return errors.New("BrainExecutor Epic checkpoint must cover every completed child node exactly once")
	}
	return nil
}

func deterministicEpicCheckpointCandidate(evidence epicCheckpointEvidence) projectorchestration.MemoryCandidate {
	completed := make([]string, 0, len(evidence.CompletedNodes))
	decisions := make([]string, 0, 12)
	architectures := make([]string, 0, 12)
	riskSet := map[string]struct{}{}
	for _, node := range evidence.CompletedNodes {
		completed = append(completed, node.NodeKey)
		var implementation map[string]json.RawMessage
		if json.Unmarshal(node.Implementation, &implementation) == nil {
			var values []string
			_ = json.Unmarshal(implementation["decisions"], &values)
			decisions = appendUniqueLimited(decisions, values, 12)
			values = nil
			_ = json.Unmarshal(implementation["architecture_choices"], &values)
			architectures = appendUniqueLimited(architectures, values, 12)
			values = nil
			_ = json.Unmarshal(implementation["risks"], &values)
			for _, value := range values {
				if value = strings.TrimSpace(value); value != "" {
					riskSet[value] = struct{}{}
				}
			}
		}
	}
	risks := make([]string, 0, len(riskSet))
	for value := range riskSet {
		risks = append(risks, value)
		if len(risks) == 12 {
			break
		}
	}
	content, _ := json.Marshal(map[string]any{
		"summary":             fmt.Sprintf("Completed Epic %q with %d child nodes. Use the recorded decisions and architecture choices as context for dependent Epics.", evidence.EpicTitle, len(completed)),
		"completed_node_keys": completed, "decisions": decisions,
		"architecture_choices": architectures, "open_risks": risks,
	})
	return projectorchestration.MemoryCandidate{
		CanonicalKey: "epic-checkpoint." + evidence.EpicKey, Type: "memory_checkpoint",
		Subject: "Completed Epic checkpoint: " + evidence.EpicTitle,
		Content: content, Confidence: 1, Importance: 0.95,
	}
}

func appendUniqueLimited(target []string, source []string, limit int) []string {
	seen := make(map[string]struct{}, len(target)+len(source))
	for _, value := range target {
		seen[strings.ToLower(value)] = struct{}{}
	}
	for _, value := range source {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if value == "" || len(target) >= limit {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		target = append(target, value)
	}
	return target
}

func epicCheckpointNodeKeys(nodes []epicCheckpointNodeEvidence) []string {
	keys := make([]string, 0, len(nodes))
	for _, node := range nodes {
		keys = append(keys, node.NodeKey)
	}
	return keys
}

func (r *Runtime) recordEpicCheckpointEscalation(
	ctx context.Context,
	workspaceID, projectID, planID pgtype.UUID,
	epicKey, reason string,
) error {
	contextJSON, err := json.Marshal(map[string]any{
		"epic_key": epicKey, "category": "epic_memory_checkpoint", "reason": reason,
	})
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO autonomous_project_escalation (
			workspace_id,project_id,plan_id,category,severity,summary,context
		)
		SELECT $1,$2,$3,'quality_policy','high',$4,$5
		WHERE NOT EXISTS (
			SELECT 1 FROM autonomous_project_escalation
			WHERE workspace_id=$1 AND project_id=$2 AND plan_id=$3
			  AND category='quality_policy' AND status IN ('open','acknowledged')
			  AND context->>'epic_key'=$6 AND context->>'category'='epic_memory_checkpoint'
		)
	`, workspaceID, projectID, nullableUUID(planID),
		fmt.Sprintf("Completed Epic %q could not produce its required memory checkpoint.", epicKey), contextJSON, epicKey)
	return err
}
