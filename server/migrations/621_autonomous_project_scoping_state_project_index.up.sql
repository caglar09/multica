CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_autonomous_project_scoping_state_project
ON autonomous_project_scoping_state (project_id, updated_at DESC);
