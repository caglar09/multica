ALTER TABLE autonomous_project_approval_event
    DROP CONSTRAINT IF EXISTS autonomous_project_approval_event_subject_type_check;

ALTER TABLE autonomous_project_approval_event
    ADD CONSTRAINT autonomous_project_approval_event_subject_type_check
    CHECK (subject_type IN (
        'specification_revision', 'plan', 'team_draft', 'planning_start',
        'change_request', 'escalation', 'release_manifest', 'import_adoption',
        'manual_issue', 'task_deliverable'
    ));
