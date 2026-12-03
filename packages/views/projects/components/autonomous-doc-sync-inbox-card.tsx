import type {
  AutonomousProjectDocSyncInboxItem,
  AutonomousProjectDocSyncInboxResponse,
  ReviewAutonomousProjectDocSyncDecision,
} from "@multica/core/types";
import { Badge } from "@multica/ui/components/ui/badge";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@multica/ui/components/ui/dialog";
import { Textarea } from "@multica/ui/components/ui/textarea";
import { LoaderCircle } from "lucide-react";
import { useState } from "react";

export interface AutonomousDocSyncInboxLabels {
  title: string;
  pending: string;
  conflict: string;
  empty: string;
  digest: string;
  previousDigest: string;
  conflictDetails: string;
  parseError: string;
  rejected: string;
  staged: string;
  reject: string;
  stageSpecification: string;
  stagePlan: string;
  reviewTitle: string;
  reviewDescription: string;
  rationale: string;
  rationalePlaceholder: string;
  changedFields: string;
  structuredDraft: string;
  linkedPlanDraft: string;
  linkedPlanDescription: string;
  invalidJson: string;
  noBase: string;
  stagePlanConstraints: string;
  planNotEditable: string;
  rejectDescription: string;
  cancel: string;
  submit: string;
  reviewError: string;
  adminOnly: string;
  awaitingApproval: string;
  approvalNextStep: string;
}

type ReviewMode = "reject" | "stage_specification" | "stage_plan";

function isPrd(path: string) {
  return path === "docs/PRD.md";
}

function isArchitecture(path: string) {
  return path === "docs/ARCHITECTURE.md";
}

function isTasks(path: string) {
  return path === "docs/TASKS.md";
}

function InboxSuggestion({
  item,
  inbox,
  canControl,
  isPending,
  onReview,
  labels,
}: {
  item: AutonomousProjectDocSyncInboxItem;
  inbox: AutonomousProjectDocSyncInboxResponse;
  canControl: boolean;
  isPending: boolean;
  onReview: (id: number, review: ReviewAutonomousProjectDocSyncDecision) => Promise<void>;
  labels: AutonomousDocSyncInboxLabels;
}) {
  const [mode, setMode] = useState<ReviewMode | null>(null);
  const [rationale, setRationale] = useState("");
  const [planDraft, setPlanDraft] = useState("");
  const [changedFields, setChangedFields] = useState<string[]>([]);
  const [error, setError] = useState("");
  const currentSpec = inbox.current_specification;
  const currentPlan = inbox.current_plan;
  const currentSpecReady = Boolean(currentSpec?.specification)
    && (currentSpec?.revision ?? 0) > 0
    && /^[a-f0-9]{64}$/.test(currentSpec?.digest ?? "");
  const currentPlanReady = Boolean(currentPlan
    && currentPlan.revision > 0
    && /^[a-f0-9]{64}$/.test(currentPlan.digest)
    && ["active", "awaiting_approval"].includes(currentPlan.status));
  const suggestedFields = item.suggested_changed_fields ?? [];
  const parseFailed = Boolean(item.parse_error?.trim());
  const specEditable = (isPrd(item.path) || isArchitecture(item.path))
    && currentSpecReady
    && !parseFailed
    && Boolean(item.suggested_specification)
    && suggestedFields.length > 0
    && (!currentPlan || (currentPlanReady && Boolean(item.suggested_plan)));
  const planEditable = isTasks(item.path) && currentSpecReady
    && currentPlanReady
    && !parseFailed
    && Boolean(item.suggested_plan);

  const openReview = (nextMode: ReviewMode) => {
    setMode(nextMode);
    setError("");
    setRationale("");
    setChangedFields(nextMode === "stage_specification" ? suggestedFields : []);
    setPlanDraft(nextMode === "stage_specification" && currentPlan
      ? JSON.stringify(item.suggested_plan ?? {}, null, 2)
      : "");
  };

  const submit = async () => {
    setError("");
    if (!mode) return;
    if (mode === "reject") {
      try {
        await onReview(item.id, { decision: "reject", content_digest: item.digest });
        setMode(null);
      } catch {
        setError(labels.reviewError);
      }
      return;
    }
    if (!rationale.trim()) {
      setError(labels.rationale);
      return;
    }
    try {
      if (mode === "stage_specification") {
        if (!currentSpec?.specification || !item.suggested_specification || !changedFields.length) {
          setError(labels.noBase);
          return;
        }
        const specificationReview = {
          decision: "stage_specification",
          content_digest: item.digest,
          rationale: rationale.trim(),
          base_specification_revision: currentSpec.revision,
          base_specification_digest: currentSpec.digest,
          changed_fields: changedFields,
          specification: item.suggested_specification,
        } as const;
        if (currentPlan) {
          let linkedPlan: unknown;
          try {
            linkedPlan = JSON.parse(planDraft);
          } catch {
            setError(labels.invalidJson);
            return;
          }
          if (!linkedPlan || typeof linkedPlan !== "object" || Array.isArray(linkedPlan)) {
            setError(labels.invalidJson);
            return;
          }
          await onReview(item.id, {
            ...specificationReview,
            base_plan_revision: currentPlan.revision,
            base_plan_digest: currentPlan.digest,
            plan: linkedPlan as NonNullable<typeof currentPlan.plan>,
          });
        } else {
          await onReview(item.id, specificationReview);
        }
      } else {
        if (!currentSpec?.specification || !currentPlan || !item.suggested_plan) {
          setError(labels.noBase);
          return;
        }
        await onReview(item.id, {
          decision: "stage_plan",
          content_digest: item.digest,
          rationale: rationale.trim(),
          base_specification_revision: currentSpec.revision,
          base_specification_digest: currentSpec.digest,
          base_plan_revision: currentPlan.revision,
          base_plan_digest: currentPlan.digest,
          plan: item.suggested_plan,
        });
      }
      setMode(null);
    } catch {
      setError(labels.reviewError);
    }
  };

  const awaitingReview = item.status === "awaiting_approval";
  return (
    <section className="space-y-2 rounded-lg border p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <code className="break-all text-caption">{item.path}</code>
        <Badge variant={item.status === "staged" ? "secondary" : "outline"}>
          {item.status === "staged" ? labels.staged : item.status === "rejected" ? labels.rejected : labels.pending}
        </Badge>
      </div>
      <div className="grid gap-1 text-caption text-muted-foreground">
        <span>{labels.digest}: <code className="break-all">{item.digest}</code></span>
        {item.previous_digest ? (
          <span>{labels.previousDigest}: <code className="break-all">{item.previous_digest}</code></span>
        ) : null}
        <time dateTime={item.observed_at}>{item.observed_at}</time>
      </div>
      <pre className="max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-md bg-muted/50 p-3 text-caption">{item.content}</pre>
      {item.parse_error?.trim() ? (
        <p role="status" className="text-caption text-destructive">{labels.parseError}: {item.parse_error}</p>
      ) : null}
      {item.status === "staged" ? (
        <p className="text-caption text-muted-foreground">{labels.awaitingApproval} {labels.approvalNextStep}</p>
      ) : null}
      {canControl && awaitingReview ? (
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="destructive" disabled={isPending} onClick={() => openReview("reject")}>
            {labels.reject}
          </Button>
          {specEditable ? (
            <Button type="button" variant="outline" disabled={isPending} onClick={() => openReview("stage_specification")}>
              {labels.stageSpecification}
            </Button>
          ) : null}
          {planEditable ? (
            <Button type="button" variant="outline" disabled={isPending} onClick={() => openReview("stage_plan")}>
              {labels.stagePlan}
            </Button>
          ) : null}
        </div>
      ) : null}
      {!canControl && awaitingReview ? <p className="text-caption text-muted-foreground">{labels.adminOnly}</p> : null}
      {canControl && awaitingReview && currentPlan && !currentPlanReady && (isPrd(item.path) || isArchitecture(item.path) || isTasks(item.path)) ? (
        <p className="text-caption text-muted-foreground">{labels.planNotEditable}</p>
      ) : null}

      <Dialog open={mode !== null} onOpenChange={(open) => { if (!open && !isPending) setMode(null); }}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{mode === "reject" ? labels.reject : labels.reviewTitle}</DialogTitle>
            <DialogDescription>{mode === "reject" ? labels.rejectDescription : labels.reviewDescription}</DialogDescription>
          </DialogHeader>
          {mode === "stage_specification" || mode === "stage_plan" ? (
            <div className="grid gap-3">
              <label className="grid gap-2 text-caption font-medium">
                {labels.rationale}
                <Textarea value={rationale} placeholder={labels.rationalePlaceholder} onChange={(event) => setRationale(event.target.value)} />
              </label>
              {mode === "stage_plan" || (mode === "stage_specification" && currentPlan) ? (
                <p className="text-caption text-muted-foreground">{labels.stagePlanConstraints}</p>
              ) : null}
              {mode === "stage_specification" ? (
                <fieldset className="grid gap-2">
                  <legend className="text-caption font-medium">{labels.changedFields}</legend>
                  <div className="grid gap-2 sm:grid-cols-2">
                    {suggestedFields.map((field) => (
                      <label key={field} className="flex items-start gap-2 text-caption">
                        <input
                          type="checkbox"
                          checked={changedFields.includes(field)}
                          onChange={(event) => setChangedFields((current) => event.target.checked
                            ? [...current, field]
                            : current.filter((entry) => entry !== field))}
                        />
                        <code className="break-all">{field}</code>
                      </label>
                    ))}
                  </div>
                </fieldset>
              ) : null}
              <label className="grid gap-2 text-caption font-medium">
                {labels.structuredDraft}
                <pre className="max-h-80 overflow-auto whitespace-pre-wrap break-words rounded-md bg-muted/50 p-3 font-mono text-xs">{JSON.stringify(mode === "stage_specification" ? item.suggested_specification : item.suggested_plan, null, 2)}</pre>
              </label>
              {mode === "stage_specification" && currentPlan ? (
                <section className="grid gap-2 text-caption font-medium">
                  {labels.linkedPlanDraft}
                  <span className="text-caption font-normal text-muted-foreground">{labels.linkedPlanDescription}</span>
                  <Textarea className="min-h-64 font-mono text-xs" value={planDraft} onChange={(event) => setPlanDraft(event.target.value)} />
                </section>
              ) : null}
            </div>
          ) : null}
          {error ? <p role="alert" className="text-caption text-destructive">{error}</p> : null}
          <DialogFooter>
            <Button type="button" variant="outline" disabled={isPending} onClick={() => setMode(null)}>{labels.cancel}</Button>
            <Button
              type="button"
              variant={mode === "reject" ? "destructive" : "default"}
              disabled={isPending || (mode !== null && mode !== "reject" && (
                !rationale.trim()
                || (mode === "stage_specification" && !changedFields.length)
                || (mode === "stage_specification" && Boolean(currentPlan) && !item.suggested_plan)
              ))}
              aria-busy={isPending}
              onClick={() => void submit()}
            >
              {isPending ? <LoaderCircle className="animate-spin" /> : null}
              {mode === "reject" ? labels.reject : labels.submit}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  );
}

export function AutonomousDocSyncInboxCard({
  inbox,
  canControl = false,
  isPending = false,
  onReview,
  labels,
}: {
  inbox: AutonomousProjectDocSyncInboxResponse;
  canControl?: boolean;
  isPending?: boolean;
  onReview?: (id: number, review: ReviewAutonomousProjectDocSyncDecision) => Promise<void>;
  labels: AutonomousDocSyncInboxLabels;
}) {
  const review = onReview ?? (async () => undefined);
  return (
    <Card>
      <CardHeader><CardTitle>{labels.title}</CardTitle></CardHeader>
      <CardContent className="space-y-4">
        {inbox.conflicts.map((conflict) => (
          <section key={`${conflict.daemon_id}:${conflict.path}`} className="space-y-2 rounded-lg border border-destructive/30 bg-destructive/5 p-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant="destructive">{labels.conflict}</Badge>
              <code className="break-all text-caption">{conflict.path}</code>
            </div>
            <p className="text-caption text-muted-foreground">{labels.conflictDetails}</p>
            {Object.keys(conflict.details).length ? (
              <dl className="grid gap-1 text-caption">
                {Object.entries(conflict.details).map(([key, value]) => (
                  <div key={key} className="grid gap-1 sm:grid-cols-[minmax(8rem,auto)_1fr]">
                    <dt className="font-medium">{key}</dt>
                    <dd className="break-all text-muted-foreground">{value}</dd>
                  </div>
                ))}
              </dl>
            ) : null}
          </section>
        ))}
        {inbox.items.map((item) => (
          <InboxSuggestion key={item.id} item={item} inbox={inbox} canControl={canControl} isPending={isPending} onReview={review} labels={labels} />
        ))}
        {!inbox.items.length && !inbox.conflicts.length ? <p className="text-caption text-muted-foreground">{labels.empty}</p> : null}
      </CardContent>
    </Card>
  );
}
