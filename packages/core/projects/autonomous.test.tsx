/**
 * @vitest-environment jsdom
 */
import { act, renderHook } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError, setApiInstance } from "../api";
import type { ApiClient } from "../api/client";
import { projectKeys } from "./queries";
import { useStartAutonomousProjectPlanning } from "./autonomous";

vi.mock("../hooks", () => ({
	useWorkspaceId: () => "ws-1",
}));

function createWrapper(client: QueryClient) {
	return function Wrapper({ children }: { children: ReactNode }) {
		return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
	};
}

describe("useStartAutonomousProjectPlanning", () => {
	let queryClient: QueryClient;
  let getProject: ReturnType<typeof vi.fn>;
	let startProjectAutonomousPlanning: ReturnType<typeof vi.fn>;

	beforeEach(() => {
		queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    getProject = vi.fn().mockResolvedValue({ id: "p1", description: "current scope" });
		startProjectAutonomousPlanning = vi.fn().mockRejectedValue(
			new ApiError(
				"project description changed; review the current scope before starting planning",
				409,
				"Conflict",
				{ code: "project_scope_changed" },
			),
		);
    setApiInstance({ getProject, startProjectAutonomousPlanning } as unknown as ApiClient);
	});

	afterEach(() => {
		queryClient.clear();
		vi.restoreAllMocks();
	});

  it("refreshes changed project scope and refuses approval until it is reviewed again", async () => {
		const projectQueryKey = projectKeys.detail("ws-1", "p1");
		queryClient.setQueryData(projectQueryKey, { id: "p1", description: "old scope" });
		const { result } = renderHook(() => useStartAutonomousProjectPlanning(), {
			wrapper: createWrapper(queryClient),
		});

    await act(async () => {
			await expect(
				result.current.mutateAsync({
					projectId: "p1",
					approvedProjectDescription: "old scope",
				}),
			).rejects.toMatchObject({ body: { code: "project_scope_changed" } });
		});

    expect(getProject).toHaveBeenCalledWith("p1");
    expect(startProjectAutonomousPlanning).not.toHaveBeenCalled();
    expect(queryClient.getQueryData(projectQueryKey)).toEqual({
      id: "p1",
      description: "current scope",
    });
		expect(queryClient.getQueryState(projectQueryKey)?.isInvalidated).toBe(true);
	});

  it("still checks for a concurrent scope change after fetching the current project", async () => {
    getProject.mockResolvedValue({ id: "p1", description: "old scope" });
    const projectQueryKey = projectKeys.detail("ws-1", "p1");
    queryClient.setQueryData(projectQueryKey, { id: "p1", description: "old scope" });
    const { result } = renderHook(() => useStartAutonomousProjectPlanning(), {
      wrapper: createWrapper(queryClient),
    });

    await act(async () => {
      await expect(
        result.current.mutateAsync({
          projectId: "p1",
          approvedProjectDescription: "old scope",
        }),
      ).rejects.toMatchObject({ body: { code: "project_scope_changed" } });
    });

    expect(startProjectAutonomousPlanning).toHaveBeenCalledWith("p1", "old scope");
    expect(queryClient.getQueryState(projectQueryKey)?.isInvalidated).toBe(true);
  });
});
