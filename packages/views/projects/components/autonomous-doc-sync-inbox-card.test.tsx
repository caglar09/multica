// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AutonomousDocSyncInboxCard } from "./autonomous-doc-sync-inbox-card";

const labels = {
  title: "Document sync review",
  pending: "Pending review",
  conflict: "Sync conflict",
  empty: "No document suggestions or conflicts.",
  digest: "Draft digest",
  previousDigest: "Last synced digest",
  conflictDetails: "The local document differs from the latest project version.",
  parseError: "Cannot stage this document:",
  rejected: "Rejected",
  staged: "Staged for approval",
  reject: "Reject suggestion",
  stageSpecification: "Stage specification proposal",
  stagePlan: "Stage task plan",
  reviewTitle: "Review document suggestion",
  reviewDescription: "Staging creates a new revision that still needs approval.",
  rationale: "Reason for this change",
  rationalePlaceholder: "Explain the change...",
  changedFields: "Fields to update",
  structuredDraft: "Structured draft (JSON)",
  linkedPlanDraft: "Linked task plan draft",
  linkedPlanDescription: "This plan revision will be staged with the specification proposal.",
  invalidJson: "Enter a valid JSON object.",
  noBase: "Current project data is unavailable.",
  stagePlanConstraints: "Started tasks and their dependencies must remain unchanged.",
  planNotEditable: "This plan status cannot accept a new linked revision.",
  rejectDescription: "Reject this disk suggestion.",
  cancel: "Cancel",
  submit: "Stage for approval",
  reviewError: "Could not review this suggestion.",
  adminOnly: "Only workspace admins can review disk suggestions.",
  awaitingApproval: "A new revision is waiting for approval.",
  approvalNextStep: "Use the specification or plan approval card to review it.",
};

afterEach(cleanup);

const prdContent = `---
multica_project_id: "project-1"
spec_revision: 3
spec_digest: "${"c".repeat(64)}"
---

# Build a searchable catalog

## Summary
Operators need a searchable catalog.

## Personas
- Operators

## Scope In
- Search

## MVP Requirements
- **REQ-1:** Track work
  - Rationale: Owners need visibility

## Constraints
- Keep the existing API

## Scope Out
- No billing

## Definition of Done
- Search filters work
`;

const tasksContent = `---
plan_id: "plan-1"
plan_revision: 5
plan_digest: "${"f".repeat(64)}"
multica_project_id: "project-1"
---

# Build a catalog

- [ ] Implement search (\`task-1\`) — Build the search flow
  - Requirements: REQ-1
  - Risk: low
  - Acceptance: Returns matching records
`;

describe("AutonomousDocSyncInboxCard", () => {
  it("shows disk suggestions and explicit sync conflicts without actions for non-admins", () => {
    render(
      <AutonomousDocSyncInboxCard
        inbox={{
          items: [{
            id: 1,
            path: "docs/PRD.md",
            content: prdContent,
            digest: "draft-digest",
            previous_digest: "base-digest",
            status: "awaiting_approval",
            observed_at: "2026-11-04T00:00:00Z",
          }],
          conflicts: [{
            daemon_id: "daemon-1",
            path: "docs/ARCHITECTURE.md",
            details: { current_digest: "current", attempted_digest: "stale" },
            updated_at: "2026-11-04T00:01:00Z",
          }],
        }}
        labels={labels}
      />,
    );

    expect(screen.getByText("Pending review")).toBeTruthy();
    expect(document.querySelector("pre")?.textContent).toBe(prdContent);
    expect(screen.getByText("Sync conflict")).toBeTruthy();
    expect(screen.getByText("docs/ARCHITECTURE.md")).toBeTruthy();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("sends a digest-bound rejection and does not expose direct apply controls", async () => {
    const onReview = vi.fn().mockResolvedValue(undefined);
    render(
      <AutonomousDocSyncInboxCard
        inbox={{ items: [{ id: 1, path: "docs/TASKS.md", content: tasksContent, digest: "a".repeat(64), status: "awaiting_approval", observed_at: "" }], conflicts: [] }}
        canControl
        onReview={onReview}
        labels={labels}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Reject suggestion" }));
    fireEvent.click(screen.getAllByRole("button", { name: "Reject suggestion" }).at(-1)!);

    await waitFor(() => expect(onReview).toHaveBeenCalledWith(1, {
      decision: "reject",
      content_digest: "a".repeat(64),
    }));
    expect(screen.queryByRole("button", { name: /apply/i })).toBeNull();
  });

  it("stages only selected specification fields behind the approval flow", async () => {
    const onReview = vi.fn().mockResolvedValue(undefined);
    const specification = {
      goal: "Current goal",
      summary: "Current summary",
      requirements: [{ id: "REQ-1", text: "Current requirement", rationale: "Need", source: "user" }],
      non_functional_requirements: [], constraints: [], non_goals: [], definition_of_done: [], acceptance_expectations: [],
    };
    render(
      <AutonomousDocSyncInboxCard
        inbox={{
          items: [{ id: 2, path: "docs/PRD.md", content: prdContent, digest: "b".repeat(64), status: "awaiting_approval", observed_at: "", suggested_specification: { ...specification, goal: "Build a searchable catalog" }, suggested_changed_fields: ["goal"] }],
          conflicts: [],
          current_specification: { revision: 3, digest: "c".repeat(64), specification },
          current_plan: null,
        }}
        canControl
        onReview={onReview}
        labels={labels}
      />,
    );

    fireEvent.click(screen.getAllByRole("button", { name: "Stage specification proposal" })[0]!);
    fireEvent.change(screen.getByLabelText("Reason for this change"), { target: { value: "Clarify the goal" } });
    fireEvent.click(screen.getByRole("button", { name: "Stage for approval" }));

    await waitFor(() => expect(onReview).toHaveBeenCalledWith(2, expect.objectContaining({
      decision: "stage_specification",
      content_digest: "b".repeat(64),
      base_specification_revision: 3,
      base_specification_digest: "c".repeat(64),
      changed_fields: ["goal"],
      rationale: "Clarify the goal",
    })));
  });

  it("stages a TASKS plan as a separate revision with the current plan digest", async () => {
    const onReview = vi.fn().mockResolvedValue(undefined);
    const specification = {
      goal: "Current goal", summary: "Summary",
      requirements: [{ id: "REQ-1", text: "Requirement", rationale: "Need", source: "user" }],
      non_functional_requirements: [], constraints: [], non_goals: [], definition_of_done: [], acceptance_expectations: [],
    };
    const plan = {
      goal: "Current goal",
      specification: { requirements: ["REQ-1"] },
      policy: {},
      nodes: [{ key: "task-1", kind: "task", title: "Implement", description: "Build it", priority: 1, risk: "low" }],
      edges: [],
    };
    render(
      <AutonomousDocSyncInboxCard
        inbox={{
          items: [{ id: 3, path: "docs/TASKS.md", content: tasksContent, digest: "d".repeat(64), status: "awaiting_approval", observed_at: "", suggested_plan: plan }],
          conflicts: [],
          current_specification: { revision: 4, digest: "e".repeat(64), specification },
          current_plan: { revision: 5, digest: "f".repeat(64), status: "active", plan },
        }}
        canControl
        onReview={onReview}
        labels={labels}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Stage task plan" }));
    fireEvent.change(screen.getByLabelText("Reason for this change"), { target: { value: "Reconcile the task list" } });
    fireEvent.click(screen.getByRole("button", { name: "Stage for approval" }));

    await waitFor(() => expect(onReview).toHaveBeenCalledWith(3, expect.objectContaining({
      decision: "stage_plan",
      content_digest: "d".repeat(64),
      base_plan_revision: 5,
      base_plan_digest: "f".repeat(64),
      base_specification_revision: 4,
      base_specification_digest: "e".repeat(64),
      rationale: "Reconcile the task list",
      plan,
    })));
  });

  it("stages specification and linked plan drafts together when a plan exists", async () => {
    const onReview = vi.fn().mockResolvedValue(undefined);
    const specification = {
      goal: "Current goal", summary: "Summary",
      requirements: [{ id: "REQ-1", text: "Requirement", rationale: "Need", source: "user" }],
      non_functional_requirements: [], constraints: [], non_goals: [], definition_of_done: [], acceptance_expectations: [],
    };
    const plan = { goal: "Current goal", specification: {}, policy: {}, nodes: [], edges: [] };
    render(
      <AutonomousDocSyncInboxCard
        inbox={{
          items: [{ id: 4, path: "docs/PRD.md", content: prdContent, digest: "4".repeat(64), status: "awaiting_approval", observed_at: "", suggested_specification: { ...specification, goal: "Build a catalog" }, suggested_changed_fields: ["goal"], suggested_plan: { ...plan, goal: "Build a catalog", specification: { requirements: ["REQ-1"] } } }],
          conflicts: [],
          current_specification: { revision: 2, digest: "2".repeat(64), specification },
          current_plan: { revision: 1, digest: "1".repeat(64), status: "active", plan },
        }}
        canControl
        onReview={onReview}
        labels={labels}
      />,
    );

    fireEvent.click(screen.getAllByRole("button", { name: "Stage specification proposal" })[0]!);
    fireEvent.change(screen.getByLabelText("Reason for this change"), { target: { value: "Align scope and plan" } });
    fireEvent.click(screen.getByRole("button", { name: "Stage for approval" }));

    await waitFor(() => expect(onReview).toHaveBeenCalledWith(4, expect.objectContaining({
      decision: "stage_specification",
      content_digest: "4".repeat(64),
      base_specification_revision: 2,
      base_specification_digest: "2".repeat(64),
      changed_fields: ["goal"],
      base_plan_revision: 1,
      base_plan_digest: "1".repeat(64),
      plan: { ...plan, goal: "Build a catalog", specification: { requirements: ["REQ-1"] } },
      rationale: "Align scope and plan",
    })));
  });

  it("hides staging when the latest plan status is unsupported by the handler", () => {
    const specification = {
      goal: "Current goal", summary: "Summary",
      requirements: [{ id: "REQ-1", text: "Requirement", rationale: "Need", source: "user" }],
      non_functional_requirements: [], constraints: [], non_goals: [], definition_of_done: [], acceptance_expectations: [],
    };
    render(
      <AutonomousDocSyncInboxCard
        inbox={{
          items: [{ id: 5, path: "docs/TASKS.md", content: tasksContent, digest: "5".repeat(64), status: "awaiting_approval", observed_at: "", suggested_plan: { goal: "Current goal", specification: {}, policy: {}, nodes: [], edges: [] } }],
          conflicts: [],
          current_specification: { revision: 2, digest: "2".repeat(64), specification },
          current_plan: { revision: 1, digest: "1".repeat(64), status: "completed", plan: { goal: "Current goal", specification: {}, policy: {}, nodes: [], edges: [] } },
        }}
        canControl
        onReview={vi.fn().mockResolvedValue(undefined)}
        labels={labels}
      />,
    );

    expect(screen.queryByRole("button", { name: "Stage task plan" })).toBeNull();
    expect(screen.getByText("This plan status cannot accept a new linked revision.")).toBeTruthy();
  });

  it("shows the empty state", () => {
    render(<AutonomousDocSyncInboxCard inbox={{ items: [], conflicts: [] }} labels={labels} />);

    expect(screen.getByText("No document suggestions or conflicts.")).toBeTruthy();
  });

  it("shows parser errors and keeps staging unavailable for noncanonical documents", () => {
    render(
      <AutonomousDocSyncInboxCard
        inbox={{
          items: [{ id: 6, path: "docs/PRD.md", content: `${prdContent}\nUnsupported paragraph.\n`, digest: "6".repeat(64), status: "awaiting_approval", observed_at: "", parse_error: "document contains unmapped prose" }],
          conflicts: [],
          current_specification: { revision: 3, digest: "c".repeat(64), specification: { goal: "Build a searchable catalog", summary: "Operators need a searchable catalog.", requirements: [{ id: "REQ-1", text: "Track work", rationale: "Owners need visibility", source: "brief" }], non_functional_requirements: [], constraints: [], non_goals: [], definition_of_done: [], acceptance_expectations: [] } },
        }}
        canControl
        onReview={vi.fn().mockResolvedValue(undefined)}
        labels={labels}
      />,
    );

    expect(screen.getByRole("status").textContent).toContain("document contains unmapped prose");
    expect(screen.queryByRole("button", { name: "Stage specification proposal" })).toBeNull();
    expect(screen.getAllByRole("button", { name: "Reject suggestion" })).toHaveLength(1);
  });
});
