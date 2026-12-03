ALTER TABLE autonomous_project_doc_sync_inbox
    ADD COLUMN IF NOT EXISTS staged_change_request_id UUID,
    ADD COLUMN IF NOT EXISTS staged_plan_id UUID;
