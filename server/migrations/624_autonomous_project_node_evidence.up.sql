ALTER TABLE autonomous_project_plan_node
    ADD COLUMN IF NOT EXISTS evidence_bundle JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS evidence_digest TEXT,
    ADD COLUMN IF NOT EXISTS human_review_required BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE autonomous_project_plan_node
    DROP CONSTRAINT IF EXISTS autonomous_project_plan_node_status_check;

ALTER TABLE autonomous_project_plan_node
    ADD CONSTRAINT autonomous_project_plan_node_status_check
    CHECK (status IN ('pending', 'ready', 'running', 'verification', 'awaiting_human_review', 'completed', 'blocked', 'failed', 'cancelled'));

ALTER TABLE autonomous_project_plan_node
    DROP CONSTRAINT IF EXISTS autonomous_project_plan_node_evidence_digest_check;

ALTER TABLE autonomous_project_plan_node
    ADD CONSTRAINT autonomous_project_plan_node_evidence_digest_check
    CHECK (evidence_digest IS NULL OR evidence_digest ~ '^[0-9a-f]{64}$');
