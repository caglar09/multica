ALTER TABLE autonomous_project_doc_sync_inbox
    DROP COLUMN IF EXISTS staged_plan_id,
    DROP COLUMN IF EXISTS staged_change_request_id;
ALTER TABLE autonomous_project_doc_sync_inbox
    DROP CONSTRAINT IF EXISTS autonomous_project_doc_sync_inbox_status_check;
ALTER TABLE autonomous_project_doc_sync_inbox
    ADD CONSTRAINT autonomous_project_doc_sync_inbox_status_check
    CHECK (status IN ('awaiting_approval','accepted','rejected'));
