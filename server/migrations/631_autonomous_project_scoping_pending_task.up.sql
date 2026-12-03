ALTER TABLE autonomous_project_scoping_state
    ADD COLUMN IF NOT EXISTS pending_task_id UUID;

ALTER TABLE autonomous_project_scoping_state
    DROP CONSTRAINT IF EXISTS autonomous_project_scoping_state_status_check;

ALTER TABLE autonomous_project_scoping_state
    ADD CONSTRAINT autonomous_project_scoping_state_status_check
    CHECK (status IN ('needs_input', 'processing', 'ready_for_approval'));
