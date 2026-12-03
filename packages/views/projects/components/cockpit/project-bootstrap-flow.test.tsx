// @vitest-environment jsdom
import { act, cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { AutonomousProjectSnapshot } from "@multica/core/types";
import { renderWithI18n } from "../../../test/i18n";
import { ProjectBootstrapFlow } from "./project-bootstrap-flow";

afterEach(cleanup);

const snapshot = {
	enabled: true,
	draft: { status: "applied", continuation_started_at: null },
	team: { members: [] },
	health: { active_workflows: 0 },
	workflows: [],
	plan: null,
	specification: null,
} as unknown as AutonomousProjectSnapshot;

describe("ProjectBootstrapFlow scope approval", () => {
	it("keeps planning unavailable while the Project Manager is processing a scope turn", () => {
		const processingSnapshot = {
			...snapshot,
			specification: { status: "approved" },
			scoping: {
				status: "processing",
				specification: { goal: "Current conversational scope" },
			},
		} as unknown as AutonomousProjectSnapshot;
		const onStartProjectPlanning = vi.fn();

		renderWithI18n(
			<ProjectBootstrapFlow
				snapshot={processingSnapshot}
				projectDescription="Legacy project description"
				canControl
				onOpenLeaderChat={vi.fn()}
				onStartProjectPlanning={onStartProjectPlanning}
			/>,
		);

		expect(screen.getByRole("status")).toBeInTheDocument();
		expect(screen.queryByRole("button", { name: "Start task planning" })).not.toBeInTheDocument();
		expect(screen.queryByRole("button", { name: "Review scope" })).not.toBeInTheDocument();
		expect(onStartProjectPlanning).not.toHaveBeenCalled();
	});

	it("shows the exact project description and only starts after explicit approval", async () => {
		const user = userEvent.setup();
		const onStartProjectPlanning = vi.fn();
		const description = "Approved scope\n\n- Turkish first\n- Four screens";

		renderWithI18n(
			<ProjectBootstrapFlow
				snapshot={snapshot}
				projectDescription={description}
				canControl
				onOpenLeaderChat={vi.fn()}
				onStartProjectPlanning={onStartProjectPlanning}
			/>,
		);

		await user.click(screen.getByRole("button", { name: "Review scope" }));
		const reviewedScope = screen.getByText((_, element) =>
			element?.tagName === "DIV" && element.textContent === description,
		);
		expect(reviewedScope.textContent).toBe(description);
		expect(onStartProjectPlanning).not.toHaveBeenCalled();

		await user.click(screen.getByRole("button", { name: "Approve scope and start planning" }));
		expect(onStartProjectPlanning).toHaveBeenCalledWith(description);
	});

  it("waits for a fresh project description before opening the approval dialog", async () => {
    const user = userEvent.setup();
    let resolveRefresh!: () => void;
    const onRefreshProjectScope = vi.fn(
      () => new Promise<void>((resolve) => { resolveRefresh = resolve; }),
    );

    renderWithI18n(
      <ProjectBootstrapFlow
        snapshot={snapshot}
        projectDescription="Cached scope"
        canControl
        onOpenLeaderChat={vi.fn()}
        onRefreshProjectScope={onRefreshProjectScope}
        onStartProjectPlanning={vi.fn()}
      />,
    );

    await user.click(screen.getByRole("button", { name: "Review scope" }));
    expect(onRefreshProjectScope).toHaveBeenCalledOnce();
    expect(screen.queryByRole("heading", { name: "Approve project scope" })).not.toBeInTheDocument();

    await act(async () => resolveRefresh());

    expect(screen.getByRole("heading", { name: "Approve project scope" })).toBeInTheDocument();
  });
});
