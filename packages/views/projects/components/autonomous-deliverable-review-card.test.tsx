// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AutonomousProjectDeliverableReview } from "@multica/core/types";
import { AutonomousDeliverableReviewCard } from "./autonomous-deliverable-review-card";

const review: AutonomousProjectDeliverableReview = {
  status: "awaiting_human_review",
  evidence_digest: "evidence-sha",
  requires_human_review: true,
  risk: "high",
  diff_files: 2,
  diff_lines: 48,
  evidence: { independent_qa_verdict: "approved" },
};

const labels = {
  title: "Review deliverable", risk: "Risk", diff: "Changes", files: "files", lines: "lines",
  digest: "Evidence digest", approve: "Approve", reject: "Request revision",
  rejectionDescription: "Return this task for revision.", reason: "Reason",
  reasonPlaceholder: "Describe changes...", reasonRequired: "Enter a reason.", cancel: "Cancel",
  submitReject: "Request revision", evidence: "Evidence bundle", decisionError: "Could not record",
  adminOnly: "Admins only",
};

afterEach(cleanup);

describe("AutonomousDeliverableReviewCard", () => {
  it("requires a revision reason and submits the exact evidence digest", async () => {
    const user = userEvent.setup();
    const onDecision = vi.fn(async () => true);
    render(<AutonomousDeliverableReviewCard review={review} nodeTitle="Implement API" canControl isPending={false} labels={labels} onDecision={onDecision} />);

    await user.click(screen.getByRole("button", { name: "Request revision" }));
    const buttonsAfterOpen = screen.getAllByRole("button", { name: "Request revision" });
    const submitEmpty = buttonsAfterOpen.at(-1);
    if (!submitEmpty) throw new Error("expected rejection submit control");
    await user.click(submitEmpty);
    expect(screen.getByRole("alert").textContent).toBe("Enter a reason.");

    await user.type(screen.getByLabelText("Reason"), "Add a regression test");
    const buttonsAfterReason = screen.getAllByRole("button", { name: "Request revision" });
    const submitWithReason = buttonsAfterReason.at(-1);
    if (!submitWithReason) throw new Error("expected rejection submit control");
    await user.click(submitWithReason);
    expect(onDecision).toHaveBeenCalledWith("reject", "evidence-sha", "Add a regression test");
  });

  it("keeps decision actions hidden after a deliverable is approved", () => {
    const onDecision = vi.fn(async () => true);
    render(
      <AutonomousDeliverableReviewCard
        review={{ ...review, status: "ready" }}
        nodeTitle="Implement API"
        canControl
        isPending={false}
        labels={labels}
        onDecision={onDecision}
      />,
    );

    expect(screen.getByText("ready")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Request revision" })).toBeNull();
    expect(onDecision).not.toHaveBeenCalled();
  });

  it("does not offer decisions when backend marks evidence as not requiring human review", () => {
    render(
      <AutonomousDeliverableReviewCard
        review={{ ...review, requires_human_review: false }}
        nodeTitle="Implement API"
        canControl
        isPending={false}
        labels={labels}
        onDecision={vi.fn(async () => true)}
      />,
    );

    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Request revision" })).toBeNull();
  });
});
