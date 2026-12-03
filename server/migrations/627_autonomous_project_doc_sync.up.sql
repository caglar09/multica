CREATE TABLE autonomous_project_doc_sync_state (
    workspace_id UUID NOT NULL,
    project_id UUID NOT NULL,
    daemon_id TEXT NOT NULL,
    document_path TEXT NOT NULL CHECK (document_path IN ('docs/PRD.md','docs/ARCHITECTURE.md','docs/TASKS.md','.multica/contract.lock.json')),
    last_synced_digest TEXT CHECK (last_synced_digest IS NULL OR last_synced_digest ~ '^[0-9a-f]{64}$'),
    spec_revision BIGINT,
    plan_revision BIGINT,
    sync_status TEXT NOT NULL DEFAULT 'pending' CHECK (sync_status IN ('pending','synced','conflict','failed')),
    conflict_details JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, project_id, daemon_id, document_path)
);

CREATE TABLE autonomous_project_doc_sync_outbox (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    workspace_id UUID NOT NULL,
    project_id UUID NOT NULL,
    target_daemon_id TEXT NOT NULL,
    event_type TEXT NOT NULL CHECK (event_type IN ('render_canonical_docs')),
    event_key TEXT NOT NULL,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at TIMESTAMPTZ,
    lease_until TIMESTAMPTZ,
    lease_token UUID,
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    UNIQUE (workspace_id, project_id, target_daemon_id, event_key)
);
