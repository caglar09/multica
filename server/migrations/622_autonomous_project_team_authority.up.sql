ALTER TABLE autonomous_project_team_member
ADD COLUMN IF NOT EXISTS authority_boundary JSONB NOT NULL DEFAULT '{}'::jsonb;

UPDATE autonomous_project_team_member
SET authority_boundary = CASE role
    WHEN 'product_manager' THEN '{"allowed_write_globs":["docs/PRD.md","docs/ROADMAP.md"],"can_execute_shell":false,"can_mutate_repo":false,"can_approve_qa":false}'::jsonb
    WHEN 'solution_architect' THEN '{"allowed_write_globs":["docs/ARCHITECTURE.md","docs/architecture/**"],"can_execute_shell":false,"can_mutate_repo":true,"can_approve_qa":false}'::jsonb
    WHEN 'frontend_engineer' THEN '{"allowed_write_globs":["apps/web/**","apps/desktop/**","packages/ui/**","packages/views/**","packages/core/**"],"can_execute_shell":true,"can_mutate_repo":true,"can_approve_qa":false}'::jsonb
    WHEN 'backend_engineer' THEN '{"allowed_write_globs":["server/**","packages/core/**"],"can_execute_shell":true,"can_mutate_repo":true,"can_approve_qa":false}'::jsonb
    WHEN 'fullstack_engineer' THEN '{"allowed_write_globs":["apps/web/**","apps/desktop/**","packages/ui/**","packages/views/**","packages/core/**","server/**"],"can_execute_shell":true,"can_mutate_repo":true,"can_approve_qa":false}'::jsonb
    WHEN 'mobile_engineer' THEN '{"allowed_write_globs":["apps/mobile/**","packages/core/**"],"can_execute_shell":true,"can_mutate_repo":true,"can_approve_qa":false}'::jsonb
    WHEN 'code_reviewer' THEN '{"allowed_write_globs":[],"can_execute_shell":false,"can_mutate_repo":false,"can_approve_qa":false}'::jsonb
    WHEN 'qa_engineer' THEN '{"allowed_write_globs":["e2e/**","**/*.test.*","*_test.go"],"can_execute_shell":true,"can_mutate_repo":true,"can_approve_qa":true}'::jsonb
    WHEN 'documentation_agent' THEN '{"allowed_write_globs":["docs/**","README.md","CHANGELOG.md"],"can_execute_shell":false,"can_mutate_repo":true,"can_approve_qa":false}'::jsonb
    ELSE '{}'::jsonb
END
WHERE authority_boundary = '{}'::jsonb;
