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
	let startProjectAutonomousPlanning: ReturnType<typeof vi.fn>;

	beforeEach(() => {
		queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
		startProjectAutonomousPlanning = vi.fn().mockRejectedValue(
			new ApiError(
				"project description changed; review the current scope before starting planning",
				409,
				"Conflict",
				{ code: "project_scope_changed" },
			),
		);
		setApiInstance({ startProjectAutonomousPlanning } as unknown as ApiClient);
	});

	afterEach(() => {
		queryClient.clear();
		vi.restoreAllMocks();
	});

	it("invalidates the project detail after the reviewed scope becomes stale", async () => {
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

		expect(queryClient.getQueryState(projectQueryKey)?.isInvalidated).toBe(true);
	});
});
