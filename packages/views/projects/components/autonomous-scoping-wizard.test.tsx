// @vitest-environment jsdom
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AutonomousProjectScopingState } from "@multica/core/types";
import { AutonomousScopingWizard } from "./autonomous-scoping-wizard";

const state: AutonomousProjectScopingState = {
  status: "needs_input",
  readiness_score: 40,
  missing_dimensions: ["constraints"],
  turn_count: 1,
  questions: [{ id: "constraints", question: "What constraints apply?", suggested_answers: ["No external dependencies"] }],
};

const labels = {
  title: "Project discovery",
  readiness: "Readiness",
  missingDimensions: "Still needed",
  answer: "Your answer",
  send: "Continue",
  waiting: "More detail needed",
  processing: "Project Leader is preparing a response",
  ready: "Ready for review",
  rejected: "Proposal rejected — send a revision request",
  revision: "Request a revision in this conversation",
  error: "Could not save",
  conversation: "Project conversation",
  emptyConversation: "Conversation will appear here",
  user: "You",
  assistant: "Project Leader",
  conversationLoading: "Loading conversation",
  conversationError: "Could not load conversation",
  queued: "Message queued",
  retry: "Retry message",
  specification: "Live specification draft",
  unapproved: "Unapproved draft",
  approved: "Approved",
  approveDraft: "Approve this specification draft",
  approvingDraft: "Approving draft",
  approvalError: "Could not approve this draft",
  specificationEmpty: "Draft will appear here",
  goal: "Goal",
  summary: "Summary",
  requirements: "Requirements",
  constraints: "Constraints",
  nonGoals: "Out of scope",
  definitionOfDone: "Definition of done",
};

afterEach(cleanup);

describe("AutonomousScopingWizard", () => {
  it("submits a suggested answer and renders the returned readiness", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn(async () => ({
      ...state,
      turn_count: 2,
      readiness_score: 85,
      status: "ready_for_approval" as const,
      specification: { goal: "Workflow tool", summary: "A tool for teams", requirements: [], constraints: [], non_goals: [], non_functional_requirements: [], definition_of_done: [], acceptance_expectations: [] },
    }));
    render(<AutonomousScopingWizard state={state} canControl isPending={false} labels={labels} onSubmit={onSubmit} />);

    await user.click(screen.getByRole("button", { name: "No external dependencies" }));
    expect((screen.getByRole("textbox") as HTMLTextAreaElement).value).toBe("No external dependencies");
    await user.click(screen.getByRole("button", { name: "Continue" }));

    expect(onSubmit).toHaveBeenCalledWith("No external dependencies");
    expect(await screen.findByText("Readiness: 85%" )).toBeTruthy();
    expect(screen.getByText("Ready for review")).toBeTruthy();
    expect(screen.getByText("Workflow tool")).toBeTruthy();
  });

  it("keeps the answer controls disabled while the Project Leader task is processing", () => {
    render(
      <AutonomousScopingWizard
        state={{ ...state, status: "processing", pending_task_id: "task-1" }}
        canControl
        isPending={false}
        labels={labels}
        onSubmit={vi.fn()}
      />,
    );

    expect(screen.getByText("Project Leader is preparing a response")).toBeTruthy();
    expect((screen.getByRole("textbox") as HTMLTextAreaElement).disabled).toBe(true);
    expect((screen.getByRole("button", { name: "Continue" }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("refreshes an incomplete draft when the async response updates without changing turn count", async () => {
    const user = userEvent.setup();
    const { rerender } = render(
      <AutonomousScopingWizard state={state} canControl isPending={false} labels={labels} onSubmit={vi.fn()} />,
    );

    rerender(
      <AutonomousScopingWizard
        state={{
          ...state,
          questions: [{ id: "users", question: "Who will use this?", suggested_answers: [] }],
        }}
        canControl
        isPending={false}
        labels={labels}
        onSubmit={vi.fn()}
      />,
    );

    expect(await screen.findByText("Who will use this?")).toBeTruthy();
    await user.type(screen.getByRole("textbox"), "Internal operators");
    expect((screen.getByRole("textbox") as HTMLTextAreaElement).value).toBe("Internal operators");
  });

  it("allows a follow-up after the specification proposal is rejected", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn(async () => ({ ...state, status: "processing" as const, pending_task_id: "task-2" }));
    render(
      <AutonomousScopingWizard
        state={{ ...state, status: "ready_for_approval" }}
        canControl
        isPending={false}
        allowFollowUp
        isProposalRejected
        labels={labels}
        onSubmit={onSubmit}
      />,
    );

    expect(screen.getByText("Proposal rejected — send a revision request")).toBeTruthy();
    await user.type(screen.getByRole("textbox"), "Add the missing acceptance criteria");
    await user.click(screen.getByRole("button", { name: "Continue" }));

    expect(onSubmit).toHaveBeenCalledWith("Add the missing acceptance criteria");
    expect(screen.getByText("Project Leader is preparing a response")).toBeTruthy();
  });

  it("renders persisted conversation history and labels the specification as unapproved", () => {
    render(
      <AutonomousScopingWizard
        state={state}
        canControl={false}
        isPending={false}
        messages={[
          { id: "m2", chat_session_id: "s1", role: "assistant", content: "What should it do?", task_id: null, created_at: "2026-11-04T10:02:00Z" },
          { id: "m1", chat_session_id: "s1", role: "user", content: "Build an inventory app", task_id: null, created_at: "2026-11-04T10:01:00Z" },
        ]}
        specification={{ goal: "Track inventory", summary: "A small inventory tool", requirements: [{ id: "r1", text: "Track stock", rationale: "Visibility", source: "conversation" }], constraints: ["No external dependencies"], non_goals: ["Billing"], non_functional_requirements: [], definition_of_done: ["Stock can be updated"], acceptance_expectations: [] }}
        labels={labels}
        onSubmit={vi.fn()}
      />,
    );

    const renderedMessages = within(screen.getByRole("log")).getAllByRole("listitem").map((item) => item.textContent);
    expect(renderedMessages[0]).toContain("Build an inventory app");
    expect(renderedMessages[1]).toContain("What should it do?");
    expect(screen.getByText("Unapproved draft")).toBeTruthy();
    expect(screen.getByText("Track inventory")).toBeTruthy();
    expect(screen.getByText("No external dependencies")).toBeTruthy();
  });

  it("offers retry after a failed submit while preserving the draft message", async () => {
    const user = userEvent.setup();
    render(
      <AutonomousScopingWizard state={state} canControl isPending={false} labels={labels} onSubmit={vi.fn(async () => null)} />,
    );
    await user.type(screen.getByRole("textbox"), "Add audit history");
    await user.click(screen.getByRole("button", { name: "Continue" }));
    expect((await screen.findByRole("alert")).textContent).toContain("Could not save");
    expect(screen.getByRole("button", { name: "Retry message" })).toBeTruthy();
    expect((screen.getByRole("textbox") as HTMLTextAreaElement).value).toBe("Add audit history");
  });

  it("keeps the same conversation composer available for approved specification revisions", async () => {
    const user = userEvent.setup();
    const onSubmit = vi.fn(async () => ({ ...state, status: "processing" as const, pending_task_id: "task-revision" }));
    render(
      <AutonomousScopingWizard
        state={{ ...state, status: "ready_for_approval" }}
        canControl
        isPending={false}
        allowFollowUp
        labels={labels}
        onSubmit={onSubmit}
      />,
    );

    expect(screen.getByText("Request a revision in this conversation")).toBeTruthy();
    await user.type(screen.getByRole("textbox"), "Add an export flow");
    await user.click(screen.getByRole("button", { name: "Continue" }));
    expect(onSubmit).toHaveBeenCalledWith("Add an export flow");
  });

  it("approves the exact live draft and refreshes its badge after success", async () => {
    const user = userEvent.setup();
    const specification = { goal: "Track inventory", summary: "Inventory workspace", requirements: [{ id: "r1", text: "Track stock", rationale: "Visibility", source: "conversation" }], constraints: [], non_goals: [], non_functional_requirements: [], definition_of_done: [], acceptance_expectations: [] };
    const onApproveDraft = vi.fn(async () => true);
    render(
      <AutonomousScopingWizard
        state={{ ...state, status: "ready_for_approval", specification }}
        canControl
        isPending={false}
        canApproveDraft
        onApproveDraft={onApproveDraft}
        labels={labels}
        onSubmit={vi.fn()}
      />,
    );

    expect(screen.getByText("Unapproved draft")).toBeTruthy();
    await user.click(screen.getByRole("button", { name: "Approve this specification draft" }));
    expect(onApproveDraft).toHaveBeenCalledTimes(1);
    expect(await screen.findAllByText("Approved")).toHaveLength(2);
    expect(screen.queryByRole("button", { name: "Approve this specification draft" })).toBeNull();
  });

  it("does not offer approval while the server reports missing scoping dimensions", () => {
    const specification = { goal: "Track inventory", summary: "Inventory workspace", requirements: [{ id: "r1", text: "Track stock", rationale: "Visibility", source: "conversation" }], constraints: [], non_goals: [], non_functional_requirements: [], definition_of_done: [], acceptance_expectations: [] };
    render(
      <AutonomousScopingWizard
        state={{ ...state, status: "needs_input", specification, missing_dimensions: ["personas", "scope_in", "target_platforms"] }}
        canControl
        isPending={false}
        canApproveDraft
        onApproveDraft={vi.fn(async () => true)}
        labels={labels}
        onSubmit={vi.fn()}
      />,
    );

    expect(screen.getByText("Still needed: personas, scope_in, target_platforms")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve this specification draft" })).toBeNull();
  });

  it("marks the live draft approved when it matches the approved canonical specification", () => {
    const specification = { goal: "Track inventory", summary: "Inventory workspace", requirements: [{ id: "r1", text: "Track stock", rationale: "Visibility", source: "conversation" }], constraints: [], non_goals: [], non_functional_requirements: [], definition_of_done: [], acceptance_expectations: [] };
    render(
      <AutonomousScopingWizard
        state={{ ...state, status: "ready_for_approval", specification }}
        canControl
        isPending={false}
        approvedSpecification={specification}
        canApproveDraft
        onApproveDraft={vi.fn(async () => true)}
        labels={labels}
        onSubmit={vi.fn()}
      />,
    );

    expect(screen.getByText("Approved")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve this specification draft" })).toBeNull();
  });
});
