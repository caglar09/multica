ALTER TABLE autonomous_project_plan_node
    DROP CONSTRAINT IF EXISTS autonomous_project_plan_node_evidence_digest_check;

ALTER TABLE autonomous_project_plan_node
    DROP CONSTRAINT IF EXISTS autonomous_project_plan_node_status_check;

ALTER TABLE autonomous_project_plan_node
    ADD CONSTRAINT autonomous_project_plan_node_status_check
    CHECK (status IN ('pending', 'ready', 'running', 'verification', 'completed', 'blocked', 'failed', 'cancelled'));

ALTER TABLE autonomous_project_plan_node
    DROP COLUMN IF EXISTS evidence_bundle,
    DROP COLUMN IF EXISTS evidence_digest,
    DROP COLUMN IF EXISTS human_review_required;
