/* eslint-disable i18next/no-literal-string, no-restricted-syntax */
"use client";

import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useQueries, useQuery } from "@tanstack/react-query";
import {
  Activity,
  AlertTriangle,
  Brain,
  CircleDot,
  Pause,
  Play,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  GitBranch,
  Gauge,
  CheckCircle2,
  LoaderCircle,
  Users,
  Workflow,
  Sparkles,
  ListChecks,
} from "lucide-react";
import { toast } from "sonner";
import { api, clientErrorMessage, errorCode } from "@multica/core/api";

import type {
  AutonomousActivityItem,
  AutonomousDecision,
  AutonomousDiagnostic,
  AutonomousProjectSnapshot,
  AutonomousRoleRuntimeAssignment,
  UpdateAutonomousBrainConfig,
  AutonomousTeamMember,
  AutonomousWorkflowRun,
} from "@multica/core/types";
import {
  autonomousProjectOptions,
  autonomousProjectDocSyncInboxOptions,
  useConfirmAutonomousTeam,
  usePauseAutonomousProject,
  useReplanAutonomousProject,
  useRerunAutonomousIssue,
  useRestartAutonomousWorkflow,
  useResumeAutonomousProject,
  useRetryAutonomousAction,
  useUpdateAutonomousBrain,
  useApproveAutonomousProjectPlan,
  useApproveAutonomousProjectSpecification,
  useUpdateAutonomousPlanDraft,
  useDecideAutonomousDeliverable,
  useReviewAutonomousProjectDocSyncInbox,
  useUpdateAutonomousTeamDraft,
  useAdvanceAutonomousScoping,
  useApproveAutonomousProjectScoping,
  useRejectAutonomousProjectSpecification,
  useResolveAutonomousEscalation,
  projectLeaderChatOptions,
  projectLeaderChangesOptions,
  useApproveProjectLeaderChange,
  useRejectProjectLeaderChange,
} from "@multica/core/projects";
import { chatMessagesOptions } from "@multica/core/chat/queries";
import { useWorkspaceId } from "@multica/core/hooks";
import { runtimeModelsOptions } from "@multica/core/runtimes";
import { useWorkspacePaths } from "@multica/core/paths";
import { cn } from "@multica/ui/lib/utils";
import { Badge } from "@multica/ui/components/ui/badge";
import { Button } from "@multica/ui/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@multica/ui/components/ui/card";
import { Skeleton } from "@multica/ui/components/ui/skeleton";
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@multica/ui/components/ui/tabs";
import { useNavigation } from "../../navigation";
import { CreateSkillDialog } from "../../skills/components/create-skill-dialog";
import { useT } from "../../i18n";
import { ProjectManagerHub } from "./project-manager-hub";
import { AutonomousPlanApprovalCard } from "./autonomous-plan-approval-card";
import { AutonomousSpecificationApprovalCard } from "./autonomous-specification-approval-card";
import { AutonomousDeliverableReviewCard } from "./autonomous-deliverable-review-card";
import { AutonomousTeamComposerCard } from "./autonomous-team-composer-card";
import { AutonomousScopingWizard } from "./autonomous-scoping-wizard";
import { AutonomousDocSyncInboxCard } from "./autonomous-doc-sync-inbox-card";
import { isTeamRuntimeOnline, resolveInitialTeamRuntimeId } from "./autonomous-team-config";
import { QualityGateEvidenceCard } from "./quality-gate-evidence-card";
import { RequirementCoverageTab } from "./requirement-coverage-tab";

function formatTime(value: string | null | undefined): string {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  }).format(date);
}

function formatRelative(value: string | null | undefined): string {
  if (!value) return "—";
  const date = new Date(value);
  const diff = Date.now() - date.getTime();
  if (!Number.isFinite(diff)) return value;
  const minutes = Math.round(diff / 60000);
  if (Math.abs(minutes) < 1) return "now";
  if (minutes < 60) return String(minutes) + "m ago";
  const hours = Math.round(minutes / 60);
  if (hours < 24) return String(hours) + "h ago";
  return String(Math.round(hours / 24)) + "d ago";
}

function healthVariant(
  status: string,
): "default" | "secondary" | "destructive" | "outline" {
  switch (status) {
    case "attention":
      return "destructive";
    case "running":
      return "default";
    case "paused":
      return "secondary";
    default:
      return "outline";
  }
}

function statusDotClass(status: string): string {
  switch (status) {
    case "running":
    case "dispatched":
      return "bg-emerald-500";
    case "queued":
    case "waiting_local_directory":
    case "deferred":
      return "bg-amber-500";
    case "failed":
    case "blocked":
      return "bg-destructive";
    case "completed":
    case "done":
      return "bg-sky-500";
    default:
      return "bg-muted-foreground/60";
  }
}

function isRunningActivity(item: AutonomousActivityItem): boolean {
  return item.type.endsWith(".running") || item.type.endsWith(".dispatched");
}

function BootstrapProgress({
  snapshot,
  onOpenAgent,
}: {
  snapshot: AutonomousProjectSnapshot;
  onOpenAgent: (agentID: string) => void;
}) {
  const teamPlanned = snapshot.activity.some((item) => item.type === "team.planned");
  const teamConfirmed = snapshot.activity.some((item) => item.type === "team.confirmed");
  const taskCreation = snapshot.activity.find((item) => item.type.startsWith("backlog."));
  const planningActivity = snapshot.activity.find((item) => item.type.startsWith("planning."));
  const liveActivity = snapshot.activity.find(isRunningActivity);
  const steps = [
    ["Project brief", Boolean(snapshot.bootstrap)],
    ["Team planned", teamPlanned],
    ["Team approved", teamConfirmed],
    ["Team provisioned", Boolean(snapshot.team)],
    ["Project tasks", Boolean(taskCreation || snapshot.plan?.nodes.length)],
    ["Work started", Boolean(liveActivity || snapshot.workflows.length)],
  ] as const;
  const current = steps.findIndex(([, complete]) => !complete);

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          {liveActivity ? (
            <LoaderCircle className="size-4 animate-spin text-emerald-500" />
          ) : (
            <CircleDot className="size-4" />
          )}
          Project bootstrap
        </CardTitle>
        <CardDescription>
          The autonomous team is turning the approved brief into runnable project work.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <ol className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3" aria-label="Project bootstrap progress">
          {steps.map(([label, complete], index) => {
            const active = index === current || (index === steps.length - 1 && Boolean(liveActivity));
            return (
              <li
                key={label}
                className={cn(
                  "flex items-center gap-2 rounded-lg border px-3 py-2 text-caption",
                  active && "border-emerald-500/40 bg-emerald-500/5 text-foreground",
                )}
              >
                {active ? (
                  <span className="relative flex size-3" aria-hidden="true">
                    <span className="absolute inline-flex size-full animate-ping rounded-full bg-emerald-500/70" />
                    <span className="relative inline-flex size-3 rounded-full bg-emerald-500" />
                  </span>
                ) : complete ? (
                  <CheckCircle2 className="size-3.5 text-emerald-500" aria-hidden="true" />
                ) : (
                  <span className="size-3 rounded-full border border-muted-foreground/40" aria-hidden="true" />
                )}
                <span>{label}</span>
                {label === "Project tasks" && planningActivity?.agent_id ? (
                  <button
                    type="button"
                    onClick={() => onOpenAgent(planningActivity.agent_id as string)}
                    className="ml-auto text-caption text-primary hover:underline"
                  >
                    Open planner logs
                  </button>
                ) : active ? <span className="ml-auto text-emerald-600 dark:text-emerald-400">Live</span> : null}
              </li>
            );
          })}
        </ol>
        {liveActivity ? (
          <div className="rounded-lg border border-emerald-500/40 bg-emerald-500/5 p-3" role="status">
            <div className="flex items-center gap-2 font-medium text-emerald-700 dark:text-emerald-300">
              <LoaderCircle className="size-4 animate-spin" aria-hidden="true" />
              {liveActivity.title}
            </div>
            {liveActivity.detail ? (
              <div className="mt-1 text-caption text-muted-foreground">{liveActivity.detail}</div>
            ) : null}
          </div>
        ) : null}
      </CardContent>
    </Card>
  );
}

function autonomousControlErrorMessage(error: unknown, fallback: string): string {
  switch (errorCode(error)) {
    case "autonomous_control_persist_failed":
      return "Pause/resume could not be persisted. Check the autonomous control migration and database logs.";
    case "autonomous_repair_ownership_failed":
      return "Repair stopped while reconciling stale plan ownership.";
    case "autonomous_repair_action_lease_failed":
      return "Repair could not release an expired workflow action lease.";
    case "autonomous_repair_workflow_state_failed":
      return "Repair could not read the project's workflow state.";
    case "autonomous_repair_unstarted_state_failed":
      return "Repair could not inspect issues that have no workflow run.";
    case "autonomous_repair_readiness_failed":
      return "Repair could not recompute dependency readiness.";
    case "autonomous_repair_scheduling_failed":
      return "Repair could not resume the project scheduler.";
    case "autonomous_repair_failed":
      return "Autonomous repair failed before the project could continue.";
    default:
      return clientErrorMessage(error) ?? fallback;
  }
}

function isReplanPending(snapshot: AutonomousProjectSnapshot): boolean {
  const requested = snapshot.control.replan_requested_at;
  if (!requested) return false;
  const completed = snapshot.control.replan_completed_at;
  if (!completed) return true;
  return new Date(completed).getTime() < new Date(requested).getTime();
}

function TeamDraftConfigurator({
  snapshot,
  canControl,
  isPending,
  onConfirm,
  onCreateSkill,
}: {
  snapshot: AutonomousProjectSnapshot;
  canControl: boolean;
  isPending: boolean;
  onConfirm: (assignments: AutonomousRoleRuntimeAssignment[], selectionDigest: string) => void;
  onCreateSkill: () => void;
}) {
  const draft = snapshot.draft;
  const roles = draft?.plan.roles ?? [];
  const [assignments, setAssignments] = useState<
    Record<
      string,
      {
        runtime_id: string;
        model: string;
        skill_mode: "inherit" | "custom";
        skill_ids: string[];
      }
    >
  >({});

  useEffect(() => {
    if (!draft) {
      setAssignments({});
      return;
    }
    const fallbackRuntime = resolveInitialTeamRuntimeId(draft.default_runtime_id, snapshot.runtimes);
    const next: Record<
      string,
      {
        runtime_id: string;
        model: string;
        skill_mode: "inherit" | "custom";
        skill_ids: string[];
      }
    > = {};
    for (const role of draft.plan.roles ?? []) {
      next[role.role] = {
        runtime_id: fallbackRuntime,
        model: "",
        skill_mode: "inherit",
        skill_ids: [],
      };
    }
    setAssignments(next);
  }, [draft?.updated_at, draft?.default_runtime_id, snapshot.runtimes.length]);

  const modelQueries = useQueries({
    queries: roles.map((role) =>
      runtimeModelsOptions(assignments[role.role]?.runtime_id),
    ),
  });

  if (!draft) return null;

  const provisioning = draft.status === "provisioning";
  const allConfigured =
    roles.length > 0 &&
    Boolean(draft?.selection_digest) &&
    roles.every((role) => isTeamRuntimeOnline(assignments[role.role]?.runtime_id ?? "", snapshot.runtimes));

  const setRuntime = (role: string, runtimeId: string) => {
    setAssignments((current) => ({
      ...current,
      [role]: {
        runtime_id: runtimeId,
        model: "",
        skill_mode: current[role]?.skill_mode ?? "inherit",
        skill_ids: current[role]?.skill_ids ?? [],
      },
    }));
  };

  const setModel = (role: string, model: string) => {
    setAssignments((current) => ({
      ...current,
      [role]: {
        ...(current[role] ?? {
          runtime_id: "",
          model: "",
          skill_mode: "inherit" as const,
          skill_ids: [],
        }),
        model,
      },
    }));
  };

  const setSkillMode = (role: string, skillMode: "inherit" | "custom") => {
    setAssignments((current) => ({
      ...current,
      [role]: {
        ...(current[role] ?? {
          runtime_id: "",
          model: "",
          skill_mode: "inherit" as const,
          skill_ids: [],
        }),
        skill_mode: skillMode,
      },
    }));
  };

  const setAllSkills = (role: string, selected: boolean) => {
    setAssignments((current) => ({
      ...current,
      [role]: {
        ...(current[role] ?? {
          runtime_id: "",
          model: "",
          skill_mode: "custom" as const,
          skill_ids: [],
        }),
        skill_mode: "custom",
        skill_ids: selected ? snapshot.skills.map((skill) => skill.id) : [],
      },
    }));
  };

  const toggleSkill = (role: string, skillId: string) => {
    setAssignments((current) => {
      const entry = current[role] ?? {
        runtime_id: "",
        model: "",
        skill_mode: "custom" as const,
        skill_ids: [],
      };
      const selected = entry.skill_ids.includes(skillId);
      return {
        ...current,
        [role]: {
          ...entry,
          skill_mode: "custom",
          skill_ids: selected
            ? entry.skill_ids.filter((id) => id !== skillId)
            : [...entry.skill_ids, skillId],
        },
      };
    });
  };

  const submit = () => {
    if (!allConfigured || provisioning || isPending) return;
    if (!draft?.selection_digest) return;
    onConfirm(
      roles.map((role) => ({
        role: role.role,
        runtime_id: assignments[role.role]?.runtime_id ?? "",
        model: assignments[role.role]?.model || undefined,
        skill_mode: assignments[role.role]?.skill_mode ?? "inherit",
        skill_ids:
          assignments[role.role]?.skill_mode === "custom"
            ? assignments[role.role]?.skill_ids ?? []
            : [],
      })),
      draft.selection_digest,
    );
  };

  return (
    <Card className="mb-5 border-primary/30">
      <CardHeader>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <CardTitle className="flex items-center gap-2">
              <Users className="size-4" />
              Configure the proposed Technology Team
              <Badge variant={provisioning ? "secondary" : "outline"}>
                {provisioning ? "creating team" : "approval required"}
              </Badge>
            </CardTitle>
            <CardDescription className="mt-1 max-w-3xl">
              The runtime-backed planner has proposed the roles, but no
              specialist agent is created until you choose which CLI/runtime
              each role will use. Workspace skills selected here are attached
              during creation. You can also pin a CLI model per role. Skills default
              to inherit mode, so manual skill selection is optional.
            </CardDescription>
          </div>
          <div className="text-right text-caption text-muted-foreground">
            <div>{draft.planner_name}</div>
            <div>{draft.planner_model ?? "runtime default"}</div>
          </div>
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="space-y-3">
          {roles.map((role, roleIndex) => {
            const selected = assignments[role.role] ?? {
              runtime_id: "",
              model: "",
              skill_mode: "inherit" as const,
              skill_ids: [],
            };
            const modelQuery = modelQueries[roleIndex];
            const runtimeModels = modelQuery?.data?.models ?? [];
            const modelSupported = modelQuery?.data?.supported !== false;
            return (
              <div
                key={role.role}
                className="rounded-xl border bg-muted/10 p-3"
              >
                <div className="flex flex-col gap-3 xl:grid xl:grid-cols-[minmax(210px,1fr)_minmax(190px,0.75fr)_minmax(190px,0.75fr)_minmax(300px,1.25fr)]">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="font-medium">{role.display_name}</span>
                      <Badge variant="outline">{role.family}</Badge>
                    </div>
                    <div className="mt-1 font-mono text-[11px] text-muted-foreground">
                      {role.role}
                    </div>
                    {role.reason ? (
                      <p className="mt-2 text-caption text-muted-foreground">
                        {role.reason}
                      </p>
                    ) : null}
                  </div>

                  <label className="block">
                    <span className="mb-1.5 block text-caption font-medium text-muted-foreground">
                      CLI / Runtime
                    </span>
                    <select
                      value={selected.runtime_id}
                      onChange={(event) =>
                        setRuntime(role.role, event.target.value)
                      }
                      disabled={!canControl || provisioning || isPending}
                      className="h-9 w-full rounded-md border bg-background px-2 text-body"
                    >
                      <option value="">Select runtime…</option>
                      {snapshot.runtimes.map((runtime) => (
                        <option
                          key={runtime.id}
                          value={runtime.id}
                          disabled={runtime.status !== "online"}
                        >
                          {runtime.provider} · {runtime.name}
                          {runtime.status === "online"
                            ? ""
                            : " · " + runtime.status}
                        </option>
                      ))}
                    </select>
                  </label>

                  <label className="block">
                    <span className="mb-1.5 block text-caption font-medium text-muted-foreground">
                      Model
                    </span>
                    <select
                      value={selected.model}
                      onChange={(event) =>
                        setModel(role.role, event.target.value)
                      }
                      disabled={
                        !canControl ||
                        provisioning ||
                        isPending ||
                        !selected.runtime_id ||
                        modelQuery?.isLoading
                      }
                      className="h-9 w-full rounded-md border bg-background px-2 text-body"
                    >
                      <option value="">
                        {modelQuery?.isLoading
                          ? "Discovering models…"
                          : "Runtime default"}
                      </option>
                      {runtimeModels.map((model) => (
                        <option key={model.id} value={model.id}>
                          {model.label || model.id}
                          {model.default ? " · default" : ""}
                        </option>
                      ))}
                    </select>
                    {modelQuery?.isError ? (
                      <span className="mt-1 block text-[11px] text-destructive">
                        Model discovery failed; runtime default will be used.
                      </span>
                    ) : !modelSupported ? (
                      <span className="mt-1 block text-[11px] text-muted-foreground">
                        This CLI does not support per-agent model selection.
                      </span>
                    ) : null}
                  </label>

                  <div>
                    <div className="mb-1.5 flex items-center justify-between gap-2">
                      <span className="text-caption font-medium text-muted-foreground">
                        Skills
                      </span>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={onCreateSkill}
                      >
                        New skill
                      </Button>
                    </div>
                    <div className="mb-2 flex rounded-md border bg-background p-0.5">
                      <button
                        type="button"
                        onClick={() => setSkillMode(role.role, "inherit")}
                        disabled={!canControl || provisioning || isPending}
                        className={cn(
                          "flex-1 rounded px-2 py-1 text-caption transition-colors",
                          selected.skill_mode === "inherit"
                            ? "bg-muted font-medium text-foreground"
                            : "text-muted-foreground hover:text-foreground",
                        )}
                      >
                        Inherit
                      </button>
                      <button
                        type="button"
                        onClick={() => setSkillMode(role.role, "custom")}
                        disabled={!canControl || provisioning || isPending}
                        className={cn(
                          "flex-1 rounded px-2 py-1 text-caption transition-colors",
                          selected.skill_mode === "custom"
                            ? "bg-muted font-medium text-foreground"
                            : "text-muted-foreground hover:text-foreground",
                        )}
                      >
                        Custom
                      </button>
                    </div>
                    {selected.skill_mode === "inherit" ? (
                      <div className="rounded-md border border-dashed bg-muted/20 p-2.5 text-caption text-muted-foreground">
                        No manual assignment required. The agent inherits all
                        workspace skills plus the skills exposed by its selected
                        runtime, so it can use the appropriate capability when needed.
                      </div>
                    ) : snapshot.skills.length > 0 ? (
                      <div>
                        <div className="mb-1.5 flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
                          <span>{selected.skill_ids.length} selected</span>
                          <span className="flex gap-1">
                            <button
                              type="button"
                              className="hover:text-foreground"
                              onClick={() => setAllSkills(role.role, true)}
                              disabled={!canControl || provisioning || isPending}
                            >
                              Select all
                            </button>
                            <span>·</span>
                            <button
                              type="button"
                              className="hover:text-foreground"
                              onClick={() => setAllSkills(role.role, false)}
                              disabled={!canControl || provisioning || isPending}
                            >
                              Clear
                            </button>
                          </span>
                        </div>
                        <div className="max-h-32 space-y-1 overflow-y-auto rounded-md border bg-background p-2">
                        {[...snapshot.skills]
                          .map((skill) => {
                            const haystack = (skill.name + " " + skill.description).toLowerCase();
                            const terms = [
                              role.family,
                              role.display_name,
                              ...(role.capabilities ?? []),
                            ]
                              .flatMap((value) => value.toLowerCase().split(/[^a-z0-9]+/))
                              .filter((value) => value.length >= 3);
                            const recommended = terms.some((term) => haystack.includes(term));
                            return { skill, recommended };
                          })
                          .sort((a, b) => Number(b.recommended) - Number(a.recommended))
                          .map(({ skill, recommended }) => (
                          <label
                            key={skill.id}
                            className="flex cursor-pointer items-start gap-2 rounded px-1 py-1 text-caption hover:bg-muted/40"
                            title={skill.description}
                          >
                            <input
                              type="checkbox"
                              checked={selected.skill_ids.includes(skill.id)}
                              onChange={() => toggleSkill(role.role, skill.id)}
                              disabled={!canControl || provisioning || isPending}
                              className="mt-0.5"
                            />
                            <span>
                              <span className="font-medium">{skill.name}</span>
                              {recommended ? (
                                <Badge variant="secondary" className="ml-1 text-[10px]">
                                  Recommended
                                </Badge>
                              ) : null}
                              {skill.description ? (
                                <span className="ml-1 text-muted-foreground">
                                  — {skill.description}
                                </span>
                              ) : null}
                            </span>
                          </label>
                        ))}
                        </div>
                      </div>
                    ) : (
                      <div className="rounded-md border border-dashed p-2 text-caption text-muted-foreground">
                        No workspace skills exist yet. Create reusable skills
                        before confirming if this team needs shared procedures
                        or domain knowledge.
                      </div>
                    )}
                  </div>
                </div>
              </div>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-3">
          <p className="text-caption text-muted-foreground">
            Runtime is required. Model is optional and defaults to the CLI/runtime
            choice. Skills default to Inherit, so you only need Custom when you want
            to restrict a role to a specific workspace-skill set.
          </p>
          {canControl ? (
            <Button
              onClick={submit}
              disabled={!allConfigured || provisioning || isPending}
            >
              <Users />
              {provisioning || isPending
                ? "Creating team…"
                : "Create team & continue"}
            </Button>
          ) : (
            <Badge variant="outline">Owner/admin approval required</Badge>
          )}
        </div>
      </CardContent>
    </Card>
  );
}
function MetricCard({
  title,
  value,
  description,
  icon,
}: {
  title: string;
  value: string | number;
  description?: string;
  icon: ReactNode;
}) {
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle className="flex items-center gap-2 text-body">
          <span className="text-muted-foreground">{icon}</span>
          {title}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <div className="text-display-xs font-semibold tabular-nums">{value}</div>
        {description ? (
          <div className="mt-1 text-caption text-muted-foreground">{description}</div>
        ) : null}
      </CardContent>
    </Card>
  );
}

function TeamMemberCard({
  member,
  onOpenAgent,
}: {
  member: AutonomousTeamMember;
  onOpenAgent: () => void;
}) {
  const working = Boolean(member.current_task_id);
  return (
    <Card size="sm" className={cn(!member.active && "opacity-60")}>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <span
            className={cn(
              "size-2 rounded-full",
              working ? "bg-emerald-500" : "bg-muted-foreground/50",
            )}
          />
          <button
            type="button"
            onClick={onOpenAgent}
            className="truncate text-left hover:underline"
          >
            {member.agent_name}
          </button>
        </CardTitle>
        <CardDescription className="flex flex-wrap items-center gap-1.5">
          <Badge variant="outline">{member.family}</Badge>
          <span className="font-mono text-[11px]">{member.role}</span>
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div>
          <div className="mb-1 text-caption font-medium text-muted-foreground">
            Capabilities
          </div>
          <div className="flex flex-wrap gap-1">
            {member.capabilities.length > 0 ? (
              member.capabilities.map((capability) => (
                <Badge key={capability} variant="secondary">
                  {capability}
                </Badge>
              ))
            ) : (
              <span className="text-caption text-muted-foreground">
                No declared capabilities
              </span>
            )}
          </div>
        </div>

        {member.reason ? (
          <div>
            <div className="mb-1 text-caption font-medium text-muted-foreground">
              Why this role exists
            </div>
            <p className="text-body leading-relaxed">{member.reason}</p>
          </div>
        ) : null}

        <div className="rounded-lg border bg-muted/30 p-2.5">
          <div className="flex items-center justify-between gap-2 text-caption">
            <span className="font-medium">Current work</span>
            {member.current_task_status ? (
              <span className="inline-flex items-center gap-1 text-muted-foreground">
                <span
                  className={cn(
                    "size-1.5 rounded-full",
                    statusDotClass(member.current_task_status),
                  )}
                />
                {member.current_task_status}
              </span>
            ) : null}
          </div>
          <div className="mt-1 text-body text-muted-foreground">
            {member.current_task_title ?? "Idle"}
          </div>
        </div>
      </CardContent>
    </Card>
  );
}

function WorkflowCard({
  run,
  onOpenIssue,
}: {
  run: AutonomousWorkflowRun;
  onOpenIssue: () => void;
}) {
  return (
    <Card size="sm">
      <CardHeader>
        <CardTitle>
          <button
            type="button"
            onClick={onOpenIssue}
            className="text-left hover:underline"
          >
            {run.issue_title}
          </button>
        </CardTitle>
        <CardDescription className="flex flex-wrap gap-1.5">
          <Badge variant={run.state === "blocked" ? "destructive" : "outline"}>
            {run.state}
          </Badge>
          <Badge variant="secondary">review {run.review_cycles}</Badge>
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-2 text-caption">
        <div className="grid grid-cols-[88px_1fr] gap-2">
          <span className="text-muted-foreground">Owner</span>
          <span>{run.owner_agent_name ?? "Unassigned"}</span>
          <span className="text-muted-foreground">Reviewer</span>
          <span>{run.reviewer_agent_name ?? "Unassigned"}</span>
          <span className="text-muted-foreground">Actions</span>
          <span>
            {run.pending_actions} pending · {run.failed_actions} failed
          </span>
          <span className="text-muted-foreground">Updated</span>
          <span>{formatRelative(run.updated_at)}</span>
        </div>
      </CardContent>
    </Card>
  );
}

function DiagnosticCard({
  diagnostic,
  canControl,
  pending,
  onRepair,
  onResume,
  onReplan,
  onRetryAction,
  onRerunIssue,
}: {
  diagnostic: AutonomousDiagnostic;
  canControl: boolean;
  pending: boolean;
  onRepair: () => void;
  onResume: () => void;
  onReplan: () => void;
  onRetryAction: (actionId: string) => void;
  onRerunIssue: (issueId: string, taskId?: string) => void;
}) {
  const { t } = useT("projects");
  const variant =
    diagnostic.severity === "error"
      ? "destructive"
      : diagnostic.severity === "warning"
        ? "secondary"
        : "outline";

  const action = diagnostic.resume_action;
  const actionable =
    canControl &&
    diagnostic.can_resume &&
    ((action === "retry_action" && Boolean(diagnostic.action_id)) ||
      action === "restart_workflow" ||
      action === "resume_project" ||
      action === "replan" ||
      (action === "rerun_issue" && Boolean(diagnostic.issue_id)));

  const actionLabel =
    action === "retry_action"
      ? "Retry action"
      : action === "resume_project"
        ? "Resume project"
        : action === "replan"
          ? "Replan"
          : action === "rerun_issue"
            ? "Rerun failed task"
          : action === "restart_workflow"
            ? "Repair & continue"
            : "";

  const runAction = () => {
    switch (action) {
      case "retry_action":
        if (diagnostic.action_id) onRetryAction(diagnostic.action_id);
        break;
      case "resume_project":
        onResume();
        break;
      case "replan":
        onReplan();
        break;
      case "rerun_issue":
        if (diagnostic.issue_id) {
          onRerunIssue(diagnostic.issue_id, diagnostic.task_id);
        }
        break;
      case "restart_workflow":
        onRepair();
        break;
    }
  };

  return (
    <div className="rounded-lg border bg-surface p-3">
      <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant={variant}>{diagnostic.severity}</Badge>
            <span className="font-medium">
              {diagnostic.code === "workflow_action_failed" ? t(($) => $.project_report.workflow_action_failed) : diagnostic.title}
            </span>
            <span className="font-mono text-[11px] text-muted-foreground">
              {diagnostic.code}
            </span>
          </div>
          <p className="mt-1 text-body text-muted-foreground">
            {diagnostic.detail}
          </p>
          <div className="mt-2 flex flex-wrap gap-2 text-caption text-muted-foreground">
            {diagnostic.node_key ? (
              <span className="font-mono">node: {diagnostic.node_key}</span>
            ) : null}
            {diagnostic.issue_title ? <span>· {diagnostic.issue_title}</span> : null}
            <span>· {formatRelative(diagnostic.updated_at)}</span>
          </div>
        </div>
        {actionable && actionLabel ? (
          <Button
            variant={diagnostic.severity === "error" ? "default" : "outline"}
            size="sm"
            disabled={pending}
            onClick={runAction}
          >
            <RotateCcw className={cn(pending && "animate-spin")} />
            {actionLabel}
          </Button>
        ) : action === "resolve_escalation" ? (
          <Badge variant="outline">Resolve approval below</Badge>
        ) : null}
      </div>
    </div>
  );
}

function ActivityRow({
  item,
  onOpenIssue,
  onOpenAgent,
}: {
  item: AutonomousActivityItem;
  onOpenIssue?: () => void;
  onOpenAgent?: () => void;
}) {
  const live = isRunningActivity(item);
  return (
    <div
      className={cn(
        "relative grid grid-cols-[18px_1fr_auto] gap-3 py-3",
        live && "-mx-2 rounded-md bg-emerald-500/5 px-2",
      )}
    >
      <div className="relative flex justify-center">
        {live ? (
          <span className="relative mt-1.5 flex size-2" aria-hidden="true">
            <span className="absolute inline-flex size-full animate-ping rounded-full bg-emerald-500/75" />
            <span className="relative inline-flex size-2 rounded-full bg-emerald-500" />
          </span>
        ) : (
          <span className="mt-1.5 size-2 rounded-full bg-foreground/60" />
        )}
      </div>
      <div className="min-w-0">
        <div className="flex flex-wrap items-center gap-2">
          <div className="font-medium">{item.title}</div>
          {live ? <Badge className="bg-emerald-600 text-white hover:bg-emerald-600">Live</Badge> : null}
        </div>
        {item.detail ? (
          <div className="mt-0.5 text-caption text-muted-foreground">
            {item.detail}
          </div>
        ) : null}
        <div className="mt-1 flex flex-wrap gap-2">
          {item.issue_id && onOpenIssue ? (
            <button
              type="button"
              onClick={onOpenIssue}
              className="text-caption text-primary hover:underline"
            >
              Open issue
            </button>
          ) : null}
          {item.agent_id && onOpenAgent ? (
            <button
              type="button"
              onClick={onOpenAgent}
              className="text-caption text-primary hover:underline"
            >
              Open agent
            </button>
          ) : null}
        </div>
      </div>
      <time
        className="whitespace-nowrap text-caption text-muted-foreground"
        title={formatTime(item.created_at)}
      >
        {formatRelative(item.created_at)}
      </time>
    </div>
  );
}

function DecisionCard({ decision }: { decision: AutonomousDecision }) {
  const roles = decision.plan.roles ?? [];
  return (
    <details className="group rounded-xl border bg-surface">
      <summary className="cursor-pointer list-none px-4 py-3">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="font-medium">
              {decision.plan.summary || "Team plan evaluated"}
            </div>
            <div className="mt-1 flex flex-wrap gap-1.5 text-caption text-muted-foreground">
              <span>{decision.planner_name}</span>
              {decision.planner_model ? <span>· {decision.planner_model}</span> : null}
              <span>
                · {decision.source_type} rev {decision.source_revision}
              </span>
            </div>
          </div>
          <span className="text-caption text-muted-foreground">
            {formatTime(decision.created_at)}
          </span>
        </div>
      </summary>
      <div className="border-t px-4 py-3">
        {decision.plan.intent ? (
          <p className="mb-3 text-body text-muted-foreground">
            {decision.plan.intent}
          </p>
        ) : null}
        <div className="space-y-2">
          {roles.map((role) => (
            <div
              key={role.role}
              className="rounded-lg border bg-muted/20 p-3"
            >
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium">{role.display_name}</span>
                <Badge variant="outline">{role.family}</Badge>
                <span className="font-mono text-[11px] text-muted-foreground">
                  {role.role}
                </span>
              </div>
              {role.reason ? (
                <p className="mt-1 text-caption text-muted-foreground">
                  {role.reason}
                </p>
              ) : null}
              {role.capabilities && role.capabilities.length > 0 ? (
                <div className="mt-2 flex flex-wrap gap-1">
                  {role.capabilities.map((capability) => (
                    <Badge key={capability} variant="secondary">
                      {capability}
                    </Badge>
                  ))}
                </div>
              ) : null}
            </div>
          ))}
        </div>
      </div>
    </details>
  );
}


function BrainConfigurator({
  snapshot,
  canControl,
  isPending,
  onSave,
  showMetrics = true,
}: {
  snapshot: AutonomousProjectSnapshot;
  canControl: boolean;
  isPending: boolean;
  onSave: (config: UpdateAutonomousBrainConfig) => void;
  showMetrics?: boolean;
}) {
  const brain = snapshot.brain;
  const [enabled, setEnabled] = useState(brain?.enabled ?? true);
  const [runtimeMode, setRuntimeMode] = useState<"inherit_mika" | "custom">(
    brain?.runtime_mode ?? "inherit_mika",
  );
  const [runtimeId, setRuntimeId] = useState(brain?.runtime_id ?? "");
  const [model, setModel] = useState(brain?.model ?? "");
  const [learningMode, setLearningMode] = useState<
    "deterministic" | "assisted" | "adaptive"
  >(brain?.learning_mode ?? "adaptive");

  useEffect(() => {
    setEnabled(brain?.enabled ?? true);
    setRuntimeMode(brain?.runtime_mode ?? "inherit_mika");
    setRuntimeId(brain?.runtime_id ?? "");
    setModel(brain?.model ?? "");
    setLearningMode(brain?.learning_mode ?? "adaptive");
  }, [
    brain?.enabled,
    brain?.runtime_mode,
    brain?.runtime_id,
    brain?.model,
    brain?.learning_mode,
  ]);

  const modelQuery = useQuery(runtimeModelsOptions(runtimeMode === "custom" ? runtimeId : ""));
  const models = modelQuery.data?.models ?? [];
  const canSave =
    canControl &&
    !isPending &&
    (runtimeMode === "inherit_mika" || Boolean(runtimeId));

  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Brain className="size-4" />
            Project Brain runtime
          </CardTitle>
          <CardDescription>
            Semantic learning runs through a hidden, project-scoped control-plane
            agent. Existing memory retrieval and deterministic state remain
            available even when the selected LLM runtime is unavailable.
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <label className="flex items-center justify-between gap-4 rounded-lg border p-3">
            <div>
              <div className="font-medium">Brain enabled</div>
              <div className="text-caption text-muted-foreground">
                Disable semantic learning without deleting durable project memory.
              </div>
            </div>
            <input
              type="checkbox"
              checked={enabled}
              disabled={!canControl}
              onChange={(event) => setEnabled(event.target.checked)}
              className="size-4"
            />
          </label>

          <div className="grid gap-3 md:grid-cols-3">
            <label className="block">
              <span className="mb-1.5 block text-caption font-medium text-muted-foreground">
                Brain CLI / Runtime
              </span>
              <select
                className="h-9 w-full rounded-md border bg-background px-3 text-sm"
                value={runtimeMode === "inherit_mika" ? "inherit_mika" : runtimeId}
                disabled={!canControl}
                onChange={(event) => {
                  if (event.target.value === "inherit_mika") {
                    setRuntimeMode("inherit_mika");
                    setRuntimeId("");
                    setModel("");
                  } else {
                    setRuntimeMode("custom");
                    setRuntimeId(event.target.value);
                    setModel("");
                  }
                }}
              >
                <option value="inherit_mika">Inherit from Mika</option>
                {snapshot.runtimes
                  .filter((runtime) => runtime.status === "online")
                  .map((runtime) => (
                    <option key={runtime.id} value={runtime.id}>
                      {runtime.name} · {runtime.provider}
                    </option>
                  ))}
              </select>
            </label>

            <label className="block">
              <span className="mb-1.5 block text-caption font-medium text-muted-foreground">
                Model
              </span>
              <select
                className="h-9 w-full rounded-md border bg-background px-3 text-sm"
                value={model}
                disabled={!canControl || runtimeMode !== "custom" || !runtimeId}
                onChange={(event) => setModel(event.target.value)}
              >
                <option value="">Runtime default</option>
                {models.map((item) => (
                  <option key={item.id} value={item.id}>
                    {item.label || item.id}
                  </option>
                ))}
              </select>
            </label>

            <label className="block">
              <span className="mb-1.5 block text-caption font-medium text-muted-foreground">
                Learning mode
              </span>
              <select
                className="h-9 w-full rounded-md border bg-background px-3 text-sm"
                value={learningMode}
                disabled={!canControl}
                onChange={(event) =>
                  setLearningMode(
                    event.target.value as
                      | "deterministic"
                      | "assisted"
                      | "adaptive",
                  )
                }
              >
                <option value="deterministic">Deterministic only</option>
                <option value="assisted">Assisted</option>
                <option value="adaptive">Adaptive</option>
              </select>
            </label>
          </div>

          <div className="flex justify-end">
            <Button
              size="sm"
              disabled={!canSave}
              onClick={() =>
                onSave({
                  enabled,
                  runtime_mode: runtimeMode,
                  runtime_id: runtimeMode === "custom" ? runtimeId : undefined,
                  model: runtimeMode === "custom" ? model || undefined : undefined,
                  learning_mode: learningMode,
                })
              }
            >
              Save Brain settings
            </Button>
          </div>
        </CardContent>
      </Card>

      {showMetrics ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          <MetricCard
            title="Active memories"
            value={brain?.active_memories ?? 0}
            description="Current recall candidates"
            icon={<Brain className="size-4" />}
          />
          <MetricCard
            title="Superseded"
            value={brain?.superseded_memories ?? 0}
            description="Retained revision history"
            icon={<RotateCcw className="size-4" />}
          />
          <MetricCard
            title="Learning queue"
            value={brain?.pending_learning_jobs ?? 0}
            description="Pending or running extraction"
            icon={<Activity className="size-4" />}
          />
          <MetricCard
            title="Deferred"
            value={brain?.deferred_learning_jobs ?? 0}
            description="Needs runtime/config attention"
            icon={<AlertTriangle className="size-4" />}
          />
        </div>
      ) : null}
    </div>
  );
}

function BrainProjectData({ snapshot }: { snapshot: AutonomousProjectSnapshot }) {
  const { t } = useT("projects");
  const brain = snapshot.brain;
  const plan = snapshot.plan;
  const activity = snapshot.activity ?? [];
  const decisions = snapshot.decisions ?? [];

  return (
    <div className="space-y-5">
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <MetricCard
          title={t(($) => $.cockpit.brain_active_memories)}
          value={brain?.active_memories ?? 0}
          description={t(($) => $.cockpit.brain_active_memories_description)}
          icon={<Brain className="size-4" />}
        />
        <MetricCard
          title={t(($) => $.cockpit.brain_superseded_memories)}
          value={brain?.superseded_memories ?? 0}
          description={t(($) => $.cockpit.brain_superseded_memories_description)}
          icon={<RotateCcw className="size-4" />}
        />
        <MetricCard
          title={t(($) => $.cockpit.brain_learning_queue)}
          value={brain?.pending_learning_jobs ?? 0}
          description={t(($) => $.cockpit.brain_learning_queue_description)}
          icon={<Activity className="size-4" />}
        />
        <MetricCard
          title={t(($) => $.cockpit.brain_deferred)}
          value={brain?.deferred_learning_jobs ?? 0}
          description={t(($) => $.cockpit.brain_deferred_description)}
          icon={<AlertTriangle className="size-4" />}
        />
      </div>

      <Card>
        <CardHeader>
          <CardTitle>{t(($) => $.cockpit.brain_context_title)}</CardTitle>
          <CardDescription>{t(($) => $.cockpit.brain_context_description)}</CardDescription>
        </CardHeader>
        <CardContent>
          {plan ? (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center gap-2">
                <Badge variant="secondary">{t(($) => $.cockpit.brain_plan_revision, { revision: plan.revision })}</Badge>
                <span className="text-caption text-muted-foreground">
                  {plan.planner_name}
                  {plan.planner_model ? ` · ${plan.planner_model}` : ""}
                </span>
              </div>
              <p className="font-medium">{plan.goal}</p>
              {plan.specification.summary ? (
                <p className="text-body text-muted-foreground">{plan.specification.summary}</p>
              ) : null}
              {plan.specification.requirements?.length ? (
                <details className="rounded-lg border bg-muted/20 px-3 py-2">
                  <summary className="cursor-pointer text-sm font-medium">
                    {t(($) => $.cockpit.brain_requirements, { count: plan.specification.requirements?.length ?? 0 })}
                  </summary>
                  <ul className="mt-2 list-disc space-y-1 pl-5 text-body text-muted-foreground">
                    {plan.specification.requirements.map((requirement) => (
                      <li key={requirement}>{requirement}</li>
                    ))}
                  </ul>
                </details>
              ) : null}
            </div>
          ) : (
            <div className="py-6 text-center text-muted-foreground">
              {t(($) => $.cockpit.brain_context_empty)}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t(($) => $.cockpit.brain_decisions_title)}</CardTitle>
          <CardDescription>{t(($) => $.cockpit.brain_decisions_description)}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-2">
          {decisions.length > 0 ? (
            decisions.map((decision) => <DecisionCard key={decision.id} decision={decision} />)
          ) : (
            <div className="py-6 text-center text-muted-foreground">
              {t(($) => $.cockpit.brain_decisions_empty)}
            </div>
          )}
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>{t(($) => $.cockpit.brain_signals_title)}</CardTitle>
          <CardDescription>{t(($) => $.cockpit.brain_signals_description)}</CardDescription>
        </CardHeader>
        <CardContent>
          {activity.length > 0 ? (
            <div className="divide-y">{activity.map((item) => <ActivityRow key={item.id} item={item} />)}</div>
          ) : (
            <div className="py-6 text-center text-muted-foreground">
              {t(($) => $.cockpit.brain_signals_empty)}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

export function ProjectBrainSettings({
  projectId,
  canControl = false,
}: {
  projectId: string;
  canControl?: boolean;
}) {
  const wsId = useWorkspaceId();
  const { t } = useT("projects");
  const { data, isLoading, isError, refetch } = useQuery(
    autonomousProjectOptions(wsId, projectId),
  );
  const updateBrain = useUpdateAutonomousBrain();

  if (isLoading) {
    return <div className="space-y-4 p-5"><Skeleton className="h-8 w-56" /><Skeleton className="h-72 w-full" /></div>;
  }

  if (isError || !data) {
    return <div className="p-5"><Card><CardHeader><CardTitle>{t(($) => $.cockpit.settings_title)}</CardTitle><CardDescription>{t(($) => $.cockpit.settings_description)}</CardDescription></CardHeader><CardContent><Button onClick={() => void refetch()}>Retry</Button></CardContent></Card></div>;
  }

  return (
    <div className="h-full overflow-y-auto p-4 md:p-6">
      <div className="mx-auto max-w-4xl space-y-5">
        <div>
          <h2 className="text-title-lg font-semibold">{t(($) => $.cockpit.brain_title)}</h2>
          <p className="mt-1 text-body text-muted-foreground">{t(($) => $.cockpit.brain_description)}</p>
        </div>
        <BrainProjectData snapshot={data} />
        <details className="rounded-xl border bg-card">
          <summary className="cursor-pointer list-none px-5 py-4">
            <div>
              <div className="font-medium">{t(($) => $.cockpit.brain_settings_title)}</div>
              <p className="mt-1 text-caption text-muted-foreground">{t(($) => $.cockpit.brain_settings_description)}</p>
            </div>
          </summary>
          <div className="border-t p-4">
            <BrainConfigurator
              snapshot={data}
              canControl={canControl}
              isPending={updateBrain.isPending}
              showMetrics={false}
              onSave={(config) =>
                updateBrain.mutate(
                  { projectId, config },
                  {
                    onSuccess: () => toast.success("Project Brain settings updated"),
                    onError: () => toast.error("Could not update Project Brain settings"),
                  },
                )
              }
            />
          </div>
        </details>
      </div>
    </div>
  );
}

export function AutonomousControlCenter({
  projectId,
  canControl = false,
}: {
  projectId: string;
  canControl?: boolean;
}) {
  const wsId = useWorkspaceId();
  const wsPaths = useWorkspacePaths();
  const router = useNavigation();
  const { t } = useT("projects");
  const { data, isLoading, isError, refetch, isFetching } = useQuery(
    autonomousProjectOptions(wsId, projectId),
  );
  const docSyncInbox = useQuery({
    ...autonomousProjectDocSyncInboxOptions(wsId, projectId),
    enabled: Boolean(data),
  });
  const pause = usePauseAutonomousProject();
  const resume = useResumeAutonomousProject();
  const replan = useReplanAutonomousProject();
  const restartWorkflow = useRestartAutonomousWorkflow();
  const confirmTeam = useConfirmAutonomousTeam();
  const retryAction = useRetryAutonomousAction();
  const rerunIssue = useRerunAutonomousIssue();
  const resolveEscalation = useResolveAutonomousEscalation();
  const approvePlan = useApproveAutonomousProjectPlan();
  const updatePlanDraft = useUpdateAutonomousPlanDraft();
  const decideDeliverable = useDecideAutonomousDeliverable();
  const updateTeamDraft = useUpdateAutonomousTeamDraft();
  const advanceScoping = useAdvanceAutonomousScoping();
  const approveScopingDraft = useApproveAutonomousProjectScoping();
  const reviewDocSyncInbox = useReviewAutonomousProjectDocSyncInbox();
  const approveSpecification = useApproveAutonomousProjectSpecification();
  const rejectSpecification = useRejectAutonomousProjectSpecification();
  const updateBrain = useUpdateAutonomousBrain();
  const leaderChat = useQuery({
    ...projectLeaderChatOptions(wsId, projectId),
    enabled: Boolean(data?.enabled),
  });
  const leaderChanges = useQuery({
    ...projectLeaderChangesOptions(wsId, projectId),
    enabled: Boolean(data?.enabled),
  });
  const approveLeaderChange = useApproveProjectLeaderChange();
  const rejectLeaderChange = useRejectProjectLeaderChange();
  const [leaderRevisionPendingTaskId, setLeaderRevisionPendingTaskId] = useState<string | null>(null);
  const [isLeaderRevisionSending, setIsLeaderRevisionSending] = useState(false);
  const leaderMessages = useQuery({
    ...chatMessagesOptions(leaderChat.data?.session.id ?? ""),
    enabled: Boolean(data?.scoping && leaderChat.data?.session.id),
    refetchInterval:
      advanceScoping.isPending ||
      isLeaderRevisionSending ||
      Boolean(leaderRevisionPendingTaskId) ||
      data?.scoping?.status === "processing" ||
      Boolean(data?.scoping?.pending_task_id)
        ? 1500
        : false,
  });
  useEffect(() => {
    if (
      leaderRevisionPendingTaskId &&
      leaderMessages.data?.some((message) => message.role === "assistant" && message.task_id === leaderRevisionPendingTaskId)
    ) setLeaderRevisionPendingTaskId(null);
  }, [leaderMessages.data, leaderRevisionPendingTaskId]);
  const [createSkillOpen, setCreateSkillOpen] = useState(false);

  const replanPending = data ? isReplanPending(data) : false;

  const groupedRuns = useMemo(() => {
    const groups: Record<
      "development" | "review" | "done" | "blocked",
      AutonomousWorkflowRun[]
    > = {
      development: [],
      review: [],
      done: [],
      blocked: [],
    };
    for (const run of data?.workflows ?? []) {
      switch (run.state) {
        case "in_review":
          groups.review.push(run);
          break;
        case "done":
          groups.done.push(run);
          break;
        case "blocked":
          groups.blocked.push(run);
          break;
        default:
          groups.development.push(run);
      }
    }
    return groups;
  }, [data?.workflows]);

  if (isLoading) {
    return (
      <div className="h-full overflow-y-auto p-5">
        <div className="mx-auto max-w-6xl space-y-4">
          <Skeleton className="h-9 w-72" />
          <div className="grid gap-3 md:grid-cols-4">
            {Array.from({ length: 4 }).map((_, index) => (
              <Skeleton key={index} className="h-28" />
            ))}
          </div>
          <Skeleton className="h-80 w-full" />
        </div>
      </div>
    );
  }

  if (isError || !data) {
    return (
      <div className="flex h-full items-center justify-center p-8">
        <Card className="max-w-lg">
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <AlertTriangle />
              Control Center unavailable
            </CardTitle>
            <CardDescription>
              The autonomous project snapshot could not be loaded. Confirm the
              latest database migrations and backend are running.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <Button onClick={() => void refetch()}>Retry</Button>
          </CardContent>
        </Card>
      </div>
    );
  }

  const controlMutationPending =
    pause.isPending ||
    resume.isPending ||
    replan.isPending ||
    restartWorkflow.isPending ||
    confirmTeam.isPending ||
    updateBrain.isPending;
  const latestActivity = data.activity[0];
  const latestIssueID = latestActivity?.issue_id;
  const latestAgentID = latestActivity?.agent_id;

  const handlePauseResume = () => {
    const mutation = data.control.paused ? resume : pause;
    mutation.mutate(projectId, {
      onSuccess: () =>
        toast.success(
          data.control.paused
            ? "Autonomous project resumed"
            : "Autonomous project paused",
        ),
      onError: (error) =>
        toast.error(
          autonomousControlErrorMessage(error, "Could not update autonomous project state"),
        ),
    });
  };

  const handleReplan = () => {
    replan.mutate(projectId, {
      onSuccess: () => toast.success("Runtime team replan requested"),
      onError: (error) =>
        toast.error(clientErrorMessage(error) ?? "Could not request team replan"),
    });
  };

  const handleApprovePlan = (digest?: string) => {
    const plan = data.plan;
    const planDigest = digest ?? plan?.plan_digest;
    if (!planDigest || plan?.status !== "awaiting_approval") return;
    approvePlan.mutate(
      { projectId, planDigest },
      {
        onSuccess: () =>
          toast.success(t(($) => $.plan_approval.approve_success)),
        onError: () =>
          toast.error(t(($) => $.plan_approval.approve_error)),
      },
    );
  };

  const handleSavePlanDraft = async (
    plan: NonNullable<AutonomousProjectSnapshot["plan"]>,
  ) => {
    try {
      const result = await updatePlanDraft.mutateAsync({ projectId, plan });
      toast.success(t(($) => $.plan_approval.save_success));
      return { ...plan, plan_digest: result.plan_digest, revision: result.revision || plan.revision + 1 };
    } catch {
      toast.error(t(($) => $.plan_approval.save_error));
      return null;
    }
  };


  const handleDeliverableDecision = async (
    nodeId: string,
    decision: "approve" | "reject",
    digest: string,
    rationale?: string,
  ) => {
    try {
      await decideDeliverable.mutateAsync({ projectId, nodeId, decision, evidenceDigest: digest, rationale });
      toast.success(decision === "approve" ? t(($) => $.deliverable_review.approve_success) : t(($) => $.deliverable_review.reject_success));
      return true;
    } catch {
      toast.error(t(($) => $.deliverable_review.decision_error));
      return false;
    }
  };

  const handleSaveTeamDraft = async (plan: NonNullable<AutonomousProjectSnapshot["draft"]>["plan"]) => {
    try {
      const result = await updateTeamDraft.mutateAsync({ projectId, plan });
      toast.success(t(($) => $.team_composer.save_success));
      return result.selection_digest;
    } catch {
      toast.error(t(($) => $.team_composer.save_error));
      return null;
    }
  };

  const handleApproveSpecification = () => {
    const specification = data.specification;
    if (
      !specification?.is_proposal ||
      !specification.change_request_id ||
      !specification.digest ||
      specification.status !== "awaiting_approval"
    ) return;
    approveSpecification.mutate(
      {
        projectId,
        changeRequestId: specification.change_request_id,
        specificationDigest: specification.digest,
      },
      {
        onSuccess: () => toast.success(t(($) => $.specification_approval.approve_success)),
        onError: () => toast.error(t(($) => $.specification_approval.approve_error)),
      },
    );
  };

  const handleScopingTurn = async (message: string) => {
    try {
      if (!data?.scoping) return null;
      if (data.plan?.status === "approved") {
        const sessionId = leaderChat.data?.session.id;
        if (!sessionId) return null;
        setIsLeaderRevisionSending(true);
        try {
          const response = await api.sendChatMessage(sessionId, message);
          setLeaderRevisionPendingTaskId(response.task_id);
          void leaderMessages.refetch();
          return {
            ...data.scoping,
            status: "processing" as const,
            pending_task_id: response.task_id,
            task_id: response.task_id,
          };
        } finally {
          setIsLeaderRevisionSending(false);
        }
      }
      return await advanceScoping.mutateAsync({ projectId, message });
    } catch {
      return null;
    }
  };

  const handleApproveScopingDraft = async () => {
    const specification = data?.scoping?.specification;
    if (!specification || data?.specification) return false;
    try {
      await approveScopingDraft.mutateAsync({ projectId, specification });
      toast.success(t(($) => $.specification_approval.approve_success));
      return true;
    } catch {
      toast.error(t(($) => $.specification_approval.approve_error));
      return false;
    }
  };

  const handleRejectSpecification = async (reason: string): Promise<boolean> => {
    const specification = data.specification;
    if (
      !specification?.is_proposal ||
      !specification.change_request_id ||
      !specification.digest ||
      specification.status !== "awaiting_approval"
    ) return false;
    try {
      await rejectSpecification.mutateAsync({
        projectId,
        changeRequestId: specification.change_request_id,
        specificationDigest: specification.digest,
        reason,
      });
      toast.success(t(($) => $.specification_approval.reject_success));
      return true;
    } catch {
      toast.error(t(($) => $.specification_approval.reject_error));
      return false;
    }
  };

  const handleRestartWorkflow = () => {
    restartWorkflow.mutate(projectId, {
      onSuccess: () =>
        toast.success("Autonomous state repaired; eligible work is continuing"),
      onError: (error) =>
        toast.error(
          autonomousControlErrorMessage(error, "Could not repair and continue autonomous work"),
        ),
    });
  };

  const handleResumeProject = () => {
    resume.mutate(projectId, {
      onSuccess: () => toast.success("Autonomous project resumed"),
      onError: (error) =>
        toast.error(
          autonomousControlErrorMessage(error, "Could not resume autonomous project"),
        ),
    });
  };

  const handleRetryDiagnosticAction = (actionId: string) => {
    retryAction.mutate(
      { projectId, actionId },
      {
        onSuccess: () => toast.success("Workflow action queued for retry"),
        onError: () => toast.error("Could not retry workflow action"),
      },
    );
  };

  const handleRerunDiagnosticIssue = (issueId: string, taskId?: string) => {
    rerunIssue.mutate(
      { projectId, issueId, taskId },
      {
        onSuccess: () =>
          toast.success("Fresh issue run queued; workflow will continue from its durable state"),
        onError: () => toast.error("Could not rerun the failed issue task"),
      },
    );
  };

  const handleConfirmTeam = (
    assignments: AutonomousRoleRuntimeAssignment[],
    selectionDigest: string,
  ) => {
    confirmTeam.mutate(
      { projectId, assignments, selectionDigest },
      {
        onSuccess: () =>
          toast.success("Team configuration accepted; agents are being created"),
        onError: () =>
          toast.error("Could not confirm autonomous team configuration"),
      },
    );
  };

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto w-full max-w-7xl p-4 md:p-6">
        <div className="mb-5 flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-title-lg font-semibold">
                Autonomous Control Center
              </h2>
              <Badge variant={healthVariant(data.health.status)}>
                {data.health.status}
              </Badge>
              {data.control.paused ? (
                <Badge variant="secondary">dispatch paused</Badge>
              ) : null}
              {replanPending ? (
                <Badge variant="outline">replanning</Badge>
              ) : null}
            </div>
            <p className="mt-1 text-body text-muted-foreground">
              Observe LLM staffing decisions, workflow state, task activity and
              intervention controls.
            </p>
          </div>

          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              size="sm"
              onClick={() => void refetch()}
              disabled={isFetching}
            >
              <RefreshCw className={cn(isFetching && "animate-spin")} />
              Refresh
            </Button>
            {canControl ? (
              <>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={handleRestartWorkflow}
                  disabled={controlMutationPending}
                  title="Repair stale plan ownership, replay durable workflow/task state, recompute readiness, and resume eligible work without creating a new plan"
                >
                  <RotateCcw className={cn(restartWorkflow.isPending && "animate-spin")} />
                  {restartWorkflow.isPending ? "Repairing…" : "Repair & continue"}
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={handleReplan}
                  disabled={
                    controlMutationPending ||
                    replanPending ||
                    !data.team
                  }
                >
                  <Brain />
                  {replanPending ? "Replanning…" : "Replan team"}
                </Button>
                <Button
                  variant={data.control.paused ? "default" : "secondary"}
                  size="sm"
                  onClick={handlePauseResume}
                  disabled={controlMutationPending}
                >
                  {data.control.paused ? <Play /> : <Pause />}
                  {data.control.paused ? "Resume" : "Pause"}
                </Button>
              </>
            ) : null}
          </div>
        </div>

        {data.draft ? (
          <>
          <AutonomousTeamComposerCard
            draft={data.draft}
            canControl={canControl}
            isPending={updateTeamDraft.isPending}
            onSave={handleSaveTeamDraft}
            labels={{
              title: t(($) => $.team_composer.title),
              edit: t(($) => $.team_composer.edit),
              cancel: t(($) => $.team_composer.cancel),
              addRole: t(($) => $.team_composer.add_role),
              removeRole: t(($) => $.team_composer.remove_role),
              role: t(($) => $.team_composer.role),
              displayName: t(($) => $.team_composer.display_name),
              family: t(($) => $.team_composer.family),
              allowedGlobs: t(($) => $.team_composer.allowed_globs),
              forbiddenGlobs: t(($) => $.team_composer.forbidden_globs),
              canExecuteShell: t(($) => $.team_composer.can_execute_shell),
              canMutateRepo: t(($) => $.team_composer.can_mutate_repo),
              canApproveQa: t(($) => $.team_composer.can_approve_qa),
              save: t(($) => $.team_composer.save),
              digest: t(($) => $.team_composer.digest),
              saveError: t(($) => $.team_composer.save_error),
            }}
          />
          <TeamDraftConfigurator
            snapshot={data}
            canControl={canControl}
            isPending={confirmTeam.isPending}
            onConfirm={handleConfirmTeam}
            onCreateSkill={() => setCreateSkillOpen(true)}
          />
          </>
        ) : null}

        {data.control.last_error ? (
          <div className="mb-4 rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-body text-destructive">
            <div className="font-medium">Latest control-plane error</div>
            <div className="mt-1 break-words text-caption">
              {data.control.last_error}
            </div>
          </div>
        ) : null}

        {(data.diagnostics?.length ?? 0) > 0 ? (
          <Card className="mb-4">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <AlertTriangle className="size-4" />
                Why work is waiting
              </CardTitle>
              <CardDescription>
                Deterministic diagnostics from the current plan, workflow, task,
                dependency, retry and escalation state. Repairable states can be
                continued directly from here.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-2">
              {data.diagnostics.map((diagnostic) => (
                <DiagnosticCard
                  key={[
                    diagnostic.code,
                    diagnostic.node_key ?? "",
                    diagnostic.issue_id ?? "",
                    diagnostic.action_id ?? "",
                    diagnostic.updated_at,
                  ].join(":")}
                  diagnostic={diagnostic}
                  canControl={canControl}
                  pending={
                    controlMutationPending ||
                    retryAction.isPending ||
                    rerunIssue.isPending ||
                    resolveEscalation.isPending
                  }
                  onRepair={handleRestartWorkflow}
                  onResume={handleResumeProject}
                  onReplan={handleReplan}
                  onRetryAction={handleRetryDiagnosticAction}
                  onRerunIssue={handleRerunDiagnosticIssue}
                />
              ))}
            </CardContent>
          </Card>
        ) : null}

        {data.partial ? (
          <div
            role="status"
            aria-live="polite"
            className="mb-4 rounded-lg border border-amber-600/30 bg-amber-600/10 p-3 text-sm text-amber-800 dark:text-amber-300"
          >
            <div className="flex items-start gap-2">
              <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
              <div>
                <p>Some project history could not be loaded. The snapshot is partial.</p>
                {data.missing_sections.length > 0 ? (
                  <p className="mt-1 text-caption">
                    Missing: {data.missing_sections.map((section) => section.replaceAll("_", " ")).join(", ")}
                  </p>
                ) : null}
              </div>
            </div>
          </div>
        ) : null}

        <Tabs defaultValue="overview" className="min-h-0">
          <TabsList variant="line" className="mb-4 max-w-full overflow-x-auto">
            <TabsTrigger value="overview">
              <CircleDot /> Overview
            </TabsTrigger>
            <TabsTrigger value="team">
              <Users /> Team
            </TabsTrigger>
            <TabsTrigger value="plan">
              <GitBranch /> Project OS
            </TabsTrigger>
            <TabsTrigger value="coverage">
              <ListChecks /> Requirement coverage
            </TabsTrigger>
            <TabsTrigger value="brain">
              <Brain /> Brain
            </TabsTrigger>
            <TabsTrigger value="workflow">
              <Workflow /> Workflow
            </TabsTrigger>
            <TabsTrigger value="activity">
              <Activity /> Activity
            </TabsTrigger>
            <TabsTrigger value="decisions">
              <Brain /> Decisions
            </TabsTrigger>
            <TabsTrigger value="leader" className="gap-1.5 font-medium">
              <Sparkles className="size-3.5 text-primary" />
              Project Manager
              {leaderChanges.data?.items.some((c) => c.state === "approval_required") && (
                <span className="size-2 rounded-full bg-amber-500 animate-pulse" />
              )}
            </TabsTrigger>
          </TabsList>

          <TabsContent value="leader" className="min-h-0 space-y-4">
            {leaderChat.isLoading ? (
              <div className="h-[640px] rounded-xl border border-border p-6 flex flex-col gap-4">
                <Skeleton className="h-10 w-64" />
                <div className="flex-1 flex gap-4">
                  <Skeleton className="flex-1 h-full" />
                  <Skeleton className="w-80 h-full hidden lg:block" />
                </div>
              </div>
            ) : leaderChat.isError || !leaderChat.data ? (
              <Card>
                <CardHeader>
                  <CardTitle className="flex items-center gap-2">
                    <Sparkles className="size-5 text-primary" />
                    Project Manager
                  </CardTitle>
                  <CardDescription>
                    Projenin müşteriye dönük yöneticisiyle konuşun. Gereksinimleri netleştirir,
                    plan ve issue değişikliklerini önerir; mutation işlemleri approval gerektirir.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  <p className="text-sm text-muted-foreground">
                    Project Manager team approval sonrasında kullanılabilir. Runtime hazır
                    değilse workflow hata vermeden bekleme durumunda kalır.
                  </p>
                </CardContent>
              </Card>
            ) : (
              <ProjectManagerHub
                projectId={projectId}
                snapshot={data}
                leaderChatData={leaderChat.data}
                leaderChangesData={leaderChanges.data}
                canControl={canControl}
                onApproveChange={(changeRequestId) =>
                  approveLeaderChange.mutate({ projectId, changeRequestId })
                }
                onRejectChange={(changeRequestId) =>
                  rejectLeaderChange.mutate({ projectId, changeRequestId })
                }
                isApproving={approveLeaderChange.isPending}
                isRejecting={rejectLeaderChange.isPending}
                onOpenRuleModal={() => {
                  toast.info(t(($) => $.hub.toast_rule_info));
                }}
              />
            )}
          </TabsContent>

          <TabsContent value="coverage" className="space-y-4">
            <RequirementCoverageTab snapshot={data} />
          </TabsContent>

          <TabsContent value="overview" className="space-y-4">
            <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
              <MetricCard
                title="Team"
                value={
                  data.team?.members.filter((member) => member.active).length ??
                  0
                }
                description={data.team?.intent || "No autonomous team yet"}
                icon={<Users className="size-4" />}
              />
              <MetricCard
                title="Active workflows"
                value={data.health.active_workflows}
                description={String(data.health.blocked) + " blocked"}
                icon={<Workflow className="size-4" />}
              />
              <MetricCard
                title="Waiting / attention"
                value={data.health.waiting}
                description={
                  String(data.health.resumable) +
                  " resumable · " +
                  String(data.health.failed_actions) +
                  " failed actions"
                }
                icon={<AlertTriangle className="size-4" />}
              />
              <MetricCard
                title="Project lead"
                value={data.team?.leader_name ?? "—"}
                description={
                  data.team ? "Autonomous team leader" : "Team is still being prepared"
                }
                icon={<Users className="size-4" />}
              />
            </div>

            {data.bootstrap || data.draft || data.team ? (
              <BootstrapProgress
                snapshot={data}
                onOpenAgent={(agentID) => router.push(wsPaths.agentDetail(agentID))}
              />
            ) : null}

            {data.bootstrap ? (
              <Card>
                <CardHeader>
                  <CardTitle className="flex items-center gap-2">
                    <Brain className="size-4" />
                    Project Bootstrap
                  </CardTitle>
                  <CardDescription>
                    Durable intake and guardrails used by Team Planning and Project OS.
                  </CardDescription>
                </CardHeader>
                <CardContent className="grid gap-3 md:grid-cols-[180px_1fr]">
                  <div className="space-y-2 text-caption">
                    <div className="flex justify-between gap-3">
                      <span className="text-muted-foreground">Mode</span>
                      <Badge variant={data.bootstrap.autonomy_mode === "autonomous" ? "default" : "outline"}>
                        {data.bootstrap.autonomy_mode}
                      </Badge>
                    </div>
                    <div className="flex justify-between gap-3">
                      <span className="text-muted-foreground">Autonomy</span>
                      <span>{data.bootstrap.autonomy_level.replace("_", " ")}</span>
                    </div>
                    <div className="flex justify-between gap-3">
                      <span className="text-muted-foreground">Status</span>
                      <span>{data.bootstrap.status}</span>
                    </div>
                    <div className="flex justify-between gap-3">
                      <span className="text-muted-foreground">Knowledge</span>
                      <span>{data.bootstrap.knowledge.length}</span>
                    </div>
                  </div>
                  <div className="rounded-lg border bg-muted/20 p-3">
                    <div className="text-caption font-medium">Brief</div>
                    <p className="mt-1 whitespace-pre-wrap text-body text-muted-foreground">
                      {data.bootstrap.brief || "No bootstrap brief supplied."}
                    </p>
                  </div>
                </CardContent>
              </Card>
            ) : null}

            <div className="grid gap-4 lg:grid-cols-[1.2fr_0.8fr]">
              <Card>
                <CardHeader>
                  <CardTitle>Current organization</CardTitle>
                  <CardDescription>
                    LLM-created roles are reused across issue revisions; missing
                    specialists are added add-only.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {data.team ? (
                    <div className="grid gap-2 sm:grid-cols-2">
                      {data.team.members
                        .filter((member) => member.active)
                        .map((member) => (
                          <button
                            key={member.role}
                            type="button"
                            onClick={() =>
                              router.push(
                                wsPaths.agentDetail(member.agent_id),
                              )
                            }
                            className="flex items-center gap-3 rounded-lg border p-3 text-left hover:bg-muted/40"
                          >
                            <span
                              className={cn(
                                "size-2 rounded-full",
                                member.current_task_id
                                  ? "bg-emerald-500"
                                  : "bg-muted-foreground/50",
                              )}
                            />
                            <span className="min-w-0">
                              <span className="block truncate font-medium">
                                {member.agent_name}
                              </span>
                              <span className="block truncate text-caption text-muted-foreground">
                                {member.family} · {member.role}
                              </span>
                            </span>
                          </button>
                        ))}
                    </div>
                  ) : (
                    <div className="rounded-lg border border-dashed p-6 text-center text-muted-foreground">
                      {data.draft
                        ? "The team plan is ready and waiting for runtime configuration above."
                        : "No Technology Team has been provisioned yet. Project creation can trigger runtime-backed staffing."}
                    </div>
                  )}
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle>Control state</CardTitle>
                  <CardDescription>
                    Durable control-plane state for this project.
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-2 text-body">
                  <div className="flex justify-between gap-3">
                    <span className="text-muted-foreground">Dispatch</span>
                    <span>{data.control.paused ? "Paused" : "Running"}</span>
                  </div>
                  <div className="flex justify-between gap-3">
                    <span className="text-muted-foreground">Plan revision</span>
                    <span>{data.team?.plan_revision ?? "—"}</span>
                  </div>
                  <div className="flex justify-between gap-3">
                    <span className="text-muted-foreground">Planner</span>
                    <span>{data.team?.planner_name ?? "—"}</span>
                  </div>
                  <div className="flex justify-between gap-3">
                    <span className="text-muted-foreground">Runtime / model</span>
                    <span className="truncate">
                      {data.team?.planner_model ?? "default / fallback"}
                    </span>
                  </div>
                  <div className="flex justify-between gap-3">
                    <span className="text-muted-foreground">
                      Replan requested
                    </span>
                    <span>{formatTime(data.control.replan_requested_at)}</span>
                  </div>
                  <div className="flex justify-between gap-3">
                    <span className="text-muted-foreground">
                      Replan completed
                    </span>
                    <span>{formatTime(data.control.replan_completed_at)}</span>
                  </div>
                </CardContent>
              </Card>
              <Card>
                <CardHeader>
                  <CardTitle>Current progress</CardTitle>
                  <CardDescription>
                    The latest durable orchestration event. This refreshes automatically.
                  </CardDescription>
                </CardHeader>
                <CardContent>
                  {latestActivity ? (
                    <ActivityRow
                      item={latestActivity}
                      onOpenIssue={
                        latestIssueID
                          ? () => router.push(wsPaths.issueDetail(latestIssueID))
                          : undefined
                      }
                      onOpenAgent={
                        latestAgentID
                          ? () => router.push(wsPaths.agentDetail(latestAgentID))
                          : undefined
                      }
                    />
                  ) : (
                    <div className="py-6 text-center text-muted-foreground">
                      Waiting for autonomous work to start.
                    </div>
                  )}
                </CardContent>
              </Card>
            </div>
          </TabsContent>

          <TabsContent value="team">
            {data.team ? (
              <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
                {data.team.members.map((member) => (
                  <TeamMemberCard
                    key={member.role}
                    member={member}
                    onOpenAgent={() =>
                      router.push(wsPaths.agentDetail(member.agent_id))
                    }
                  />
                ))}
              </div>
            ) : (
              <Card>
                <CardContent className="py-10 text-center text-muted-foreground">
                  No autonomous Technology Team exists for this project yet.
                </CardContent>
              </Card>
            )}
          </TabsContent>

          <TabsContent value="plan" className="space-y-4">
            <section
              aria-labelledby="project-lifecycle-title"
              className="space-y-4 rounded-xl border border-primary/15 bg-muted/10 p-3 md:p-4"
            >
              <h2 id="project-lifecycle-title" className="text-sm font-semibold text-foreground">
                {t(($) => $.autonomous_scoping.lifecycle_title)}
              </h2>
            {data.scoping ? (
              <AutonomousScopingWizard
                state={data.scoping}
                canControl={canControl}
                isPending={advanceScoping.isPending || isLeaderRevisionSending}
                messages={leaderMessages.data}
                messagesLoading={leaderMessages.isLoading}
                messagesError={leaderMessages.isError}
                specification={data.scoping.specification ?? data.specification?.specification}
                allowFollowUp={data.scoping.status === "approved" || data.specification?.status === "rejected" || data.plan?.status === "approved" || (data.specification?.status === "approved" && !data.plan)}
                isProposalRejected={data.specification?.status === "rejected"}
                approvedSpecification={data.specification?.status === "approved" ? data.specification.specification : null}
                canApproveDraft={Boolean(data.scoping.specification && !data.specification && data.scoping.status !== "approved")}
                isApprovingDraft={approveScopingDraft.isPending}
                onApproveDraft={handleApproveScopingDraft}
                onSubmit={handleScopingTurn}
                labels={{
                  title: t(($) => $.autonomous_scoping.title),
                  readiness: t(($) => $.autonomous_scoping.readiness),
                  missingDimensions: t(($) => $.autonomous_scoping.missing_dimensions),
                  answer: t(($) => $.autonomous_scoping.answer),
                  send: t(($) => $.autonomous_scoping.send),
                  waiting: t(($) => $.autonomous_scoping.waiting),
                  processing: t(($) => $.autonomous_scoping.processing),
                  ready: t(($) => $.autonomous_scoping.ready),
                  rejected: t(($) => $.autonomous_scoping.rejected),
                  revision: t(($) => $.autonomous_scoping.revision),
                  error: t(($) => $.autonomous_scoping.error),
                  conversation: t(($) => $.autonomous_scoping.conversation),
                  emptyConversation: t(($) => $.autonomous_scoping.empty_conversation),
                  user: t(($) => $.autonomous_scoping.user),
                  assistant: t(($) => $.autonomous_scoping.assistant),
                  conversationLoading: t(($) => $.autonomous_scoping.conversation_loading),
                  conversationError: t(($) => $.autonomous_scoping.conversation_error),
                  queued: t(($) => $.autonomous_scoping.queued),
                  retry: t(($) => $.autonomous_scoping.retry),
                  specification: t(($) => $.autonomous_scoping.specification),
                  unapproved: t(($) => $.autonomous_scoping.unapproved),
                  approved: t(($) => $.autonomous_scoping.approved),
                  approveDraft: t(($) => $.autonomous_scoping.approve_draft),
                  approvingDraft: t(($) => $.autonomous_scoping.approving_draft),
                  approvalError: t(($) => $.autonomous_scoping.approval_error),
                  specificationEmpty: t(($) => $.autonomous_scoping.specification_empty),
                  goal: t(($) => $.autonomous_scoping.goal),
                  summary: t(($) => $.autonomous_scoping.summary),
                  requirements: t(($) => $.autonomous_scoping.requirements),
                  constraints: t(($) => $.autonomous_scoping.constraints),
                  nonGoals: t(($) => $.autonomous_scoping.non_goals),
                  definitionOfDone: t(($) => $.autonomous_scoping.definition_of_done),
                }}
              />
            ) : null}
            {docSyncInbox.isError ? (
              <Card>
                <CardContent className="py-4 text-caption text-destructive" role="alert">
                  {t(($) => $.doc_sync_inbox.error)}
                </CardContent>
              </Card>
            ) : docSyncInbox.data ? (
              <AutonomousDocSyncInboxCard
                inbox={docSyncInbox.data}
                canControl={canControl}
                isPending={reviewDocSyncInbox.isPending}
                onReview={async (inboxId, review) => {
                  await reviewDocSyncInbox.mutateAsync({ projectId, inboxId, review });
                }}
                labels={{
                  title: t(($) => $.doc_sync_inbox.title),
                  pending: t(($) => $.doc_sync_inbox.pending),
                  conflict: t(($) => $.doc_sync_inbox.conflict),
                  empty: t(($) => $.doc_sync_inbox.empty),
                  digest: t(($) => $.doc_sync_inbox.digest),
                  previousDigest: t(($) => $.doc_sync_inbox.previous_digest),
                  conflictDetails: t(($) => $.doc_sync_inbox.conflict_details),
                  parseError: t(($) => $.doc_sync_inbox.parse_error),
                  rejected: t(($) => $.doc_sync_inbox.rejected),
                  staged: t(($) => $.doc_sync_inbox.staged),
                  reject: t(($) => $.doc_sync_inbox.reject),
                  stageSpecification: t(($) => $.doc_sync_inbox.stage_specification),
                  stagePlan: t(($) => $.doc_sync_inbox.stage_plan),
                  reviewTitle: t(($) => $.doc_sync_inbox.review_title),
                  reviewDescription: t(($) => $.doc_sync_inbox.review_description),
                  rationale: t(($) => $.doc_sync_inbox.rationale),
                  rationalePlaceholder: t(($) => $.doc_sync_inbox.rationale_placeholder),
                  changedFields: t(($) => $.doc_sync_inbox.changed_fields),
                  structuredDraft: t(($) => $.doc_sync_inbox.structured_draft),
                  linkedPlanDraft: t(($) => $.doc_sync_inbox.linked_plan_draft),
                  linkedPlanDescription: t(($) => $.doc_sync_inbox.linked_plan_description),
                  invalidJson: t(($) => $.doc_sync_inbox.invalid_json),
                  noBase: t(($) => $.doc_sync_inbox.no_base),
                  stagePlanConstraints: t(($) => $.doc_sync_inbox.stage_plan_constraints),
                  planNotEditable: t(($) => $.doc_sync_inbox.plan_not_editable),
                  rejectDescription: t(($) => $.doc_sync_inbox.reject_description),
                  cancel: t(($) => $.doc_sync_inbox.cancel),
                  submit: t(($) => $.doc_sync_inbox.submit),
                  reviewError: t(($) => $.doc_sync_inbox.review_error),
                  adminOnly: t(($) => $.doc_sync_inbox.admin_only),
                  awaitingApproval: t(($) => $.doc_sync_inbox.awaiting_approval),
                  approvalNextStep: t(($) => $.doc_sync_inbox.approval_next_step),
                }}
              />
            ) : null}
            {data.specification ? (
              <AutonomousSpecificationApprovalCard
                specification={data.specification}
                canControl={canControl}
                isPending={
                  approveSpecification.isPending || rejectSpecification.isPending
                }
                onApprove={handleApproveSpecification}
                onReject={handleRejectSpecification}
                labels={{
                  title: t(($) => $.specification_approval.title),
                  summary: t(($) => $.specification_approval.summary),
                  requirements: t(($) => $.specification_approval.requirements),
                  requirementsEmpty: t(($) => $.specification_approval.requirements_empty),
                  digest: t(($) => $.specification_approval.digest),
                  approve: t(($) => $.specification_approval.approve),
                  reject: t(($) => $.specification_approval.reject),
                  adminOnly: t(($) => $.specification_approval.admin_only),
                  localAdoptionRequired: t(($) => $.specification_approval.local_adoption_required),
                  awaitingApproval: t(($) => $.specification_approval.awaiting_approval),
                  approved: t(($) => $.specification_approval.approved),
                  rejected: t(($) => $.specification_approval.rejected),
                  approvalHistory: t(($) => $.specification_approval.approval_history),
                  historyEmpty: t(($) => $.specification_approval.history_empty),
                  eventApproved: t(($) => $.specification_approval.event_approved),
                  eventRejected: t(($) => $.specification_approval.event_rejected),
                  eventUnknown: t(($) => $.specification_approval.event_unknown),
                  originLocal: t(($) => $.specification_approval.origin_local),
                  originImported: t(($) => $.specification_approval.origin_imported),
                  originUnknown: t(($) => $.specification_approval.origin_unknown),
                  rejectionTitle: t(($) => $.specification_approval.rejection_title),
                  rejectionDescription: t(($) => $.specification_approval.rejection_description),
                  rejectionReason: t(($) => $.specification_approval.rejection_reason),
                  rejectionReasonPlaceholder: t(($) => $.specification_approval.rejection_reason_placeholder),
                  rejectionReasonRequired: t(($) => $.specification_approval.rejection_reason_required),
                  rejectionFailed: t(($) => $.specification_approval.rejection_failed),
                  cancel: t(($) => $.specification_approval.cancel),
                  submitRejection: t(($) => $.specification_approval.submit_rejection),
                }}
              />
            ) : null}
            {data.plan ? (
              <>
                {data.plan.plan_digest ||
                data.plan.status === "awaiting_approval" ? (
                  <AutonomousPlanApprovalCard
                    plan={data.plan}
                    specificationApproved={
                      data.specification?.status === "approved" &&
                      !data.specification.is_proposal
                    }
                    canControl={canControl}
                    isPending={approvePlan.isPending || updatePlanDraft.isPending}
                    onApprove={handleApprovePlan}
                    onSaveDraft={handleSavePlanDraft}
                    labels={{
                      title: t(($) => $.plan_approval.title),
                      pendingDescription: t(
                        ($) => $.plan_approval.pending_description,
                      ),
                      approvedDescription: t(
                        ($) => $.plan_approval.approved_description,
                      ),
                      digest: t(($) => $.plan_approval.digest),
                      digestMissing: t(($) => $.plan_approval.digest_missing),
                      adminOnly: t(($) => $.plan_approval.admin_only),
                      specificationApprovalRequired: t(
                        ($) => $.specification_approval.plan_approval_required,
                      ),
                      approve: t(($) => $.plan_approval.approve),
                      edit: t(($) => $.plan_approval.edit),
                      saveDraft: t(($) => $.plan_approval.save_draft),
                      addTask: t(($) => $.plan_approval.add_task),
                      removeTask: t(($) => $.plan_approval.remove_task),
                      moveUp: t(($) => $.plan_approval.move_up),
                      moveDown: t(($) => $.plan_approval.move_down),
                      taskTitle: t(($) => $.plan_approval.task_title),
                      taskDescription: t(($) => $.plan_approval.task_description),
                      acceptanceCriteria: t(($) => $.plan_approval.acceptance_criteria),
                      requirementIds: t(($) => $.plan_approval.requirement_ids),
                      requiredRoleFamily: t(($) => $.plan_approval.required_role_family),
                      requiredCapabilities: t(($) => $.plan_approval.required_capabilities),
                      risk: t(($) => $.plan_approval.risk),
                      maxAttempts: t(($) => $.plan_approval.max_attempts),
                      parentEpic: t(($) => $.plan_approval.parent_epic),
                      selectEpic: t(($) => $.plan_approval.select_epic),
                      noEpic: t(($) => $.plan_approval.no_epic),
                      draftValidationError: t(($) => $.plan_approval.draft_validation_error),
                      dependencies: t(($) => $.plan_approval.dependencies),
                      saveError: t(($) => $.plan_approval.save_error),
                      cancel: t(($) => $.plan_approval.cancel),
                    }}
                  />
                ) : null}

                <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
                  <MetricCard
                    title="Plan revision"
                    value={data.plan.revision}
                    description={data.plan.planner_model ?? data.plan.planner_name}
                    icon={<GitBranch className="size-4" />}
                  />
                  <MetricCard
                    title="Plan nodes"
                    value={data.plan.nodes.length}
                    description={
                      String(
                        data.plan.nodes.filter((node) => node.status === "completed")
                          .length,
                      ) + " completed"
                    }
                    icon={<Workflow className="size-4" />}
                  />
                  <MetricCard
                    title="Open escalations"
                    value={data.escalations.filter(
                      (item) =>
                        item.status === "open" || item.status === "acknowledged",
                    ).length}
                    description="Policy, budget and execution gates"
                    icon={<AlertTriangle className="size-4" />}
                  />
                  <MetricCard
                    title="Attempt budget"
                    value={
                      data.budget
                        ? String(data.budget.total_attempts) +
                          "/" +
                          String(data.budget.max_total_attempts)
                        : "—"
                    }
                    description={
                      data.budget
                        ? String(data.budget.max_parallel_nodes) +
                          " max parallel nodes"
                        : "No budget policy"
                    }
                    icon={<Gauge className="size-4" />}
                  />
                </div>

                <Card>
                  <CardHeader>
                    <CardTitle>{data.plan.goal}</CardTitle>
                    <CardDescription>
                      Durable project plan revision {data.plan.revision} ·{" "}
                      {data.plan.status}
                    </CardDescription>
                  </CardHeader>
                  <CardContent className="space-y-4">
                    <div className="rounded-lg border bg-muted/20 p-3">
                      <div className="text-caption font-medium text-muted-foreground">
                        Specification
                      </div>
                      <p className="mt-1 text-body">
                        {data.plan.specification.summary ?? "No summary"}
                      </p>
                      {(data.plan.specification.definition_of_done?.length ?? 0) >
                      0 ? (
                        <div className="mt-3">
                          <div className="text-caption font-medium text-muted-foreground">
                            Definition of Done
                          </div>
                          <ul className="mt-1 list-disc space-y-1 pl-5 text-caption">
                            {data.plan.specification.definition_of_done?.map(
                              (item) => <li key={item}>{item}</li>,
                            )}
                          </ul>
                        </div>
                      ) : null}
                    </div>

                    <div className="space-y-2">
                      {data.plan.nodes.map((node) => {
                        const incoming = data.plan?.edges.filter(
                          (edge) => edge.to === node.key,
                        );
                        const deliverableReview = data.deliverable_reviews?.[node.id];
                        return (
                          <div
                            key={node.id}
                            className="rounded-lg border bg-surface p-3"
                          >
                            <div className="flex flex-wrap items-start justify-between gap-3">
                              <div className="min-w-0">
                                <div className="flex flex-wrap items-center gap-2">
                                  <span
                                    className={cn(
                                      "size-2 rounded-full",
                                      statusDotClass(node.status),
                                    )}
                                  />
                                  <span className="font-medium">{node.title}</span>
                                  <Badge variant="outline">{node.kind}</Badge>
                                  <Badge
                                    variant={
                                      node.risk === "critical" ||
                                      node.risk === "high"
                                        ? "destructive"
                                        : "secondary"
                                    }
                                  >
                                    {node.risk}
                                  </Badge>
                                </div>
                                <div className="mt-1 font-mono text-[11px] text-muted-foreground">
                                  {node.key}
                                </div>
                              </div>
                              <div className="flex items-center gap-2">
                                <Badge variant="outline">{node.status}</Badge>
                                {node.materialized_issue_id ? (
                                  <Button
                                    variant="ghost"
                                    size="sm"
                                    onClick={() =>
                                      router.push(
                                        wsPaths.issueDetail(
                                          node.materialized_issue_id as string,
                                        ),
                                      )
                                    }
                                  >
                                    Open issue
                                  </Button>
                                ) : null}
                              </div>
                            </div>
                            {deliverableReview ? (
                              <div className="mt-3">
                                <AutonomousDeliverableReviewCard
                                  review={deliverableReview}
                                  nodeTitle={node.title}
                                  canControl={canControl}
                                  isPending={decideDeliverable.isPending}
                                  onDecision={(decision, digest, rationale) => handleDeliverableDecision(node.id, decision, digest, rationale)}
                                  labels={{
                                    title: t(($) => $.deliverable_review.title),
                                    risk: t(($) => $.deliverable_review.risk),
                                    diff: t(($) => $.deliverable_review.diff),
                                    files: t(($) => $.deliverable_review.files),
                                    lines: t(($) => $.deliverable_review.lines),
                                    digest: t(($) => $.deliverable_review.digest),
                                    approve: t(($) => $.deliverable_review.approve),
                                    reject: t(($) => $.deliverable_review.reject),
                                    rejectionDescription: t(($) => $.deliverable_review.rejection_description),
                                    reason: t(($) => $.deliverable_review.reason),
                                    reasonPlaceholder: t(($) => $.deliverable_review.reason_placeholder),
                                    reasonRequired: t(($) => $.deliverable_review.reason_required),
                                    cancel: t(($) => $.deliverable_review.cancel),
                                    submitReject: t(($) => $.deliverable_review.submit_reject),
                                    evidence: t(($) => $.deliverable_review.evidence),
                                    decisionError: t(($) => $.deliverable_review.decision_error),
                                    adminOnly: t(($) => $.deliverable_review.admin_only),
                                  }}
                                />
                              </div>
                            ) : null}
                            <div className="mt-3 grid gap-2 text-caption sm:grid-cols-3">
                              <div>
                                <span className="text-muted-foreground">Role</span>
                                <div>
                                  {node.assigned_role ??
                                    node.required_role_family ??
                                    "scheduler"}
                                </div>
                              </div>
                              <div>
                                <span className="text-muted-foreground">
                                  Attempts
                                </span>
                                <div>
                                  {node.attempt}/{node.max_attempts}
                                </div>
                                {(node.issue_status || node.workflow_state) ? (
                                  <div className="mt-0.5 text-muted-foreground">
                                    issue {node.issue_status ?? "—"} · workflow{" "}
                                    {node.workflow_state ?? "—"}
                                  </div>
                                ) : null}
                              </div>
                              <div>
                                <span className="text-muted-foreground">
                                  Dependencies
                                </span>
                                <div>
                                  {incoming && incoming.length > 0
                                    ? incoming.map((edge) => edge.from).join(", ")
                                    : "none"}
                                </div>
                              </div>
                            </div>
                            {node.blocked_reason ? (
                              <div className="mt-3 rounded-md border border-destructive/20 bg-destructive/5 p-2.5 text-caption">
                                <div className="font-medium">
                                  Why blocked
                                  {node.blocked_category
                                    ? " · " + node.blocked_category
                                    : ""}
                                </div>
                                <div className="mt-0.5 text-muted-foreground">
                                  {node.blocked_reason}
                                </div>
                              </div>
                            ) : null}
                            {node.acceptance_criteria.length > 0 ? (
                              <div className="mt-3">
                                <div className="text-caption font-medium text-muted-foreground">
                                  Acceptance criteria
                                </div>
                                <ul className="mt-1 list-disc space-y-1 pl-5 text-caption">
                                  {node.acceptance_criteria.map((criterion) => (
                                    <li key={criterion}>{criterion}</li>
                                  ))}
                                </ul>
                              </div>
                            ) : null}
                          </div>
                        );
                      })}
                    </div>
                  </CardContent>
                </Card>

                {data.escalations.length > 0 ? (
                  <Card>
                    <CardHeader>
                      <CardTitle className="flex items-center gap-2">
                        <AlertTriangle className="size-4" />
                        Escalations & approvals
                      </CardTitle>
                      <CardDescription>
                        Irreversible or policy-sensitive work remains blocked
                        until the backend records an explicit resolution.
                      </CardDescription>
                    </CardHeader>
                    <CardContent className="space-y-2">
                      {data.escalations.map((item) => {
                        const open =
                          item.status === "open" ||
                          item.status === "acknowledged";
                        return (
                          <div
                            key={item.id}
                            className="rounded-lg border p-3"
                          >
                            <div className="flex flex-wrap items-start justify-between gap-3">
                              <div>
                                <div className="flex flex-wrap items-center gap-2">
                                  <span className="font-medium">{item.summary}</span>
                                  <Badge
                                    variant={
                                      item.severity === "critical" ||
                                      item.severity === "high"
                                        ? "destructive"
                                        : "outline"
                                    }
                                  >
                                    {item.severity}
                                  </Badge>
                                  <Badge variant="secondary">{item.category}</Badge>
                                </div>
                                <div className="mt-1 text-caption text-muted-foreground">
                                  {formatTime(item.opened_at)} · {item.status}
                                </div>
                              </div>
                              {canControl &&
                              open &&
                              item.category === "approval_required" ? (
                                <div className="flex gap-2">
                                  <Button
                                    variant="outline"
                                    size="sm"
                                    disabled={resolveEscalation.isPending}
                                    onClick={() =>
                                      resolveEscalation.mutate(
                                        {
                                          projectId,
                                          escalationId: item.id,
                                          decision: "rejected",
                                        },
                                        {
                                          onSuccess: () =>
                                            toast.success("Approval rejected"),
                                          onError: () =>
                                            toast.error(
                                              "Could not resolve approval",
                                            ),
                                        },
                                      )
                                    }
                                  >
                                    Reject
                                  </Button>
                                  <Button
                                    size="sm"
                                    disabled={resolveEscalation.isPending}
                                    onClick={() =>
                                      resolveEscalation.mutate(
                                        {
                                          projectId,
                                          escalationId: item.id,
                                          decision: "approved",
                                        },
                                        {
                                          onSuccess: () =>
                                            toast.success(
                                              "Approved; scheduler can continue",
                                            ),
                                          onError: () =>
                                            toast.error(
                                              "Could not resolve approval",
                                            ),
                                        },
                                      )
                                    }
                                  >
                                    <CheckCircle2 /> Approve
                                  </Button>
                                </div>
                              ) : null}
                            </div>
                          </div>
                        );
                      })}
                    </CardContent>
                  </Card>
                ) : null}

                <Card>
                  <CardHeader>
                    <CardTitle className="flex items-center gap-2">
                      <ShieldCheck className="size-4" />
                      Quality evidence
                    </CardTitle>
                    <CardDescription>
                      Backend-owned evidence generated by review, QA, security
                      and integration stages.
                    </CardDescription>
                  </CardHeader>
                  <CardContent>
                    {data.quality_gates.length > 0 ? (
                      <div className="grid gap-2 md:grid-cols-2">
                        {data.quality_gates.map((gate) => (
                          <QualityGateEvidenceCard key={gate.id} gate={gate} />
                        ))}
                      </div>
                    ) : (
                      <div className="py-6 text-center text-muted-foreground">
                        Quality evidence will appear as lifecycle gates run.
                      </div>
                    )}
                  </CardContent>
                </Card>
              </>
            ) : (
              <Card>
                <CardContent className="py-10 text-center text-muted-foreground">
                  The durable project plan has not been generated yet.
                </CardContent>
              </Card>
            )}
            </section>
          </TabsContent>

          <TabsContent value="brain" className="space-y-4">
            <BrainConfigurator
              snapshot={data}
              canControl={canControl}
              isPending={updateBrain.isPending}
              onSave={(config) =>
                updateBrain.mutate(
                  { projectId, config },
                  {
                    onSuccess: () => toast.success("Project Brain settings updated"),
                    onError: () => toast.error("Could not update Project Brain settings"),
                  },
                )
              }
            />
          </TabsContent>

          <TabsContent value="workflow" className="space-y-4">
            <div className="grid gap-3 xl:grid-cols-4">
              {[
                ["development", "Development"],
                ["review", "Review"],
                ["blocked", "Blocked"],
                ["done", "Done"],
              ].map(([key, label]) => {
                const runs =
                  groupedRuns[
                    key as "development" | "review" | "blocked" | "done"
                  ];
                return (
                  <div key={key} className="min-w-0">
                    <div className="mb-2 flex items-center justify-between">
                      <h3 className="text-body font-medium">{label}</h3>
                      <Badge variant="outline">{runs.length}</Badge>
                    </div>
                    <div className="space-y-2">
                      {runs.map((run) => (
                        <WorkflowCard
                          key={run.id}
                          run={run}
                          onOpenIssue={() =>
                            router.push(wsPaths.issueDetail(run.issue_id))
                          }
                        />
                      ))}
                      {runs.length === 0 ? (
                        <div className="rounded-lg border border-dashed p-4 text-center text-caption text-muted-foreground">
                          Empty
                        </div>
                      ) : null}
                    </div>
                  </div>
                );
              })}
            </div>

            {data.actions.some((action) => action.status === "failed") ? (
              <Card>
                <CardHeader>
                  <CardTitle className="flex items-center gap-2">
                    <AlertTriangle className="size-4 text-destructive" />
                    Failed orchestration actions
                  </CardTitle>
                  <CardDescription>
                    Retry after the underlying runtime or configuration problem
                    has been corrected.
                  </CardDescription>
                </CardHeader>
                <CardContent className="space-y-2">
                  {data.actions
                    .filter((action) => action.status === "failed")
                    .map((action) => (
                      <div
                        key={action.id}
                        className="flex flex-col gap-2 rounded-lg border p-3 sm:flex-row sm:items-center sm:justify-between"
                      >
                        <div className="min-w-0">
                          <div className="font-medium">
                            {action.action_type}
                          </div>
                          <div className="text-caption text-muted-foreground">
                            attempt {action.attempts}/{action.max_attempts} ·{" "}
                            {formatTime(action.updated_at)}
                          </div>
                          {action.last_error ? (
                            <div className="mt-1 break-words text-caption text-destructive">
                              {action.last_error}
                            </div>
                          ) : null}
                        </div>
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={
                            !canControl ||
                            retryAction.isPending ||
                            data.control.paused
                          }
                          onClick={() =>
                            retryAction.mutate(
                              { projectId, actionId: action.id },
                              {
                                onSuccess: () =>
                                  toast.success(
                                    "Workflow action queued for retry",
                                  ),
                                onError: () =>
                                  toast.error(
                                    "Could not retry workflow action",
                                  ),
                              },
                            )
                          }
                        >
                          <RotateCcw /> Retry
                        </Button>
                      </div>
                    ))}
                </CardContent>
              </Card>
            ) : null}
          </TabsContent>

          <TabsContent value="activity">
            <Card>
              <CardHeader>
                <CardTitle>Autonomous activity timeline</CardTitle>
                <CardDescription>
                  Team planning, task execution and workflow transitions in
                  reverse chronological order.
                </CardDescription>
              </CardHeader>
              <CardContent>
                {data.activity.length > 0 ? (
                  <div className="divide-y">
                    {data.activity.map((item) => (
                      <ActivityRow
                        key={item.id}
                        item={item}
                        onOpenIssue={
                          item.issue_id
                            ? () =>
                                router.push(
                                  wsPaths.issueDetail(item.issue_id as string),
                                )
                            : undefined
                        }
                        onOpenAgent={
                          item.agent_id
                            ? () =>
                                router.push(
                                  wsPaths.agentDetail(item.agent_id as string),
                                )
                            : undefined
                        }
                      />
                    ))}
                  </div>
                ) : (
                  <div className="py-10 text-center text-muted-foreground">
                    No autonomous activity recorded yet.
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>

          <TabsContent value="decisions" className="space-y-3">
            <Card>
              <CardHeader>
                <CardTitle className="flex items-center gap-2">
                  <ShieldCheck className="size-4" />
                  Team planner decision history
                </CardTitle>
                <CardDescription>
                  Each issue revision and manual replan is cached as a durable
                  TeamPlan decision.
                </CardDescription>
              </CardHeader>
              <CardContent className="space-y-2">
                {data.decisions.length > 0 ? (
                  data.decisions.map((decision) => (
                    <DecisionCard key={decision.id} decision={decision} />
                  ))
                ) : (
                  <div className="py-8 text-center text-muted-foreground">
                    No team planner decisions recorded yet.
                  </div>
                )}
              </CardContent>
            </Card>
          </TabsContent>
        </Tabs>
      </div>
      {createSkillOpen ? (
        <CreateSkillDialog
          onClose={() => setCreateSkillOpen(false)}
          onCreated={() => {
            setCreateSkillOpen(false);
            void refetch();
          }}
        />
      ) : null}
    </div>
  );
}
