import { useEffect, useState } from "react";
import type { AutonomousProjectScopingState, ChatMessage, PortableProjectSpecification } from "@multica/core/types";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { Textarea } from "@multica/ui/components/ui/textarea";

export interface AutonomousScopingWizardLabels {
  title: string;
  readiness: string;
  missingDimensions: string;
  answer: string;
  send: string;
  waiting: string;
  processing: string;
  queued: string;
  ready: string;
  rejected: string;
  revision: string;
  error: string;
  conversation: string;
  emptyConversation: string;
  user: string;
  assistant: string;
  conversationLoading: string;
  conversationError: string;
  retry: string;
  specification: string;
  unapproved: string;
  approved: string;
  approveDraft: string;
  approvingDraft: string;
  approvalError: string;
  specificationEmpty: string;
  goal: string;
  summary: string;
  requirements: string;
  constraints: string;
  nonGoals: string;
  definitionOfDone: string;
}

export function AutonomousScopingWizard({
  state,
  canControl,
  isPending,
  messages = [],
  messagesLoading = false,
  messagesError = false,
  specification,
  approvedSpecification,
  canApproveDraft = false,
  isApprovingDraft = false,
  onApproveDraft,
  allowFollowUp = false,
  isProposalRejected = false,
  labels,
  onSubmit,
}: {
  state: AutonomousProjectScopingState;
  canControl: boolean;
  isPending: boolean;
  messages?: ChatMessage[];
  messagesLoading?: boolean;
  messagesError?: boolean;
  specification?: PortableProjectSpecification | null;
  approvedSpecification?: PortableProjectSpecification | null;
  canApproveDraft?: boolean;
  isApprovingDraft?: boolean;
  onApproveDraft?: () => Promise<boolean>;
  allowFollowUp?: boolean;
  isProposalRejected?: boolean;
  labels: AutonomousScopingWizardLabels;
  onSubmit: (message: string) => Promise<AutonomousProjectScopingState | null>;
}) {
  const [message, setMessage] = useState("");
  const [current, setCurrent] = useState(state);
  const [failed, setFailed] = useState(false);
  const [approvalFailed, setApprovalFailed] = useState(false);

  useEffect(() => setCurrent(state), [
    state.status,
    state.readiness_score,
    state.turn_count,
    state.pending_task_id,
    state.questions,
    state.specification,
  ]);

  const submit = async (answer = message) => {
    const trimmed = answer.trim();
    if (!trimmed || isPending) return;
    setFailed(false);
    const updated = await onSubmit(trimmed);
    if (updated) {
      setCurrent(updated);
      setMessage("");
    } else setFailed(true);
  };

  const processing = isPending || current.status === "processing" || Boolean(current.pending_task_id);
  const orderedMessages = [...messages].sort((a, b) => a.created_at.localeCompare(b.created_at));
  const suggestedAnswers = current.questions.flatMap((question) => question.suggested_answers);

  return (
    <Card>
      <CardHeader>
        <CardTitle>{labels.title}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap items-center gap-2 text-caption">
          <span>{labels.readiness}: {current.readiness_score}%</span>
          <span aria-live="polite" className="text-muted-foreground">
            {processing
              ? isPending ? labels.queued : labels.processing
              : allowFollowUp
                ? isProposalRejected
                  ? labels.rejected
                  : labels.revision
                : current.status === "approved"
                  ? labels.approved
                : current.status === "ready_for_approval"
                  ? labels.ready
                  : labels.waiting}
          </span>
        </div>
        {current.missing_dimensions.length ? (
          <p className="text-caption text-muted-foreground">
            {labels.missingDimensions}: {current.missing_dimensions.join(", ")}
          </p>
        ) : null}
        {current.questions.length ? (
          <ol className="list-decimal space-y-2 pl-5 text-body">
            {current.questions.map((question) => <li key={question.id || question.question}>{question.question}</li>)}
          </ol>
        ) : null}
        <div className="grid gap-4 lg:grid-cols-[minmax(0,1.4fr)_minmax(16rem,1fr)]">
          <section aria-label={labels.conversation} className="min-w-0 rounded-lg border bg-background p-3">
            <h3 className="text-sm font-medium">{labels.conversation}</h3>
            {messagesLoading ? (
              <p role="status" className="mt-3 text-caption text-muted-foreground">{labels.conversationLoading}</p>
            ) : messagesError ? (
              <p role="alert" className="mt-3 text-caption text-destructive">{labels.conversationError}</p>
            ) : orderedMessages.length ? (
              <ol role="log" aria-live="polite" className="mt-3 max-h-96 space-y-3 overflow-y-auto">
                {orderedMessages.map((item) => (
                  <li key={item.id} className="rounded-md bg-muted/40 p-3">
                    <div className="mb-1 text-caption font-medium text-muted-foreground">
                      {item.role === "user" ? labels.user : labels.assistant}
                    </div>
                    <p className="whitespace-pre-wrap break-words text-body">{item.content}</p>
                  </li>
                ))}
              </ol>
            ) : (
              <p className="mt-3 text-caption text-muted-foreground">{labels.emptyConversation}</p>
            )}
          </section>
          <SpecificationDraft
            specification={current.specification ?? specification}
            approved={current.status === "approved" || areSpecificationsEqual(current.specification ?? specification, approvedSpecification)}
            canApprove={canApproveDraft && canControl && Boolean(onApproveDraft) && current.status === "ready_for_approval"}
            isPending={isApprovingDraft}
            error={approvalFailed}
            labels={labels}
            onApprove={async () => {
              if (!onApproveDraft) return;
              setApprovalFailed(false);
              const approved = await onApproveDraft();
              if (approved) setCurrent((previous) => ({ ...previous, status: "approved" }));
              else setApprovalFailed(true);
            }}
          />
        </div>
        {canControl && (current.status !== "ready_for_approval" || allowFollowUp) ? (
          <>
            {suggestedAnswers.length ? (
              <div className="flex flex-wrap gap-2">
                {suggestedAnswers.map((answer) => (
                  <Button key={answer} type="button" size="sm" variant="outline" disabled={processing} onClick={() => setMessage(answer)}>
                    {answer}
                  </Button>
                ))}
              </div>
            ) : null}
            <form className="grid gap-2" onSubmit={(event) => { event.preventDefault(); void submit(); }}>
              <label className="grid gap-2 text-caption font-medium">
                {labels.answer}
                <Textarea value={message} onChange={(event) => setMessage(event.target.value)} disabled={processing} />
              </label>
              {isPending ? <p role="status" className="text-caption text-muted-foreground">{labels.queued}</p> : null}
              <Button type="submit" disabled={!message.trim() || processing} aria-busy={processing}>
                {failed ? labels.retry : labels.send}
              </Button>
            </form>
          </>
        ) : null}
        {failed ? <p role="alert" className="text-caption text-destructive">{labels.error}</p> : null}
      </CardContent>
    </Card>
  );
}

function SpecificationDraft({
  specification,
  approved,
  canApprove,
  isPending,
  error,
  labels,
  onApprove,
}: {
  specification?: PortableProjectSpecification | null;
  approved: boolean;
  canApprove: boolean;
  isPending: boolean;
  error: boolean;
  labels: AutonomousScopingWizardLabels;
  onApprove: () => Promise<void>;
}) {
  const draft = specification;
  return (
    <section aria-label={labels.specification} className="min-w-0 rounded-lg border bg-background p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-medium">{labels.specification}</h3>
        <span className={approved ? "text-caption text-emerald-600" : "text-caption text-amber-700"}>
          {approved ? labels.approved : labels.unapproved}
        </span>
      </div>
      {draft ? (
        <dl className="mt-3 space-y-3 text-caption">
          <SpecField label={labels.goal} value={draft.goal} />
          <SpecField label={labels.summary} value={draft.summary} />
          <SpecList label={labels.requirements} items={draft.requirements.map((item) => item.text)} />
          <SpecList label={labels.constraints} items={draft.constraints} />
          <SpecList label={labels.nonGoals} items={draft.non_goals} />
          <SpecList label={labels.definitionOfDone} items={draft.definition_of_done} />
        </dl>
      ) : (
        <p className="mt-3 text-caption text-muted-foreground">{labels.specificationEmpty}</p>
      )}
      {canApprove && draft && !approved ? (
        <div className="mt-4 space-y-2">
          <Button type="button" disabled={isPending} aria-busy={isPending} onClick={() => void onApprove()}>
            {isPending ? labels.approvingDraft : labels.approveDraft}
          </Button>
          {error ? <p role="alert" className="text-caption text-destructive">{labels.approvalError}</p> : null}
        </div>
      ) : null}
    </section>
  );
}

function areSpecificationsEqual(
  left?: PortableProjectSpecification | null,
  right?: PortableProjectSpecification | null,
): boolean {
  if (!left || !right) return false;
  const stable = (value: unknown): unknown => {
    if (Array.isArray(value)) return value.map(stable);
    if (value && typeof value === "object") {
      return Object.fromEntries(
        Object.entries(value).sort(([a], [b]) => a.localeCompare(b)).map(([key, entry]) => [key, stable(entry)]),
      );
    }
    return value;
  };
  return JSON.stringify(stable(left)) === JSON.stringify(stable(right));
}

function SpecField({ label, value }: { label: string; value: string }) {
  return value ? <div><dt className="font-medium">{label}</dt><dd className="mt-1 whitespace-pre-wrap text-muted-foreground">{value}</dd></div> : null;
}

function SpecList({ label, items }: { label: string; items: string[] }) {
  return items?.length ? <div><dt className="font-medium">{label}</dt><dd><ul className="mt-1 list-disc space-y-1 pl-4 text-muted-foreground">{items.map((item) => <li key={item}>{item}</li>)}</ul></dd></div> : null;
}
