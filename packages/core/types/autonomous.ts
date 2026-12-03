import type { PortableProjectSpecification } from "./project";

export type AutonomousHealthStatus = "idle" | "ready" | "running" | "paused" | "attention";

export interface AutonomousProjectControl {
  paused: boolean;
  cancelled_at?: string | null;
  paused_at: string | null;
  replan_requested_at: string | null;
  replan_completed_at: string | null;
  last_error: string | null;
}

export interface AutonomousTeamMember {
  role: string;
  family: string;
  agent_id: string;
  agent_name: string;
  capabilities: string[];
  responsibilities: string[];
  reason: string;
  active: boolean;
  current_task_id: string | null;
  current_task_title: string | null;
  current_task_status: string | null;
  created_at: string;
}

export interface AutonomousTeam {
  id: string;
  squad_id: string;
  leader_agent_id: string;
  leader_name: string;
  intent: string;
  status: string;
  planner_name: string;
  planner_model: string | null;
  plan_revision: number;
  last_planned_at: string | null;
  updated_at: string;
  members: AutonomousTeamMember[];
}

export interface AutonomousWorkflowAction {
  id: string;
  run_id: string;
  action_type: string;
  status: string;
  attempts: number;
  max_attempts: number;
  last_error: string | null;
  created_at: string;
  updated_at: string;
}

export interface AutonomousWorkflowRun {
  id: string;
  issue_id: string;
  issue_title: string;
  state: string;
  revision: number;
  review_cycles: number;
  owner_agent_id: string | null;
  owner_agent_name: string | null;
  reviewer_agent_id: string | null;
  reviewer_agent_name: string | null;
  pending_actions: number;
  failed_actions: number;
  updated_at: string;
}

export interface AutonomousActivityItem {
  id: string;
  type: string;
  title: string;
  detail?: string;
  issue_id?: string;
  agent_id?: string;
  metadata?: Record<string, unknown>;
  created_at: string;
}

export interface AutonomousTeamPlanRole {
  role: string;
  family: string;
  display_name: string;
  capabilities?: string[];
  responsibilities?: string[];
  reason?: string;
  required?: boolean;
  authority?: {
    allowed_write_globs: string[];
    forbidden_globs?: string[];
    can_execute_shell: boolean;
    can_mutate_repo: boolean;
    can_approve_qa: boolean;
  };
}

export interface AutonomousTeamPlan {
  version?: number;
  intent?: string;
  summary?: string;
  implementation_role?: string;
  route_role?: string;
  planner_name?: string;
  planner_model?: string;
  roles?: AutonomousTeamPlanRole[];
}

export interface AutonomousProjectBootstrap {
  autonomy_mode: "standard" | "autonomous";
  autonomy_level: "assisted" | "development" | "delivery" | "closed_loop";
  brief: string;
  knowledge: Array<{
    kind: string;
    title: string;
    content: string;
  }>;
  policy: Record<string, unknown>;
  budget: Record<string, unknown>;
  status: string;
  updated_at: string;
}

export interface AutonomousTeamDraft {
  status: "awaiting_configuration" | "provisioning" | "applied";
  planner_name: string;
  planner_model: string | null;
  plan: AutonomousTeamPlan;
  default_runtime_id: string | null;
  default_skill_ids: string[];
  created_at: string;
  updated_at: string;
  selection_digest?: string;
  continuation_started_at: string | null;
  continuation_completed_at: string | null;
}

export interface AutonomousRuntimeOption {
  id: string;
  name: string;
  provider: string;
  runtime_mode: string;
  status: string;
}

export interface AutonomousSkillOption {
  id: string;
  name: string;
  description: string;
}

export type AutonomousSkillMode = "inherit" | "custom";

export interface AutonomousRoleRuntimeAssignment {
  role: string;
  runtime_id: string;
  model?: string;
  skill_mode: AutonomousSkillMode;
  skill_ids: string[];
}

export interface AutonomousDecision {
  id: string;
  source_type: string;
  source_id: string;
  source_revision: string;
  planner_name: string;
  planner_model: string | null;
  plan: AutonomousTeamPlan;
  created_at: string;
}

export interface AutonomousProjectHealth {
  status: AutonomousHealthStatus;
  active_workflows: number;
  blocked: number;
  failed_actions: number;
  waiting: number;
  resumable: number;
}

export type AutonomousBrainRuntimeMode = "inherit_mika" | "custom";
export type AutonomousBrainLearningMode = "deterministic" | "assisted" | "adaptive";

export interface AutonomousBrainConfig {
  enabled: boolean;
  runtime_mode: AutonomousBrainRuntimeMode;
  runtime_id: string | null;
  model: string | null;
  thinking_level: string | null;
  service_tier: string | null;
  learning_mode: AutonomousBrainLearningMode;
  active_memories: number;
  superseded_memories: number;
  pending_learning_jobs: number;
  deferred_learning_jobs: number;
}

export interface UpdateAutonomousBrainConfig {
  enabled: boolean;
  runtime_mode: AutonomousBrainRuntimeMode;
  runtime_id?: string;
  model?: string;
  thinking_level?: string;
  service_tier?: string;
  learning_mode: AutonomousBrainLearningMode;
}


export interface AutonomousProjectPlanNode {
  id: string;
  key: string;
  is_epic: boolean;
  parent_epic_key: string | null;
  kind: string;
  title: string;
  description?: string;
  status: string;
  priority: number;
  risk: string;
  required_role_family: string | null;
  required_capabilities?: string[];
  assigned_role: string | null;
  assigned_agent_id: string | null;
  materialized_issue_id: string | null;
  attempt: number;
  max_attempts: number;
  blocked_category: string | null;
  blocked_reason: string | null;
  issue_status: string | null;
  workflow_state: string | null;
  acceptance_criteria: string[];
  requirement_ids: string[];
  updated_at: string;
}

export interface AutonomousProjectScopingQuestion {
  id: string;
  question: string;
  suggested_answers: string[];
}

export interface AutonomousProjectScopingState {
  status: "needs_input" | "processing" | "ready_for_approval" | "approved" | "unknown";
  readiness_score: number;
  missing_dimensions: string[];
  turn_count: number;
  questions: AutonomousProjectScopingQuestion[];
  specification?: PortableProjectSpecification;
  pending_task_id?: string | null;
  session_id?: string;
  task_id?: string;
}

export interface ApproveAutonomousProjectScopingResponse {
  approved: boolean;
  specification_revision_id: string;
  specification_revision: number;
  specification_digest: string;
}

export interface AutonomousProjectDocSyncInboxItem {
  id: number;
  path: string;
  content: string;
  digest: string;
  previous_digest?: string | null;
  status: string;
  observed_at: string;
  suggested_specification?: PortableProjectSpecification;
  suggested_changed_fields?: string[];
  suggested_plan?: {
    goal: string;
    specification: Record<string, unknown>;
    policy: Record<string, unknown>;
    nodes: Array<Record<string, unknown>>;
    edges: Array<Record<string, unknown>>;
  };
  parse_error?: string;
}

export interface AutonomousProjectDocSyncInboxResponse {
  items: AutonomousProjectDocSyncInboxItem[];
  conflicts: AutonomousProjectDocSyncConflict[];
  current_specification?: {
    revision: number;
    digest: string;
    specification: PortableProjectSpecification | null;
  } | null;
  current_plan?: {
    revision: number;
    digest: string;
    status: string;
    plan: {
      goal: string;
      specification: Record<string, unknown>;
      policy: Record<string, unknown>;
      nodes: Array<Record<string, unknown>>;
      edges: Array<Record<string, unknown>>;
    };
  } | null;
}

export interface AutonomousProjectDocSyncSummary {
  status: "synced" | "syncing" | "conflict" | "failed" | "unknown";
  pending_outbox: number;
  pending_inbox: number;
  documents: Array<{
    daemon_id: string;
    path: string;
    status: string;
    updated_at: string;
  }>;
}

export interface AutonomousProjectDocSyncStatusResponse {
  sync: AutonomousProjectDocSyncSummary;
}

export type ReviewAutonomousProjectDocSyncDecision =
  | {
      decision: "reject";
      content_digest: string;
    }
  | {
      decision: "stage_specification";
      content_digest: string;
      rationale: string;
      base_specification_revision: number;
      base_specification_digest: string;
      changed_fields: string[];
      specification: PortableProjectSpecification;
      base_plan_revision?: never;
      base_plan_digest?: never;
      plan?: never;
    }
  | {
      decision: "stage_specification";
      content_digest: string;
      rationale: string;
      base_specification_revision: number;
      base_specification_digest: string;
      changed_fields: string[];
      specification: PortableProjectSpecification;
      base_plan_revision: number;
      base_plan_digest: string;
      plan: {
        goal: string;
        specification: Record<string, unknown>;
        policy: Record<string, unknown>;
        nodes: Array<Record<string, unknown>>;
        edges: Array<Record<string, unknown>>;
      };
    }
  | {
      decision: "stage_plan";
      content_digest: string;
      rationale: string;
      base_plan_revision: number;
      base_plan_digest: string;
      base_specification_revision: number;
      base_specification_digest: string;
      plan: {
        goal: string;
        specification: Record<string, unknown>;
        policy: Record<string, unknown>;
        nodes: Array<Record<string, unknown>>;
        edges: Array<Record<string, unknown>>;
      };
    };

export interface ReviewAutonomousProjectDocSyncResponse {
  status: "rejected" | "staged";
  change_request_id?: string;
  specification_revision_id?: string;
  specification_revision?: number;
  specification_digest?: string;
  plan_id?: string;
  plan_revision?: number;
  plan_digest?: string;
}

export interface AutonomousProjectDocSyncConflict {
  daemon_id: string;
  path: string;
  details: Record<string, string>;
  updated_at: string;
}

export interface AutonomousProjectDeliverableReview {
  status: string;
  evidence_digest: string;
  requires_human_review: boolean;
  risk: string;
  diff_files: number;
  diff_lines: number;
  evidence: Record<string, unknown>;
}

export interface AutonomousProjectRequirement {
  id: string;
  text: string;
  rationale: string;
  source: string;
}

export interface AutonomousProjectPlanEdge {
  from: string;
  to: string;
  type: "hard" | "soft" | "artifact" | string;
  required_artifact_type?: string;
}

export interface AutonomousProjectPlanSnapshot {
  id: string;
  revision: number;
  goal: string;
  status: string;
  plan_digest: string;
  approved_at: string | null;
  approved_by: string | null;
  planner_name: string;
  planner_model: string | null;
  specification: {
    summary?: string;
    requirements?: string[];
    requirement_details?: AutonomousProjectRequirement[];
    non_functional_requirements?: string[];
    constraints?: string[];
    non_goals?: string[];
    definition_of_done?: string[];
    acceptance_expectations?: string[];
    [key: string]: unknown;
  };
  policy: Record<string, unknown>;
  nodes: AutonomousProjectPlanNode[];
  edges: AutonomousProjectPlanEdge[];
  updated_at: string;
}

export interface ApproveAutonomousProjectPlanResponse {
  approved: boolean;
  plan_digest: string;
  status: string;
}

export interface AutonomousQualityGate {
  id: string;
  node_id: string;
  gate_type: string;
  status: string;
  required: boolean;
  evidence: Record<string, unknown>;
  last_error: string | null;
  updated_at: string;
}

export interface AutonomousProjectDeployment {
  id: string;
  environment: string;
  status: string;
  commit_sha: string | null;
  manifest_digest: string | null;
  updated_at: string;
}

export interface AutonomousEscalation {
  id: string;
  node_id: string | null;
  category: string;
  status: string;
  severity: string;
  summary: string;
  context: Record<string, unknown>;
  resolution?: Record<string, unknown>;
  opened_at: string;
  resolved_at: string | null;
}

export interface AutonomousDiagnostic {
  code: string;
  severity: "info" | "warning" | "error" | string;
  title: string;
  detail: string;
  node_key?: string;
  issue_id?: string;
  issue_title?: string;
  action_id?: string;
  task_id?: string;
  resume_action?:
    | "restart_workflow"
    | "resume_project"
    | "replan"
    | "retry_action"
    | "rerun_issue"
    | "resolve_escalation"
    | string;
  can_resume: boolean;
  metadata?: Record<string, unknown>;
  updated_at: string;
}

export interface AutonomousBudget {
  token_limit: number | null;
  runtime_seconds_limit: number | null;
  cost_microunits_limit: number | null;
  max_parallel_nodes: number;
  max_total_attempts: number;
  tokens_used: number;
  runtime_seconds_used: number;
  cost_microunits_used: number;
  total_attempts: number;
}

export interface AutonomousProjectApprovalHistoryEntry {
  id: string;
  revision: number | null;
  digest: string;
  decision: "approved" | "rejected" | "unknown";
  actor_type: "human" | "system" | "unknown";
  actor_display: string;
  rationale: string;
  origin: "local" | "imported" | "unknown";
  acted_at: string;
}

export interface AutonomousProjectSpecificationApproval {
  revision_id: string;
  revision: number;
  digest: string;
  source_kind: string;
  status: "awaiting_approval" | "approved" | "rejected";
  is_proposal: boolean;
  change_request_id: string | null;
  specification: PortableProjectSpecification;
  approval_history: AutonomousProjectApprovalHistoryEntry[];
}

export interface AutonomousProjectSnapshot {
  partial: boolean;
  missing_sections: string[];
  enabled: boolean;
  control: AutonomousProjectControl;
  health: AutonomousProjectHealth;
  bootstrap: AutonomousProjectBootstrap | null;
  draft: AutonomousTeamDraft | null;
  runtimes: AutonomousRuntimeOption[];
  skills: AutonomousSkillOption[];
  team: AutonomousTeam | null;
  workflows: AutonomousWorkflowRun[];
  actions: AutonomousWorkflowAction[];
  activity: AutonomousActivityItem[];
  decisions: AutonomousDecision[];
  plan: AutonomousProjectPlanSnapshot | null;
  specification: AutonomousProjectSpecificationApproval | null;
  scoping?: AutonomousProjectScopingState | null;
  deliverable_reviews?: Record<string, AutonomousProjectDeliverableReview>;
  quality_gates: AutonomousQualityGate[];
  deployments: AutonomousProjectDeployment[];
  escalations: AutonomousEscalation[];
  diagnostics: AutonomousDiagnostic[];
  budget: AutonomousBudget | null;
  brain: AutonomousBrainConfig | null;
}

export interface ProjectLeaderChat {
  session: { id: string; agent_id: string; project_id: string; status: string };
  leader: { id: string; name: string; status: string; runtime_id: string; model: string };
  can_chat: boolean;
  can_approve: boolean;
}

export interface ProjectLeaderChangeRequest {
  id: string;
  state: string;
  request_text: string;
  proposal: Record<string, unknown> | null;
  impact: Record<string, unknown> | null;
  base_plan_id: string;
  applied_plan_id: string;
  error: string;
  created_at: string;
  updated_at: string;
}
