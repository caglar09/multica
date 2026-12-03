ALTER TABLE autonomous_project_brain_entry
    DROP CONSTRAINT IF EXISTS autonomous_project_brain_entry_entry_type_check;

ALTER TABLE autonomous_project_brain_entry
    ADD CONSTRAINT autonomous_project_brain_entry_entry_type_check
    CHECK (entry_type IN (
        'requirement', 'constraint', 'assumption', 'fact', 'architecture_decision',
        'product_decision', 'risk', 'dependency', 'repository_fact', 'lesson',
        'memory_checkpoint'
    ));
