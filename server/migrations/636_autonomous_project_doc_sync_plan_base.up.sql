ALTER TABLE autonomous_project_doc_sync_inbox
    ADD COLUMN staged_base_plan_id UUID,
    ADD COLUMN staged_base_plan_revision BIGINT,
    ADD COLUMN staged_base_plan_digest TEXT CHECK (staged_base_plan_digest IS NULL OR staged_base_plan_digest ~ '^[0-9a-f]{64}$');
