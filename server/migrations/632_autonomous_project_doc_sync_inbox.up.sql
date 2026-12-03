CREATE TABLE autonomous_project_doc_sync_inbox (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    workspace_id UUID NOT NULL,
    project_id UUID NOT NULL,
    daemon_id TEXT NOT NULL,
    document_path TEXT NOT NULL CHECK (document_path IN ('docs/PRD.md','docs/ARCHITECTURE.md','docs/TASKS.md','.multica/contract.lock.json')),
    content TEXT NOT NULL,
    content_digest TEXT NOT NULL CHECK (content_digest ~ '^[0-9a-f]{64}$'),
    last_synced_digest TEXT CHECK (last_synced_digest IS NULL OR last_synced_digest ~ '^[0-9a-f]{64}$'),
    status TEXT NOT NULL DEFAULT 'awaiting_approval' CHECK (status IN ('awaiting_approval','accepted','rejected')),
    observed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    reviewed_at TIMESTAMPTZ,
    reviewed_by UUID
);
