UPDATE autonomous_project_scoping_state
SET status='ready_for_approval'
WHERE status='approved';

ALTER TABLE autonomous_project_scoping_state
    DROP CONSTRAINT IF EXISTS autonomous_project_scoping_state_status_check;

ALTER TABLE autonomous_project_scoping_state
    ADD CONSTRAINT autonomous_project_scoping_state_status_check
    CHECK (status IN ('needs_input', 'processing', 'ready_for_approval'));
