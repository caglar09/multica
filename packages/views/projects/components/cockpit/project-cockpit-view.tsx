"use client";

import type {
  Project,
  AutonomousProjectSnapshot,
  ProjectLeaderChangeRequest,
  AutonomousRoleRuntimeAssignment,
  AutonomousTeamPlan,
  AutonomousProjectPlanSnapshot,
  AutonomousProjectDeliverableReview,
  AutonomousProjectScopingState,
  ChatMessage,
} from "@multica/core/types";
import { cn } from "@multica/ui/lib/utils";

import { LiveSquadWidget } from "./widgets/live-squad-widget";
import { DecisionGateWidget, hasPendingDecisions } from "./widgets/decision-gate-widget";
import { IssuesVelocityWidget } from "./widgets/issues-velocity-widget";
import {
  ActivityTimelineWidget,
  WorkflowQueueWidget,
  WorkWaitingWidget,
} from "./widgets/execution-overview-widgets";
import { ProjectBootstrapFlow } from "./project-bootstrap-flow";
import { AutonomousDeliverableReviewCard } from "../autonomous-deliverable-review-card";
import { AutonomousScopingWizard } from "../autonomous-scoping-wizard";
import { AutonomousSpecificationApprovalCard } from "../autonomous-specification-approval-card";
import { useT } from "../../../i18n";

export interface ProjectCockpitViewProps {
  project: Project;
  snapshot?: AutonomousProjectSnapshot | null;
  leaderMessages?: ChatMessage[];
  leaderMessagesLoading?: boolean;
  leaderMessagesError?: boolean;
  canControl?: boolean;
  onNavigateTab: (tab: "cockpit" | "issues" | "report") => void;
  onOpenLeaderChat: () => void;
  onRefreshProjectScope?: () => Promise<void>;
  onConfirmTeam?: (assignments: AutonomousRoleRuntimeAssignment[], selectionDigest: string) => void;
  onSaveTeamDraft?: (plan: AutonomousTeamPlan) => Promise<string | null>;
  isSavingTeamDraft?: boolean;
  onReplanTeam?: () => void;
  isConfirmingTeam?: boolean;
  onStartProjectPlanning?: (approvedProjectDescription?: string) => void;
  isStartingProjectPlanning?: boolean;
  onAdvanceScoping?: (message: string) => Promise<AutonomousProjectScopingState | null>;
  isAdvancingScoping?: boolean;
  onApproveScopingDraft?: () => Promise<boolean>;
  isApprovingScopingDraft?: boolean;
  onApproveSpecification?: () => void;
  onRejectSpecification?: (reason: string) => Promise<boolean>;
  isReviewingSpecification?: boolean;
  changeRequests?: ProjectLeaderChangeRequest[];
  onApproveChange?: (id: string) => void;
  onRejectChange?: (id: string) => void;
  onResolveEscalation?: (id: string) => void;
  isApproving?: boolean;
  isRejecting?: boolean;
  onRestartWorkflow?: () => void;
  onApprovePlan?: (digest?: string) => void;
  onSavePlanDraft?: (plan: AutonomousProjectPlanSnapshot) => Promise<AutonomousProjectPlanSnapshot | null>;
  onDeliverableDecision?: (nodeId: string, decision: "approve" | "reject", digest: string, rationale?: string) => Promise<boolean>;
  isReviewingDeliverable?: boolean;
  onResumeExecution?: () => void;
  onRetryAction?: (actionId: string) => void;
  onRerunIssue?: (issueId: string, taskId?: string) => void;
  isRepairing?: boolean;
  isApprovingPlan?: boolean;
  isRetryingAction?: boolean;
  isRerunningIssue?: boolean;
  className?: string;
}

export function ProjectCockpitView({
  project,
  snapshot,
  leaderMessages,
  leaderMessagesLoading = false,
  leaderMessagesError = false,
  canControl = false,
  onNavigateTab,
  onOpenLeaderChat,
  onRefreshProjectScope,
  onConfirmTeam,
  onSaveTeamDraft,
  isSavingTeamDraft,
  onReplanTeam,
  isConfirmingTeam,
  onStartProjectPlanning,
  isStartingProjectPlanning,
  onAdvanceScoping,
  isAdvancingScoping,
  onApproveScopingDraft,
  isApprovingScopingDraft = false,
  onApproveSpecification,
  onRejectSpecification,
  isReviewingSpecification = false,
  changeRequests = [],
  onApproveChange,
  onRejectChange,
  onResolveEscalation,
  isApproving,
  isRejecting,
  onRestartWorkflow,
  onApprovePlan,
  onSavePlanDraft,
  onDeliverableDecision,
  isReviewingDeliverable = false,
  onResumeExecution,
  onRetryAction,
  onRerunIssue,
  isRepairing,
  isApprovingPlan,
  isRetryingAction,
  isRerunningIssue,
  className,
}: ProjectCockpitViewProps) {
  const { t } = useT("projects");
  const showDecisionGate = !hasPendingDecisions(snapshot, changeRequests);
  const pendingDeliverables = (snapshot?.plan?.nodes ?? []).flatMap((node) => {
    const review = snapshot?.deliverable_reviews?.[node.id];
    return review?.requires_human_review && review.status === "awaiting_human_review" ? [{ node, review }] : [];
  });

  return (
    <div className={cn("flex-1 overflow-y-auto p-4 md:p-6 space-y-6", className)}>
      {snapshot?.enabled && (
        <ProjectBootstrapFlow
          snapshot={snapshot}
          projectDescription={project.description}
          canControl={canControl}
          onRefreshProjectScope={onRefreshProjectScope}
          isConfirmingTeam={isConfirmingTeam}
          onConfirmTeam={onConfirmTeam}
          onSaveTeamDraft={onSaveTeamDraft}
          isSavingTeamDraft={isSavingTeamDraft}
          onReplanTeam={onReplanTeam}
          onOpenLeaderChat={onOpenLeaderChat}
          onStartProjectPlanning={onStartProjectPlanning}
          isStartingProjectPlanning={isStartingProjectPlanning}
        />
      )}

      {snapshot?.enabled ? (
        <section
          aria-labelledby="project-lifecycle-title"
          className="space-y-4 rounded-xl border border-primary/15 bg-muted/10 p-3 md:p-4"
        >
          <h2 id="project-lifecycle-title" className="text-sm font-semibold text-foreground">
            {t(($) => $.autonomous_scoping.lifecycle_title)}
          </h2>
        {snapshot.scoping && onAdvanceScoping ? <AutonomousScopingWizard
          state={snapshot.scoping}
          canControl={canControl && !snapshot.control.cancelled_at}
          isPending={isAdvancingScoping ?? false}
          messages={leaderMessages}
          messagesLoading={leaderMessagesLoading}
          messagesError={leaderMessagesError}
          specification={snapshot.scoping.specification ?? snapshot.specification?.specification}
          approvedSpecification={snapshot.specification?.status === "approved" ? snapshot.specification.specification : null}
          canApproveDraft={Boolean(snapshot.scoping.specification && !snapshot.specification && snapshot.scoping.status !== "approved")}
          isApprovingDraft={isApprovingScopingDraft}
          onApproveDraft={onApproveScopingDraft}
          allowFollowUp={snapshot.scoping.status === "approved" || snapshot.specification?.status === "rejected" || snapshot.plan?.status === "approved" || (snapshot.specification?.status === "approved" && !snapshot.plan)}
          isProposalRejected={snapshot.specification?.status === "rejected"}
          onSubmit={onAdvanceScoping}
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
        /> : null}
        {snapshot.specification?.specification ? (
          <AutonomousSpecificationApprovalCard
            specification={snapshot.specification}
            canControl={canControl && !snapshot.control.cancelled_at}
            isPending={isReviewingSpecification ?? false}
            onApprove={onApproveSpecification ?? (() => undefined)}
            onReject={onRejectSpecification ?? (async () => false)}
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
        <WorkWaitingWidget
          snapshot={snapshot}
          mode="nonurgent"
          idPrefix="cockpit-work-waiting"
          canControl={canControl}
          onApprovePlan={onApprovePlan}
          onSavePlanDraft={onSavePlanDraft}
          onRestartWorkflow={onRestartWorkflow}
          onResumeExecution={onResumeExecution}
          onReplan={onReplanTeam}
          onRetryAction={onRetryAction}
          onRerunIssue={onRerunIssue}
          pending={isRepairing || isApprovingPlan || isRetryingAction || isRerunningIssue}
        />
        </section>
      ) : null}

      {pendingDeliverables.length > 0 ? (
        <section className="space-y-3" aria-label={t(($) => $.deliverable_review.title)}>
          {pendingDeliverables.map(({ node, review }) => (
            <AutonomousDeliverableReviewCard
              key={node.id}
              nodeTitle={node.title}
              review={review as AutonomousProjectDeliverableReview}
              canControl={canControl}
              isPending={isReviewingDeliverable}
              onDecision={(decision, digest, rationale) => onDeliverableDecision?.(node.id, decision, digest, rationale) ?? Promise.resolve(false)}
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
          ))}
        </section>
      ) : null}

      <div className="grid gap-4 md:grid-cols-2 lg:gap-6">
        <LiveSquadWidget
          snapshot={snapshot}
          className="min-h-[260px]"
        />

        <WorkflowQueueWidget snapshot={snapshot} className="min-h-[240px]" />

        {showDecisionGate ? (
          <DecisionGateWidget
            snapshot={snapshot}
            changeRequests={changeRequests}
            canControl={canControl}
            onApproveChange={onApproveChange}
            onRejectChange={onRejectChange}
            onResolveEscalation={onResolveEscalation}
            onOpenLeaderChat={onOpenLeaderChat}
            isApproving={isApproving}
            isRejecting={isRejecting}
            className="min-h-[180px]"
          />
        ) : null}

        <ActivityTimelineWidget snapshot={snapshot} className="min-h-[240px]" />

        <IssuesVelocityWidget
          project={project}
          onViewIssues={() => onNavigateTab("issues")}
          className="min-h-[240px] md:col-span-2"
        />
      </div>
    </div>
  );
}
