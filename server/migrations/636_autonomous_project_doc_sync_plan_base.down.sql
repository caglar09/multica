ALTER TABLE autonomous_project_doc_sync_inbox
    DROP COLUMN IF EXISTS staged_base_plan_digest,
    DROP COLUMN IF EXISTS staged_base_plan_revision,
    DROP COLUMN IF EXISTS staged_base_plan_id;
