"use client";

import { useState } from "react";
import { Plus, Server, Layers, Rocket } from "lucide-react";
import { Button } from "@multica/ui/components/ui/button";
import { Badge } from "@multica/ui/components/ui/badge";
import type {
  DeploymentOperation,
  DeploymentTarget,
  DeploymentProviderConnection,
  DiscoveredVercelProject,
  CreateDeploymentTargetInput,
} from "@multica/core/types";
import {
  useCreateDeploymentTarget,
  useTriggerDeployment,
} from "@multica/core/deployments/mutations";
import { useT } from "../../i18n";
import { DeploymentDetailCard } from "./deployment-detail-card";
import { VercelTargetAttachDialog } from "./vercel-target-attach-dialog";
import { ProductionDeployConfirmDialog } from "./production-deploy-confirm-dialog";

export interface ProjectDeploymentsSectionProps {
  projectId: string;
  targets: DeploymentTarget[];
  operations: DeploymentOperation[];
  connections?: DeploymentProviderConnection[];
  discoveredProjects?: DiscoveredVercelProject[];
  currentCommitSha?: string;
  currentGitRef?: string;
  currentCommitMessage?: string;
  className?: string;
}

export function ProjectDeploymentsSection({
  projectId,
  targets,
  operations,
  connections = [],
  discoveredProjects = [],
  currentCommitSha = "e33005fb816e642c2907b695",
  currentGitRef = "main",
  currentCommitMessage = "feat: deployment providers core integration",
  className,
}: ProjectDeploymentsSectionProps) {
  const { t } = useT("projects");

  const [attachOpen, setAttachOpen] = useState(false);
  const [confirmTarget, setConfirmTarget] = useState<DeploymentTarget | null>(
    null,
  );

  const createTargetMutation = useCreateDeploymentTarget();
  const triggerDeployMutation = useTriggerDeployment();

  const vercelConnection =
    connections.find((c) => c.provider === "vercel") || connections[0];
  const connectionId = vercelConnection?.id || "conn_default_vercel";

  const handleTriggerDeploy = (target: DeploymentTarget) => {
    if (target.environment === "production") {
      setConfirmTarget(target);
    } else {
      triggerDeployMutation.mutate({
        target_id: target.id,
        commit_sha: currentCommitSha,
        git_ref: currentGitRef,
        commit_message: currentCommitMessage,
        environment: target.environment,
      });
    }
  };

  const handleConfirmProductionDeploy = async (approvalReference: string) => {
    if (!confirmTarget) return;
    await triggerDeployMutation.mutateAsync({
      target_id: confirmTarget.id,
      commit_sha: currentCommitSha,
      git_ref: currentGitRef,
      commit_message: currentCommitMessage,
      environment: "production",
      approval_reference: approvalReference,
    });
    setConfirmTarget(null);
  };

  const handleAttachSubmit = async (input: CreateDeploymentTargetInput) => {
    await createTargetMutation.mutateAsync({
      ...input,
      project_id: projectId,
    });
  };

  return (
    <div
      className={`flex flex-col gap-6 ${className ?? ""}`}
      data-testid="project-deployments-section"
    >
      {/* Header */}
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2">
          <Layers className="size-5 text-muted-foreground" />
          <h2 className="text-lg font-semibold tracking-tight text-foreground">
            {t(($) => $.deployments.title)}
          </h2>
        </div>
        <Button
          size="sm"
          onClick={() => setAttachOpen(true)}
          className="gap-1.5"
          data-testid="attach-target-button"
        >
          <Plus className="size-4" />
          <span>{t(($) => $.deployments.attach_vercel)}</span>
        </Button>
      </div>

      {/* Connected Targets */}
      <div className="flex flex-col gap-3">
        <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
          {t(($) => $.deployments.connected_targets)} ({targets.length})
        </h3>
        {targets.length === 0 ? (
          <div
            className="flex flex-col items-center justify-center rounded-lg border border-dashed p-8 text-center"
            data-testid="empty-targets-placeholder"
          >
            <Server className="mb-2 size-8 text-muted-foreground/60" />
            <p className="text-sm font-medium text-foreground">
              {t(($) => $.deployments.no_targets)}
            </p>
            <p className="mt-1 text-xs text-muted-foreground">
              {t(($) => $.deployments.recipe_subtitle)}
            </p>
            <Button
              variant="outline"
              size="sm"
              onClick={() => setAttachOpen(true)}
              className="mt-4 gap-1.5"
            >
              <Plus className="size-3.5" />
              <span>{t(($) => $.deployments.attach_vercel)}</span>
            </Button>
          </div>
        ) : (
          <div
            className="grid grid-cols-1 gap-3 sm:grid-cols-2"
            data-testid="targets-grid"
          >
            {targets.map((target) => {
              const isProd = target.environment === "production";
              return (
                <div
                  key={target.id}
                  className="flex flex-col justify-between rounded-lg border bg-card p-4 transition-all hover:border-border/80"
                  data-testid={`target-card-${target.id}`}
                >
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex flex-col gap-1">
                      <div className="flex items-center gap-2">
                        <span className="font-semibold text-foreground text-sm">
                          {target.name}
                        </span>
                        <Badge
                          variant={isProd ? "secondary" : "outline"}
                          className={
                            isProd
                              ? "border-red-500/30 bg-red-500/10 text-red-700 dark:text-red-300 font-semibold text-[10px]"
                              : "text-[10px]"
                          }
                        >
                          {target.environment}
                        </Badge>
                      </div>
                      <span className="text-xs text-muted-foreground font-mono">
                        {target.config?.project_name || "Vercel Project"}
                        {target.config?.framework
                          ? ` • ${target.config.framework}`
                          : ""}
                      </span>
                    </div>

                    <Button
                      size="sm"
                      variant={isProd ? "destructive" : "default"}
                      onClick={() => handleTriggerDeploy(target)}
                      className="gap-1.5 h-8 text-xs font-medium"
                      data-testid={`trigger-deploy-${target.id}`}
                    >
                      <Rocket className="size-3" />
                      <span>
                        {isProd
                          ? t(($) => $.deployments.deploy_prod)
                          : t(($) => $.deployments.deploy_preview)}
                      </span>
                    </Button>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Deployment History / Operations */}
      <div className="flex flex-col gap-3">
        <h3 className="text-xs font-semibold uppercase tracking-wider text-muted-foreground">
          {t(($) => $.deployments.recent_deployments)}
        </h3>
        {operations.length === 0 ? (
          <div
            className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground"
            data-testid="empty-operations-placeholder"
          >
            {t(($) => $.deployments.no_deployments)}
          </div>
        ) : (
          <div
            className="flex flex-col gap-3"
            data-testid="deployment-operations-list"
          >
            {operations.map((op) => {
              const matchedTarget = targets.find((t) => t.id === op.target_id);
              return (
                <DeploymentDetailCard
                  key={op.id}
                  operation={op}
                  target={matchedTarget}
                  onTriggerRedeploy={handleTriggerDeploy}
                />
              );
            })}
          </div>
        )}
      </div>

      {/* Attach Modal */}
      <VercelTargetAttachDialog
        open={attachOpen}
        onOpenChange={setAttachOpen}
        connectionId={connectionId}
        projectId={projectId}
        discoveredProjects={discoveredProjects}
        onSubmitTarget={handleAttachSubmit}
      />

      {/* Production Confirmation Modal */}
      {confirmTarget ? (
        <ProductionDeployConfirmDialog
          open={!!confirmTarget}
          onOpenChange={(open) => {
            if (!open) setConfirmTarget(null);
          }}
          targetName={confirmTarget.name}
          providerName="Vercel"
          teamSlug={confirmTarget.config?.team_slug}
          commitSha={currentCommitSha}
          gitRef={currentGitRef}
          commitMessage={currentCommitMessage}
          environment="production"
          onConfirm={handleConfirmProductionDeploy}
        />
      ) : null}
    </div>
  );
}
