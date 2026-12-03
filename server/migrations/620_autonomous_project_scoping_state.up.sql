CREATE TABLE IF NOT EXISTS autonomous_project_scoping_state (
    workspace_id UUID NOT NULL,
    project_id UUID NOT NULL,
    readiness_score INTEGER NOT NULL DEFAULT 0 CHECK (readiness_score BETWEEN 0 AND 100),
    missing_dimensions JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(missing_dimensions) = 'array'),
    turn_count INTEGER NOT NULL DEFAULT 0 CHECK (turn_count >= 0),
    draft_spec JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(draft_spec) = 'object'),
    questions JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(questions) = 'array'),
    status TEXT NOT NULL DEFAULT 'needs_input' CHECK (status IN ('needs_input', 'ready_for_approval')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace_id, project_id)
);
