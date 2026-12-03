ALTER TABLE autonomous_project_change_set
    ADD COLUMN IF NOT EXISTS approved_review_artifact_id UUID;
