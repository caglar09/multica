// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AutonomousProjectPlanSnapshot } from "@multica/core/types";
import { AutonomousPlanApprovalCard } from "./autonomous-plan-approval-card";

afterEach(cleanup);

const plan: AutonomousProjectPlanSnapshot = {
  id: "plan-1",
  revision: 3,
  goal: "Ship the feature",
  status: "awaiting_approval",
  plan_digest: "sha256:9b2f9f2f",
  approved_at: null,
  approved_by: null,
  planner_name: "planner",
  planner_model: null,
  specification: {},
  policy: {},
  nodes: [],
  edges: [],
  updated_at: "2026-10-27T00:00:00Z",
};

const labels = {
  title: "Plan approval",
  pendingDescription: "Review this exact plan revision before work starts.",
  approvedDescription: "This plan revision has an approval record.",
  digest: "Plan digest",
  digestMissing: "This plan has no digest and cannot be approved.",
  adminOnly: "Only a workspace admin can approve this plan.",
  specificationApprovalRequired: "Specification approval is required before plan approval.",
  approve: "Approve this revision",
  edit: "Edit draft plan",
  saveDraft: "Save plan changes",
  addTask: "Add task",
  removeTask: "Remove task",
  moveUp: "Move up",
  moveDown: "Move down",
  taskTitle: "Task title",
  taskDescription: "Task description",
  acceptanceCriteria: "Acceptance criteria (one per line)",
  requirementIds: "Requirement IDs (comma separated)",
  requiredRoleFamily: "Required role family",
  requiredCapabilities: "Required capabilities",
  risk: "Risk",
  maxAttempts: "Maximum attempts",
  parentEpic: "Parent epic",
  selectEpic: "Select an epic",
  noEpic: "No epic",
  draftValidationError: "Complete the required task fields before saving.",
  dependencies: "Dependencies",
  saveError: "Could not save changes.",
  cancel: "Cancel",
};

const node = (key: string, title: string): AutonomousProjectPlanSnapshot["nodes"][number] => ({
  id: key,
  key,
  is_epic: false,
  parent_epic_key: null,
  kind: "implementation",
  title,
  description: "",
  status: "draft",
  priority: 0,
  risk: "low",
  required_role_family: null,
  required_capabilities: [],
  assigned_role: null,
  assigned_agent_id: null,
  materialized_issue_id: null,
  attempt: 0,
  max_attempts: 3,
  blocked_category: null,
  blocked_reason: null,
  issue_status: null,
  workflow_state: null,
  acceptance_criteria: ["The task is completed."],
  requirement_ids: [],
  updated_at: "",
});

describe("AutonomousPlanApprovalCard", () => {
  it("shows the exact digest and sends approval only from an authorized control", () => {
    const onApprove = vi.fn();
    render(
      <AutonomousPlanApprovalCard
        plan={plan}
        specificationApproved
        canControl
        isPending={false}
        labels={labels}
        onApprove={onApprove}
        onSaveDraft={vi.fn(async (draft) => draft)}
      />,
    );

    expect(screen.getByText(plan.plan_digest)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: labels.approve }));
    expect(onApprove).toHaveBeenCalledOnce();
  });

  it("does not offer the action to non-admin users", () => {
    render(
      <AutonomousPlanApprovalCard
        plan={plan}
        specificationApproved
        canControl={false}
        isPending={false}
        labels={labels}
        onApprove={vi.fn()}
        onSaveDraft={vi.fn(async (draft) => draft)}
      />,
    );

    expect(screen.getByText(labels.adminOnly)).toBeTruthy();
    expect(screen.queryByRole("button", { name: labels.approve })).toBeNull();
  });

  it("keeps plan approval disabled until the current specification is approved", () => {
    const onApprove = vi.fn();
    render(
      <AutonomousPlanApprovalCard
        plan={plan}
        specificationApproved={false}
        canControl
        isPending={false}
        labels={labels}
        onApprove={onApprove}
        onSaveDraft={vi.fn(async (draft) => draft)}
      />,
    );

    expect(screen.getByRole("button", { name: labels.approve }).hasAttribute("disabled")).toBe(true);
    expect(screen.getByRole("status").textContent).toContain(labels.specificationApprovalRequired);
    fireEvent.click(screen.getByRole("button", { name: labels.approve }));
    expect(onApprove).not.toHaveBeenCalled();
  });

  it("edits tasks and dependencies, then saves the draft before approval", async () => {
    const user = userEvent.setup();
    const onSaveDraft = vi.fn(async (draft: AutonomousProjectPlanSnapshot) => ({ ...draft, plan_digest: "fresh-digest" }));
    const editablePlan = { ...plan, nodes: [node("a", "A"), node("b", "B")] };
    render(
      <AutonomousPlanApprovalCard
        plan={editablePlan}
        specificationApproved
        canControl
        isPending={false}
        labels={labels}
        onApprove={vi.fn()}
        onSaveDraft={onSaveDraft}
      />,
    );

    await user.click(screen.getByRole("button", { name: labels.edit }));
    const dependency = screen.getAllByRole("checkbox")[1];
    if (!dependency) throw new Error("expected dependency control");
    await user.click(dependency);
    await user.click(screen.getByRole("button", { name: labels.saveDraft }));

    expect(onSaveDraft).toHaveBeenCalledOnce();
    expect(onSaveDraft.mock.calls[0]?.[0].edges).toEqual([{ from: "a", to: "b", type: "hard" }]);
  });

  it("creates server-valid implementation nodes with all mutable fields", async () => {
    const user = userEvent.setup();
    const onSaveDraft = vi.fn(async (draft: AutonomousProjectPlanSnapshot) => ({ ...draft, plan_digest: "fresh-digest" }));
    render(
      <AutonomousPlanApprovalCard
        plan={plan}
        specificationApproved
        canControl
        isPending={false}
        labels={labels}
        onApprove={vi.fn()}
        onSaveDraft={onSaveDraft}
      />,
    );

    await user.click(screen.getByRole("button", { name: labels.edit }));
    await user.click(screen.getByRole("button", { name: labels.addTask }));
    const titleInput = screen.getAllByLabelText(labels.taskTitle).at(-1);
    const criteriaInput = screen.getAllByLabelText(labels.acceptanceCriteria).at(-1);
    if (!titleInput || !criteriaInput) throw new Error("expected fields for the new task");
    await user.type(titleInput, "Implement the additional requirement");
    await user.type(criteriaInput, "Implementation meets the requirement.");
    await user.click(screen.getByRole("button", { name: labels.saveDraft }));

    const addedNode = onSaveDraft.mock.calls[0]?.[0].nodes.find((item) => item.key.startsWith("task-"));
    expect(addedNode).toMatchObject({
      kind: "implementation",
      description: "",
      required_capabilities: [],
      max_attempts: 3,
    });
  });
});
