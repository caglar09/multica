// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AutonomousTeamDraft } from "@multica/core/types";
import { AutonomousTeamComposerCard } from "./autonomous-team-composer-card";

afterEach(cleanup);

const draft: AutonomousTeamDraft = {
  status: "awaiting_configuration",
  planner_name: "planner",
  planner_model: null,
  plan: {
    version: 1,
    intent: "Implement a feature",
    implementation_role: "backend_engineer",
    roles: [
      {
        role: "product_manager",
        family: "management",
        display_name: "Project manager",
        required: true,
        authority: {
          allowed_write_globs: [],
          forbidden_globs: [],
          can_execute_shell: false,
          can_mutate_repo: false,
          can_approve_qa: false,
        },
      },
      {
        role: "backend_engineer",
        family: "engineering",
        display_name: "Backend engineer",
        required: true,
        authority: {
          allowed_write_globs: ["server/**"],
          forbidden_globs: [],
          can_execute_shell: true,
          can_mutate_repo: true,
          can_approve_qa: false,
        },
      },
      {
        role: "qa_engineer",
        family: "verification",
        display_name: "QA engineer",
        required: true,
        authority: {
          allowed_write_globs: [],
          forbidden_globs: [],
          can_execute_shell: false,
          can_mutate_repo: false,
          can_approve_qa: true,
        },
      },
    ],
  },
  default_runtime_id: "runtime-1",
  default_skill_ids: [],
  created_at: "",
  updated_at: "2026-11-04T00:00:00Z",
  selection_digest: "old-selection-digest",
  continuation_started_at: null,
  continuation_completed_at: null,
};

const labels = {
  title: "Team draft",
  edit: "Edit team",
  cancel: "Cancel",
  addRole: "Add role",
  removeRole: "Remove role",
  role: "Role",
  displayName: "Display name",
  family: "Family",
  allowedGlobs: "Allowed write paths",
  forbiddenGlobs: "Forbidden paths",
  canExecuteShell: "Can execute shell",
  canMutateRepo: "Can mutate repository",
  canApproveQa: "Can approve QA",
  save: "Save team",
  digest: "Selection digest",
  saveError: "Could not save the team draft.",
};

describe("AutonomousTeamComposerCard", () => {
  it("saves the backend team plan shape and displays the refreshed selection digest", async () => {
    const user = userEvent.setup();
    const onSave = vi.fn().mockResolvedValue("new-selection-digest");
    render(
      <AutonomousTeamComposerCard
        draft={draft}
        canControl
        isPending={false}
        labels={labels}
        onSave={onSave}
      />,
    );

    await user.click(screen.getByRole("button", { name: labels.edit }));
    fireEvent.change(screen.getAllByLabelText(labels.allowedGlobs)[1]!, { target: { value: "server/**, packages/core/**" } });
    await user.click(screen.getByRole("button", { name: labels.save }));

    expect(onSave).toHaveBeenCalledOnce();
    expect(onSave.mock.calls[0]?.[0].roles?.[1]).toMatchObject({
      role: "backend_engineer",
      family: "engineering",
      required: true,
      authority: {
        allowed_write_globs: ["server/**", "packages/core/**"],
        can_execute_shell: true,
        can_mutate_repo: true,
        can_approve_qa: false,
      },
    });
    expect(screen.getByText(/new-selection-digest/)).toBeTruthy();
  });

  it("does not offer editing to non-admin users", () => {
    render(
      <AutonomousTeamComposerCard
        draft={draft}
        canControl={false}
        isPending={false}
        labels={labels}
        onSave={vi.fn()}
      />,
    );

    expect(screen.queryByRole("button", { name: labels.edit })).toBeNull();
  });
});
