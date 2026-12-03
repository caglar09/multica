CREATE UNIQUE INDEX CONCURRENTLY autonomous_project_doc_sync_inbox_dedupe_idx
ON autonomous_project_doc_sync_inbox (workspace_id, project_id, daemon_id, document_path, content_digest)
WHERE status = 'awaiting_approval';
