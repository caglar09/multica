CREATE INDEX CONCURRENTLY idx_autonomous_project_doc_sync_outbox_ready
    ON autonomous_project_doc_sync_outbox (target_daemon_id, created_at, id)
    WHERE delivered_at IS NULL;
