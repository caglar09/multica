ALTER TABLE autonomous_project_plan_node
    ADD COLUMN IF NOT EXISTS evidence_gate_enforced BOOLEAN NOT NULL DEFAULT TRUE;

UPDATE autonomous_project_plan_node
SET evidence_gate_enforced = FALSE
WHERE materialized_issue_id IS NOT NULL
  AND status IN ('running', 'verification', 'blocked');
