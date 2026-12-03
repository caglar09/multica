CREATE INDEX CONCURRENTLY idx_autonomous_project_doc_sync_state_pending
    ON autonomous_project_doc_sync_state (workspace_id, project_id, daemon_id, document_path)
    WHERE sync_status <> 'synced';
