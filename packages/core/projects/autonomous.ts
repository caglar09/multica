import type {
  AutonomousRoleRuntimeAssignment,
  ReviewAutonomousProjectDocSyncDecision,
  UpdateAutonomousBrainConfig,
} from "../types";
import { queryOptions, useMutation, useQueryClient } from "@tanstack/react-query";
import { ApiError, api, errorCode } from "../api";
import { useWorkspaceId } from "../hooks";
import { projectKeys } from "./queries";

export const autonomousProjectKeys = {
  all: (wsId: string) => ["autonomous-projects", wsId] as const,
  detail: (wsId: string, projectId: string) =>
    [...autonomousProjectKeys.all(wsId), "detail", projectId] as const,
};

export function autonomousProjectOptions(wsId: string, projectId: string) {
  return queryOptions({
    queryKey: autonomousProjectKeys.detail(wsId, projectId),
    queryFn: () => api.getProjectAutonomous(projectId),
    refetchInterval: 5000,
    staleTime: 1500,
  });
}

export function autonomousProjectDocSyncInboxOptions(wsId: string, projectId: string) {
  return queryOptions({
    queryKey: [...autonomousProjectKeys.detail(wsId, projectId), "doc-sync-inbox"] as const,
    queryFn: () => api.getProjectAutonomousDocSyncInbox(projectId),
    refetchInterval: 5000,
  });
}

export function autonomousProjectDocSyncStatusOptions(wsId: string, projectId: string) {
  return queryOptions({
    queryKey: [...autonomousProjectKeys.detail(wsId, projectId), "doc-sync-status"] as const,
    queryFn: () => api.getProjectAutonomousDocSyncStatus(projectId),
    refetchInterval: 5000,
  });
}

export function useReviewAutonomousProjectDocSyncInbox() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();
  return useMutation({
    mutationFn: ({ projectId, inboxId, review }: {
      projectId: string;
      inboxId: number;
      review: ReviewAutonomousProjectDocSyncDecision;
    }) => api.reviewProjectAutonomousDocSyncInbox(projectId, inboxId, review),
    onSettled: (_data, _error, vars) => {
      qc.invalidateQueries({
        queryKey: [...autonomousProjectKeys.detail(wsId, vars.projectId), "doc-sync-inbox"],
      });
      qc.invalidateQueries({
        queryKey: [...autonomousProjectKeys.detail(wsId, vars.projectId), "doc-sync-status"],
      });
      qc.invalidateQueries({ queryKey: autonomousProjectKeys.detail(wsId, vars.projectId) });
    },
  });
}

export function projectLeaderChatOptions(wsId: string, projectId: string) {
  return queryOptions({
    queryKey: [...autonomousProjectKeys.detail(wsId, projectId), "leader-chat"] as const,
    queryFn: () => api.getProjectLeaderChat(projectId),
    staleTime: 5000,
  });
}

export function projectLeaderChangesOptions(wsId: string, projectId: string) {
  return queryOptions({
    queryKey: [...autonomousProjectKeys.detail(wsId, projectId), "leader-changes"] as const,
    queryFn: () => api.listProjectLeaderChanges(projectId),
    refetchInterval: 5000,
  });
}

export function useApproveProjectLeaderChange() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();
  return useMutation({
    mutationFn: ({ projectId, changeRequestId }: { projectId: string; changeRequestId: string }) =>
      api.approveProjectLeaderChange(projectId, changeRequestId),
    onSettled: (_data, _error, vars) => {
      qc.invalidateQueries({ queryKey: autonomousProjectKeys.detail(wsId, vars.projectId) });
    },
  });
}

export function useRejectProjectLeaderChange() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();
  return useMutation({
    mutationFn: ({ projectId, changeRequestId }: { projectId: string; changeRequestId: string }) =>
      api.rejectProjectLeaderChange(projectId, changeRequestId),
    onSettled: (_data, _error, vars) => {
      qc.invalidateQueries({ queryKey: autonomousProjectKeys.detail(wsId, vars.projectId) });
    },
  });
}

function useAutonomousControlMutation<TData>(
  mutationFn: (projectId: string) => Promise<TData>,
) {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn,
    onSettled: (_data, _err, projectId) => {
      qc.invalidateQueries({
        queryKey: autonomousProjectKeys.detail(wsId, projectId),
      });
    },
  });
}

export function usePauseAutonomousProject() {
  return useAutonomousControlMutation((projectId) =>
    api.pauseProjectAutonomous(projectId),
  );
}

export function useResumeAutonomousProject() {
  return useAutonomousControlMutation((projectId) =>
    api.resumeProjectAutonomous(projectId),
  );
}

export function useCancelAutonomousProject() {
  return useAutonomousControlMutation((projectId) =>
    api.cancelProjectAutonomous(projectId),
  );
}

export function useReplanAutonomousProject() {
  return useAutonomousControlMutation((projectId) =>
    api.replanProjectAutonomous(projectId),
  );
}

export function useApproveAutonomousProjectPlan() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn: ({ projectId, planDigest }: { projectId: string; planDigest: string }) =>
      api.approveProjectAutonomousPlan(projectId, planDigest),
    onSettled: (_data, _err, vars) => {
      qc.invalidateQueries({
        queryKey: autonomousProjectKeys.detail(wsId, vars.projectId),
      });
    },
  });
}

function useAutonomousDraftMutation<TVariables, TData>(
  mutationFn: (projectId: string, variables: TVariables) => Promise<TData>,
) {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();
  return useMutation({
    mutationFn: ({ projectId, ...variables }: { projectId: string } & TVariables) =>
      mutationFn(projectId, variables as TVariables),
    onSettled: (_data, _error, vars) => {
      qc.invalidateQueries({ queryKey: autonomousProjectKeys.detail(wsId, vars.projectId) });
    },
  });
}

export function useAdvanceAutonomousScoping() {
  return useAutonomousDraftMutation((projectId, vars: { message: string }) =>
    api.advanceProjectAutonomousScoping(projectId, vars.message),
  );
}

export function useApproveAutonomousProjectScoping() {
  return useAutonomousDraftMutation((projectId, vars: { specification: import("../types").PortableProjectSpecification }) =>
    api.approveProjectAutonomousScoping(projectId, vars.specification),
  );
}

export function useUpdateAutonomousTeamDraft() {
  return useAutonomousDraftMutation((projectId, vars: { plan: import("../types").AutonomousTeamPlan }) =>
    api.updateProjectAutonomousTeamDraft(projectId, vars.plan),
  );
}

export function useUpdateAutonomousPlanDraft() {
  return useAutonomousDraftMutation((projectId, vars: { plan: import("../types").AutonomousProjectPlanSnapshot }) =>
    api.updateProjectAutonomousPlanDraft(projectId, vars.plan),
  );
}

export function useDecideAutonomousDeliverable() {
  return useAutonomousDraftMutation((projectId, vars: {
    nodeId: string;
    decision: "approve" | "reject";
    evidenceDigest: string;
    rationale?: string;
  }) => api.decideAutonomousProjectDeliverable(
    projectId,
    vars.nodeId,
    vars.decision,
    vars.evidenceDigest,
    vars.rationale,
  ));
}

export function useApproveAutonomousProjectSpecification() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn: ({ projectId, changeRequestId, specificationDigest }: {
      projectId: string;
      changeRequestId: string;
      specificationDigest: string;
    }) => api.approveProjectSpecification(projectId, changeRequestId, specificationDigest),
    onSettled: (_data, _error, vars) => {
      qc.invalidateQueries({ queryKey: autonomousProjectKeys.detail(wsId, vars.projectId) });
    },
  });
}

export function useRejectAutonomousProjectSpecification() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn: ({ projectId, changeRequestId, specificationDigest, reason }: {
      projectId: string;
      changeRequestId: string;
      specificationDigest: string;
      reason: string;
    }) => api.rejectProjectSpecification(projectId, changeRequestId, specificationDigest, reason),
    onSettled: (_data, _error, vars) => {
      qc.invalidateQueries({ queryKey: autonomousProjectKeys.detail(wsId, vars.projectId) });
    },
  });
}

export function useRestartAutonomousWorkflow() {
  return useAutonomousControlMutation((projectId) =>
    api.restartProjectAutonomousWorkflow(projectId),
  );
}

export function useRerunAutonomousIssue() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn: ({
      issueId,
      taskId,
    }: {
      projectId: string;
      issueId: string;
      taskId?: string;
    }) => api.rerunIssue(issueId, taskId),
    onSettled: (_data, _err, vars) => {
      qc.invalidateQueries({
        queryKey: autonomousProjectKeys.detail(wsId, vars.projectId),
      });
    },
  });
}

export function useRetryAutonomousAction() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn: ({
      projectId,
      actionId,
    }: {
      projectId: string;
      actionId: string;
    }) => api.retryProjectAutonomousAction(projectId, actionId),
    onSettled: (_data, _err, vars) => {
      qc.invalidateQueries({
        queryKey: autonomousProjectKeys.detail(wsId, vars.projectId),
      });
    },
  });
}



export function useUpdateAutonomousBrain() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn: ({
      projectId,
      config,
    }: {
      projectId: string;
      config: UpdateAutonomousBrainConfig;
    }) => api.updateProjectAutonomousBrain(projectId, config),
    onSettled: (_data, _err, vars) => {
      qc.invalidateQueries({
        queryKey: autonomousProjectKeys.detail(wsId, vars.projectId),
      });
    },
  });
}

export function useConfirmAutonomousTeam() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn: ({
      projectId,
      assignments,
      selectionDigest,
    }: {
      projectId: string;
      assignments: AutonomousRoleRuntimeAssignment[];
      selectionDigest: string;
    }) => api.confirmProjectAutonomousTeam(projectId, assignments, selectionDigest),
    onSettled: (_data, _err, vars) => {
      qc.invalidateQueries({
        queryKey: autonomousProjectKeys.detail(wsId, vars.projectId),
      });
    },
  });
}

export function useStartAutonomousProjectPlanning() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn: async ({ projectId, approvedProjectDescription }: {
      projectId: string;
      approvedProjectDescription?: string;
    }) => {
      if (approvedProjectDescription !== undefined) {
        const currentProject = await api.getProject(projectId);
        if (currentProject.description !== approvedProjectDescription) {
          qc.setQueryData(projectKeys.detail(wsId, projectId), currentProject);
          throw new ApiError(
            "project description changed; review the current scope before starting planning",
            409,
            "Conflict",
            { code: "project_scope_changed" },
          );
        }
      }
      return api.startProjectAutonomousPlanning(projectId, approvedProjectDescription);
    },
    onError: (error, vars) => {
      if (errorCode(error) === "project_scope_changed") {
        qc.invalidateQueries({ queryKey: projectKeys.detail(wsId, vars.projectId) });
      }
    },
    onSettled: (_data, _error, vars) => {
      qc.invalidateQueries({ queryKey: autonomousProjectKeys.detail(wsId, vars.projectId) });
    },
  });
}

export function useResolveAutonomousEscalation() {
  const qc = useQueryClient();
  const wsId = useWorkspaceId();

  return useMutation({
    mutationFn: ({
      projectId,
      escalationId,
      decision,
      note,
    }: {
      projectId: string;
      escalationId: string;
      decision: "approved" | "rejected";
      note?: string;
    }) =>
      api.resolveProjectAutonomousEscalation(
        projectId,
        escalationId,
        decision,
        note,
      ),
    onSettled: (_data, _err, vars) => {
      qc.invalidateQueries({
        queryKey: autonomousProjectKeys.detail(wsId, vars.projectId),
      });
    },
  });
}
