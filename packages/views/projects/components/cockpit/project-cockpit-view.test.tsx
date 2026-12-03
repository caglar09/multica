import { describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type {
  Project,
  AutonomousProjectSnapshot,
  ProjectLeaderChangeRequest,
} from "@multica/core/types";
import { renderWithI18n } from "../../../test/i18n";
import { ProjectCockpitView } from "./project-cockpit-view";
import { DecisionGateWidget } from "./widgets/decision-gate-widget";
import { WorkWaitingWidget } from "./widgets/execution-overview-widgets";

vi.mock("@multica/core/projects", () => ({
  usePauseAutonomousProject: () => ({
    mutate: vi.fn(),
    isPending: false,
  }),
  useResumeAutonomousProject: () => ({
    mutate: vi.fn(),
    isPending: false,
  }),
  useReplanAutonomousProject: () => ({
    mutate: vi.fn(),
    isPending: false,
  }),
}));

vi.mock("@multica/core/paths", () => ({
  useWorkspacePaths: () => ({
    agentDetail: (id: string) => `/workspace/agents/${id}`,
    agents: () => "/workspace/agents",
  }),
}));

vi.mock("../../../navigation", () => ({
  useNavigation: () => ({
    push: vi.fn(),
    replace: vi.fn(),
  }),
}));

vi.mock("../../../common/actor-avatar", () => ({
  ActorAvatar: () => <div data-testid="actor-avatar" />,
}));

const MOCK_PROJECT: Project = {
  id: "project-1",
  workspace_id: "workspace-1",
  title: "E-Commerce Core Overhaul",
  description: "Modernizing payment processing & autonomous squad orchestration",
  icon: null,
  status: "in_progress",
  priority: "high",
  lead_type: "agent",
  lead_id: "agent-lead-1",
  start_date: null,
  due_date: null,
  created_at: "2026-06-01T00:00:00Z",
  updated_at: "2026-06-01T00:00:00Z",
  issue_count: 10,
  done_count: 6,
  resource_count: 2,
};

const MOCK_SNAPSHOT = {
  project_id: "project-1",
  workspace_id: "workspace-1",
  enabled: true,
  health: {
    status: "running",
    active_workflows: 2,
    failing_workflows: 0,
    blocked_workflows: 0,
    recent_errors: [],
  },
  control: {
    paused: false,
  },
  specification: { status: "approved", is_proposal: false },
  team: {
    members: [
      {
        agent_id: "agent-lead-1",
        agent_name: "Mika (Lead)",
        role: "lead",
        family: "general",
        capabilities: ["planning"],
        responsibilities: ["Lead squad"],
        reason: "Lead agent",
        active: true,
        current_task_id: "task-1",
        current_task_title: "Sprint planning & architecture review",
        current_task_status: "in_progress",
        created_at: "2026-06-01T00:00:00Z",
      },
      {
        agent_id: "agent-dev-1",
        agent_name: "Nexus (Backend)",
        role: "backend",
        family: "coding",
        capabilities: ["go", "sql"],
        responsibilities: ["Backend tasks"],
        reason: "Dev agent",
        active: true,
        current_task_id: "task-2",
        current_task_title: "Optimizing checkout idempotency keys",
        current_task_status: "running",
        created_at: "2026-06-01T00:00:00Z",
      },
    ],
  },
  stage: "execution",
  active_task: {
    task_id: "task-101",
    title: "Implement Stripe Webhook Idempotency",
    agent_id: "agent-dev-1",
    status: "running",
  },
  budget: {
    tokens_used: 125400,
    cost_microunits_used: 4800000,
    runtime_seconds_used: 4320,
    token_limit: 500000,
    runtime_seconds_limit: 86400,
    cost_microunits_limit: 50000000,
    max_parallel_nodes: 5,
    max_total_attempts: 20,
    total_attempts: 8,
  },
  brain: {
    enabled: true,
    runtime_mode: "inherit_mika",
    runtime_id: null,
    model: null,
    thinking_level: null,
    service_tier: null,
    active_memories: 18,
    superseded_memories: 4,
    pending_learning_jobs: 0,
    deferred_learning_jobs: 0,
    learning_mode: "adaptive",
  },
  quality_gates: [
    { id: "qg-1", name: "TypeScript Check", status: "passed" },
    { id: "qg-2", name: "Unit Tests", status: "passed" },
    { id: "qg-3", name: "Security Audit", status: "passed" },
  ],
  escalations: [],
  activity: [
    {
      id: "act-1",
      type: "task.started",
      title: "Implement Stripe Webhook Idempotency",
      phase: "execution",
      status: "running",
      created_at: "2026-06-01T02:00:00Z",
    },
  ],
  recent_events: [
    {
      id: "ev-1",
      kind: "task_completed",
      title: "Completed auth schema validation",
      created_at: "2026-06-01T02:00:00Z",
    },
  ],
} as unknown as AutonomousProjectSnapshot;

const MOCK_CHANGES: ProjectLeaderChangeRequest[] = [
  {
    id: "change-1",
    project_id: "project-1",
    workspace_id: "workspace-1",
    actor_id: "agent-lead-1",
    request_text: "Add Caching Layer to Product Catalog",
    state: "approval_required",
    created_at: "2026-06-01T02:30:00Z",
  } as unknown as ProjectLeaderChangeRequest,
];

describe("ProjectCockpitView", () => {
  it("waits for the autonomous snapshot and keeps scoping read-only without control permission", () => {
    const onAdvanceScoping = vi.fn();
    const { rerender } = renderWithI18n(
      <ProjectCockpitView
        project={MOCK_PROJECT}
        snapshot={undefined}
        canControl={false}
        onNavigateTab={vi.fn()}
        onOpenLeaderChat={vi.fn()}
        onAdvanceScoping={onAdvanceScoping}
      />,
    );

    expect(screen.queryByText("Project discovery")).not.toBeInTheDocument();

    rerender(
      <ProjectCockpitView
        project={MOCK_PROJECT}
        snapshot={{
          ...MOCK_SNAPSHOT,
          scoping: {
            status: "needs_input",
            readiness_score: 40,
            missing_dimensions: ["goal"],
            turn_count: 1,
            questions: [],
          },
        } as unknown as AutonomousProjectSnapshot}
        canControl={false}
        onNavigateTab={vi.fn()}
        onOpenLeaderChat={vi.fn()}
        onAdvanceScoping={onAdvanceScoping}
      />,
    );

    expect(screen.getByText("Project discovery")).toBeInTheDocument();
    expect(screen.getByText("Specification readiness: 40%")).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Your answer" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Continue discovery" })).not.toBeInTheDocument();
    expect(onAdvanceScoping).not.toHaveBeenCalled();
  });

  it("submits scoping turns from the loaded cockpit snapshot for an authorized operator", async () => {
    const user = userEvent.setup();
    const onAdvanceScoping = vi.fn(async () => ({
      status: "processing" as const,
      readiness_score: 40,
      missing_dimensions: ["goal"],
      turn_count: 2,
      questions: [],
      pending_task_id: "task-2",
    }));
    renderWithI18n(
      <ProjectCockpitView
        project={MOCK_PROJECT}
        snapshot={{
          ...MOCK_SNAPSHOT,
          scoping: {
            status: "needs_input",
            readiness_score: 40,
            missing_dimensions: ["goal"],
            turn_count: 1,
            questions: [],
          },
        } as unknown as AutonomousProjectSnapshot}
        canControl
        isAdvancingScoping={false}
        onNavigateTab={vi.fn()}
        onOpenLeaderChat={vi.fn()}
        onAdvanceScoping={onAdvanceScoping}
      />,
    );

    await user.type(screen.getByRole("textbox", { name: "Your answer" }), "Internal operators need reports");
    await user.click(screen.getByRole("button", { name: "Continue discovery" }));

    expect(onAdvanceScoping).toHaveBeenCalledWith("Internal operators need reports");
    expect(await screen.findByText("Project Leader is preparing a response…")).toBeInTheDocument();
    expect((screen.getByRole("textbox", { name: "Your answer" }) as HTMLTextAreaElement).disabled).toBe(true);
  });

  it("shows discovery, specification review, and plan review together in the lifecycle stream", () => {
    const onApproveSpecification = vi.fn();
    const snapshot = {
      ...MOCK_SNAPSHOT,
      scoping: { status: "ready_for_approval", readiness_score: 100, missing_dimensions: [], turn_count: 3, questions: [], specification: { goal: "Deliver a project workspace", summary: "A workspace for planning", requirements: [{ id: "r1", text: "Track work", rationale: "Visibility", source: "conversation" }], non_functional_requirements: [], constraints: [], non_goals: [], definition_of_done: ["Work can be tracked"], acceptance_expectations: [] } },
      specification: { revision_id: "spec-rev-1", revision: 1, digest: "spec-digest", source_kind: "project_leader", status: "awaiting_approval", is_proposal: true, change_request_id: "cr-1", specification: { goal: "Deliver a project workspace", summary: "A workspace for planning", requirements: [{ id: "r1", text: "Track work", rationale: "Visibility", source: "conversation" }], non_functional_requirements: [], constraints: [], non_goals: [], definition_of_done: ["Work can be tracked"], acceptance_expectations: [] }, approval_history: [] },
      plan: { id: "plan-1", revision: 1, goal: "Deliver a project workspace", status: "awaiting_approval", plan_digest: "plan-digest", approved_at: null, approved_by: null, planner_name: "Project Leader", planner_model: null, specification: { summary: "A workspace for planning" }, policy: {}, nodes: [{ id: "node-1", key: "node-1", title: "Implement workspace", status: "pending", attempt: 0, max_attempts: 1, acceptance_criteria: ["Work can be tracked"] }], edges: [], updated_at: "2026-11-04T00:00:00Z" },
    } as unknown as AutonomousProjectSnapshot;

    renderWithI18n(
      <ProjectCockpitView
        project={MOCK_PROJECT}
        snapshot={snapshot}
        canControl
        onNavigateTab={vi.fn()}
        onOpenLeaderChat={vi.fn()}
        onAdvanceScoping={vi.fn()}
        onApproveSpecification={onApproveSpecification}
        onRejectSpecification={vi.fn(async () => true)}
        onApprovePlan={vi.fn()}
      />,
    );

    const lifecycle = screen.getByRole("region", { name: "Project lifecycle" });
    const discovery = within(lifecycle).getByText("Project discovery");
    const specification = within(lifecycle).getByText("Specification approval");
    const plan = within(lifecycle).getByText("Plan approval");
    expect(discovery.compareDocumentPosition(specification) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(specification.compareDocumentPosition(plan) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(within(lifecycle).getAllByRole("button", { name: "Approve specification" })).toHaveLength(1);
    expect((within(lifecycle).getByRole("button", { name: "Approve this revision" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("puts project setup and management in the cockpit", () => {
    const onNavigateTab = vi.fn();
    const onOpenLeaderChat = vi.fn();

    renderWithI18n(
      <ProjectCockpitView
        project={MOCK_PROJECT}
        snapshot={MOCK_SNAPSHOT}
        canControl={true}
        onNavigateTab={onNavigateTab}
        onOpenLeaderChat={onOpenLeaderChat}
      />,
    );

    expect(screen.getByText("Project setup")).toBeInTheDocument();
    expect(screen.getByText("Team planning")).toBeInTheDocument();
    expect(screen.getByText("Project Manager thinking")).toBeInTheDocument();
    expect(screen.getByText("Project Manager thinking").closest("li")?.querySelector(".animate-spin")).toBeNull();

    // Live squad stays in the management surface.
    expect(screen.getByText("Autonomous Squad")).toBeInTheDocument();
    expect(screen.getByText("Mika (Lead)")).toBeInTheDocument();
    expect(screen.getByText("Nexus (Backend)")).toBeInTheDocument();

    // Issue progress remains one click from the setup flow.
    expect(screen.getByText("Sprint & Issue Velocity")).toBeInTheDocument();
    expect(screen.getByText("60%")).toBeInTheDocument();

  });

  it("shows the project manager as active after planning starts", () => {
    renderWithI18n(
      <ProjectCockpitView
        project={MOCK_PROJECT}
        snapshot={{
          ...MOCK_SNAPSHOT,
          draft: { continuation_started_at: "2026-11-04T06:00:00Z" },
          plan: { nodes: [] },
        } as unknown as AutonomousProjectSnapshot}
        canControl={true}
        onNavigateTab={vi.fn()}
        onOpenLeaderChat={vi.fn()}
      />,
    );

    expect(screen.getByText("Project Manager thinking").closest("li")?.querySelector(".animate-spin")).toBeTruthy();
  });

  it("requires an explicit approval before task planning begins", async () => {
    const user = userEvent.setup();
    const onStartProjectPlanning = vi.fn();

    renderWithI18n(
      <ProjectCockpitView
        project={MOCK_PROJECT}
        snapshot={MOCK_SNAPSHOT}
        canControl={true}
        onNavigateTab={vi.fn()}
        onOpenLeaderChat={vi.fn()}
        onStartProjectPlanning={onStartProjectPlanning}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Start task planning" }));
    expect(onStartProjectPlanning).toHaveBeenCalledTimes(1);
  });

  it("does not offer the project-description approval fallback when a scoping draft exists", () => {
    renderWithI18n(
      <ProjectCockpitView
        project={MOCK_PROJECT}
        snapshot={{
          ...MOCK_SNAPSHOT,
          specification: null,
          scoping: {
            status: "ready_for_approval",
            readiness_score: 100,
            missing_dimensions: [],
            turn_count: 2,
            questions: [],
            specification: { goal: "Use the persisted draft", summary: "Current scoping draft", requirements: [], non_functional_requirements: [], constraints: [], non_goals: [], definition_of_done: [], acceptance_expectations: [] },
          },
        } as unknown as AutonomousProjectSnapshot}
        canControl
        onNavigateTab={vi.fn()}
        onOpenLeaderChat={vi.fn()}
        onAdvanceScoping={vi.fn()}
        onStartProjectPlanning={vi.fn()}
      />,
    );

    expect(screen.getByText("Use the persisted draft")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review scope" })).not.toBeInTheDocument();
  });

  it("puts a paused execution and its next action at the top of the cockpit", async () => {
    const user = userEvent.setup();
    const onResumeExecution = vi.fn();

    renderWithI18n(
      <WorkWaitingWidget
        snapshot={{
          ...MOCK_SNAPSHOT,
          control: { paused: true },
          diagnostics: [
            {
              code: "project_paused",
              severity: "warning",
              title: "Execution is paused",
              detail: "Dispatch is waiting for an operator.",
              can_resume: true,
              resume_action: "resume_project",
              updated_at: "2026-06-01T02:00:00Z",
            },
          ],
        } as unknown as AutonomousProjectSnapshot}
        canControl={true}
        onResumeExecution={onResumeExecution}
      />,
    );

    expect(screen.getByText("Why work is waiting")).toBeInTheDocument();
    await user.click(screen.getAllByRole("button", { name: "Resume Loop" })[0]!);
    expect(onResumeExecution).toHaveBeenCalledTimes(1);
  });

  it("lets an operator run a scheduled retry now", async () => {
    const user = userEvent.setup();
    const onRerunIssue = vi.fn();

    renderWithI18n(
      <WorkWaitingWidget
        snapshot={{
          ...MOCK_SNAPSHOT,
          activity: [
            {
              id: "deferred-review",
              type: "task.deferred",
              title: "Code Reviewer · deferred",
              detail: "Provider quota reached.",
              issue_id: "issue-review",
              metadata: {
                task_id: "task-review",
                fire_at: "2026-06-01T03:00:00Z",
              },
              created_at: "2026-06-01T02:00:00Z",
            },
          ],
          plan: {
            nodes: [
              { id: "node-review", key: "review", status: "pending" },
              { id: "node-migration", key: "migration", status: "blocked" },
            ],
          },
        } as unknown as AutonomousProjectSnapshot}
        canControl={true}
        onRerunIssue={onRerunIssue}
      />,
    );

    expect(screen.getByText("Scheduled work")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Run now" }));
    expect(onRerunIssue).toHaveBeenCalledWith("issue-review", "task-review");
  });

  it("shows a run-now action when approved plan work has not started", async () => {
    const user = userEvent.setup();
    const onRestartWorkflow = vi.fn();

    renderWithI18n(
      <WorkWaitingWidget
        snapshot={{
          ...MOCK_SNAPSHOT,
          specification: { status: "approved", is_proposal: false },
          plan: {
            status: "active",
            nodes: [
              { id: "node-1", key: "design", status: "pending" },
              { id: "node-2", key: "build", status: "ready" },
            ],
          },
          diagnostics: [],
        } as unknown as AutonomousProjectSnapshot}
        canControl={true}
        onRestartWorkflow={onRestartWorkflow}
      />,
    );

    expect(screen.getByText("Planned work")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Run planned work now" }));
    expect(onRestartWorkflow).toHaveBeenCalledTimes(1);
  });

  it("requires explicit plan approval before starting pending work", async () => {
    const user = userEvent.setup();
    const onApprovePlan = vi.fn();
    const onRestartWorkflow = vi.fn();

    renderWithI18n(
      <WorkWaitingWidget
        snapshot={{
          ...MOCK_SNAPSHOT,
          plan: {
            id: "plan-1",
            revision: 1,
            status: "awaiting_approval",
            plan_digest: "sha256:plan-digest",
            nodes: [{ id: "node-1", key: "build", status: "pending" }],
          },
          diagnostics: [],
        } as unknown as AutonomousProjectSnapshot}
        canControl={true}
        onApprovePlan={onApprovePlan}
        onRestartWorkflow={onRestartWorkflow}
      />,
    );

    expect(screen.getByText("sha256:plan-digest")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Approve this revision" }));
    expect(onApprovePlan).toHaveBeenCalledOnce();
    expect(onRestartWorkflow).not.toHaveBeenCalled();
  });

  it("groups waiting diagnostics by severity", () => {
    renderWithI18n(
      <WorkWaitingWidget
        snapshot={{
          ...MOCK_SNAPSHOT,
          diagnostics: [
            { code: "worker_failed", severity: "error", title: "Worker failed", detail: "The worker stopped.", can_resume: false, updated_at: "2026-06-01T03:00:00Z" },
            { code: "approval_wait", severity: "warning", title: "Approval needed", detail: "A migration needs approval.", can_resume: false, updated_at: "2026-06-01T02:00:00Z" },
            { code: "dependency_wait", severity: "info", title: "Waiting on review", detail: "The review is still running.", can_resume: false, updated_at: "2026-06-01T01:00:00Z" },
          ],
        } as unknown as AutonomousProjectSnapshot}
        canControl={true}
      />,
    );

    expect(screen.getByRole("heading", { name: "Errors" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Warnings" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Information" })).toBeInTheDocument();
  });

  it("keeps errors in the header and warning information in Cockpit", () => {
    const snapshot = {
      ...MOCK_SNAPSHOT,
      diagnostics: [
        { code: "worker_failed", severity: "error", title: "Worker failed", detail: "The worker stopped.", updated_at: "2026-06-01T03:00:00Z" },
        { code: "scheduler_stall", severity: "warning", title: "Scheduler waiting", detail: "A task is pending.", updated_at: "2026-06-01T02:00:00Z" },
        { code: "dependency_wait", severity: "info", title: "Waiting on review", detail: "The review is still running.", updated_at: "2026-06-01T01:00:00Z" },
      ],
    } as unknown as AutonomousProjectSnapshot;

    renderWithI18n(
      <>
        <WorkWaitingWidget snapshot={snapshot} mode="urgent" scrollable={false} idPrefix="header" />
        <WorkWaitingWidget snapshot={snapshot} mode="nonurgent" idPrefix="cockpit" />
      </>,
    );

    const panels = screen.getAllByRole("group");
    const headerPanel = panels[0]!;
    const cockpitPanel = panels[1]!;
    expect(within(headerPanel).getByText("Worker failed")).toBeInTheDocument();
    expect(within(headerPanel).queryByText("Scheduler waiting")).not.toBeInTheDocument();
    expect(within(cockpitPanel).getByText("Scheduler waiting")).toBeInTheDocument();
    expect(within(cockpitPanel).getByText("Waiting on review")).toBeInTheDocument();
  });

  it("allows the waiting panel to collapse", async () => {
    const user = userEvent.setup();

    renderWithI18n(
      <WorkWaitingWidget
        snapshot={{
          ...MOCK_SNAPSHOT,
          diagnostics: [{ code: "approval_wait", severity: "warning", title: "Approval needed", detail: "A decision is required.", can_resume: false, updated_at: "2026-06-01T02:00:00Z" }],
        } as unknown as AutonomousProjectSnapshot}
      />,
    );

    const panel = screen.getByRole("group");
    expect(panel).toHaveAttribute("open");
    await user.click(screen.getByRole("heading", { name: "Why work is waiting" }));
    expect(panel).not.toHaveAttribute("open");
  });

  it("handles decision approval and tab navigation triggers", async () => {
    const user = userEvent.setup();
    const onApproveChange = vi.fn();
    const onRejectChange = vi.fn();
    const onNavigateTab = vi.fn();
    const onOpenLeaderChat = vi.fn();

    renderWithI18n(
      <>
        <ProjectCockpitView
          project={MOCK_PROJECT}
          snapshot={MOCK_SNAPSHOT}
          canControl={true}
          onNavigateTab={onNavigateTab}
          onOpenLeaderChat={onOpenLeaderChat}
        />
        <DecisionGateWidget
          snapshot={MOCK_SNAPSHOT}
          changeRequests={MOCK_CHANGES}
          canControl={true}
          onApproveChange={onApproveChange}
          onRejectChange={onRejectChange}
        />
      </>,
    );

    // Click Approve on decision card
    const approveButton = screen.getByRole("button", { name: "Approve" });
    await user.click(approveButton);
    expect(onApproveChange).toHaveBeenCalledWith("change-1");

    // Click View All Issues
    const viewIssuesButton = screen.getByRole("button", { name: /view all issues/i });
    await user.click(viewIssuesButton);
    expect(onNavigateTab).toHaveBeenCalledWith("issues");

  });

  it("shows an open human approval escalation", async () => {
    const user = userEvent.setup();
    const onResolveEscalation = vi.fn();

    renderWithI18n(
      <DecisionGateWidget
        snapshot={{
          ...MOCK_SNAPSHOT,
          escalations: [
            {
              id: "escalation-1",
              category: "approval_required",
              status: "open",
              severity: "high",
              summary: "Database migration requires approval",
            },
          ],
        } as unknown as AutonomousProjectSnapshot}
        canControl={true}
        onResolveEscalation={onResolveEscalation}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Resolve Escalation" }));
    expect(onResolveEscalation).toHaveBeenCalledWith("escalation-1");
  });

  it("renders squad bootstrapping proposal card when snapshot.draft is present and handles confirmation", async () => {
    const user = userEvent.setup();
    const onConfirmTeam = vi.fn();

    const mockDraftSnapshot = {
      ...MOCK_SNAPSHOT,
      draft: {
        status: "awaiting_configuration",
        selection_digest: "team-digest-1",
        planner_name: "Mika",
        planner_model: "claude-3-7-sonnet",
        default_runtime_id: "rt-1",
        default_skill_ids: [],
        created_at: "2026-06-01T00:00:00Z",
        updated_at: "2026-06-01T00:00:00Z",
        plan: {
          intent: "Bootstrap team",
          roles: [
            {
              role: "lead",
              family: "general",
              display_name: "Lead Architect",
              responsibilities: ["Technical strategy", "Squad review"],
              capabilities: ["architecture", "planning"],
              required_skills: [],
              reason: "Overall technical lead",
            },
            {
              role: "backend",
              family: "coding",
              display_name: "Senior Backend Engineer",
              responsibilities: ["API development", "Database migrations"],
              capabilities: ["golang", "postgres"],
              required_skills: [],
              reason: "Core backend development",
            },
          ],
        },
      },
      runtimes: [
        {
          id: "rt-1",
          name: "Default Local Runner",
          provider: "local",
          runtime_mode: "standard",
          status: "online",
        },
      ],
    } as unknown as AutonomousProjectSnapshot;

    renderWithI18n(
      <ProjectCockpitView
        project={MOCK_PROJECT}
        snapshot={mockDraftSnapshot}
        changeRequests={[]}
        canControl={true}
        onNavigateTab={vi.fn()}
        onOpenLeaderChat={vi.fn()}
        onConfirmTeam={onConfirmTeam}
      />,
    );

    // Bootstrapping Proposal Header & Roles
    expect(screen.getByText("Autonomous Squad Proposal")).toBeInTheDocument();
    expect(screen.getByText("Lead Architect")).toBeInTheDocument();
    expect(screen.getByText("Senior Backend Engineer")).toBeInTheDocument();

    // Confirm action
    const confirmButton = screen.getByRole("button", {
      name: /confirm & launch squad/i,
    });
    await user.click(confirmButton);

    expect(onConfirmTeam).toHaveBeenCalledTimes(1);
    expect(onConfirmTeam).toHaveBeenCalledWith(
      expect.arrayContaining([
        expect.objectContaining({ role: "lead", runtime_id: "rt-1", model: undefined }),
        expect.objectContaining({ role: "backend", runtime_id: "rt-1", model: undefined }),
      ]),
      "team-digest-1",
    );
  });
});
