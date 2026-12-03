ALTER TABLE autonomous_project_scoping_state
    DROP CONSTRAINT IF EXISTS autonomous_project_scoping_state_status_check;

UPDATE autonomous_project_scoping_state
SET status='needs_input', pending_task_id=NULL
WHERE status='processing';

ALTER TABLE autonomous_project_scoping_state
    ADD CONSTRAINT autonomous_project_scoping_state_status_check
    CHECK (status IN ('needs_input', 'ready_for_approval'));

ALTER TABLE autonomous_project_scoping_state
    DROP COLUMN IF EXISTS pending_task_id;
