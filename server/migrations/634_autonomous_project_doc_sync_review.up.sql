ALTER TABLE autonomous_project_doc_sync_inbox
    DROP CONSTRAINT autonomous_project_doc_sync_inbox_status_check;
ALTER TABLE autonomous_project_doc_sync_inbox
    ADD CONSTRAINT autonomous_project_doc_sync_inbox_status_check
    CHECK (status IN ('awaiting_approval','staged','accepted','rejected'));
ALTER TABLE autonomous_project_doc_sync_inbox
    ADD COLUMN staged_change_request_id UUID,
    ADD COLUMN staged_plan_id UUID;
