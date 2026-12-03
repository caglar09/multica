CREATE OR REPLACE FUNCTION autonomous_project_node_evidence_digest(target_node_id UUID)
RETURNS TEXT LANGUAGE SQL STABLE AS $$
    SELECT CASE
        WHEN n.evidence_bundle = '{}'::jsonb THEN NULL
        ELSE encode(digest(convert_to((n.evidence_bundle - 'evidence_digest')::text, 'UTF8'), 'sha256'), 'hex')
    END
    FROM autonomous_project_plan_node n
    WHERE n.id = target_node_id;
$$;

CREATE OR REPLACE FUNCTION autonomous_project_node_has_deliverable_approval(target_node_id UUID)
RETURNS BOOLEAN LANGUAGE SQL STABLE AS $$
    SELECT CASE
        WHEN NOT n.evidence_gate_enforced THEN TRUE
        ELSE EXISTS (
            SELECT 1
            FROM autonomous_project_approval_event e
            WHERE e.workspace_id = n.workspace_id
              AND e.project_id = n.project_id
              AND e.subject_type = 'task_deliverable'
              AND e.subject_id = n.id::text
              AND e.subject_digest = n.evidence_digest
              AND e.decision = 'approved'
              AND ((n.human_review_required AND e.actor_type = 'human' AND e.origin = 'local')
                OR (NOT n.human_review_required AND e.actor_type = 'system'
                    AND e.policy_ref = 'qa_verified_low_risk_auto_merge' AND e.origin = 'local'))
        )
    END
    FROM autonomous_project_plan_node n
    WHERE n.id = target_node_id
      AND (NOT n.evidence_gate_enforced OR (
          n.evidence_bundle <> '{}'::jsonb
          AND n.evidence_digest = autonomous_project_node_evidence_digest(n.id)
      ));
$$;

CREATE OR REPLACE FUNCTION autonomous_project_plan_node_completion_guard()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'completed'
       AND NEW.kind IN ('implementation', 'migration', 'integration')
       AND NEW.evidence_gate_enforced THEN
        IF NEW.evidence_bundle = '{}'::jsonb THEN
            RAISE EXCEPTION 'autonomous plan node cannot complete without sealed task evidence'
                USING ERRCODE = '55000';
        END IF;
        IF NEW.evidence_digest IS DISTINCT FROM autonomous_project_node_evidence_digest(NEW.id) THEN
            RAISE EXCEPTION 'autonomous plan node has no current sealed evidence'
                USING ERRCODE = '55000';
        END IF;
        IF NOT autonomous_project_node_has_deliverable_approval(NEW.id) THEN
            RAISE EXCEPTION 'autonomous plan node has no matching deliverable approval'
                USING ERRCODE = '55000';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS autonomous_project_plan_node_completion_guard ON autonomous_project_plan_node;
CREATE TRIGGER autonomous_project_plan_node_completion_guard
BEFORE UPDATE OF status ON autonomous_project_plan_node
FOR EACH ROW EXECUTE FUNCTION autonomous_project_plan_node_completion_guard();
