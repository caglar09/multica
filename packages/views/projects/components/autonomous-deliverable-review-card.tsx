import { useState } from "react";
import type { AutonomousProjectDeliverableReview } from "@multica/core/types";
import { Badge } from "@multica/ui/components/ui/badge";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@multica/ui/components/ui/dialog";
import { Textarea } from "@multica/ui/components/ui/textarea";

export interface AutonomousDeliverableReviewLabels {
  title: string;
  risk: string;
  diff: string;
  files: string;
  lines: string;
  digest: string;
  approve: string;
  reject: string;
  rejectionDescription: string;
  reason: string;
  reasonPlaceholder: string;
  reasonRequired: string;
  cancel: string;
  submitReject: string;
  evidence: string;
  decisionError: string;
  adminOnly: string;
}

export function AutonomousDeliverableReviewCard({
  review,
  nodeTitle,
  canControl = false,
  isPending,
  labels,
  onDecision,
}: {
  review: AutonomousProjectDeliverableReview;
  nodeTitle: string;
  canControl?: boolean;
  isPending: boolean;
  labels: AutonomousDeliverableReviewLabels;
  onDecision: (decision: "approve" | "reject", digest: string, rationale?: string) => Promise<boolean>;
}) {
  const [rejectOpen, setRejectOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [error, setError] = useState("");
  const awaitingDecision = review.status === "awaiting_human_review" && review.requires_human_review;

  const reject = async () => {
    const rationale = reason.trim();
    if (!rationale) {
      setError(labels.reasonRequired);
      return;
    }
    setError("");
    if (await onDecision("reject", review.evidence_digest, rationale)) {
      setReason("");
      setRejectOpen(false);
    } else setError(labels.decisionError);
  };

  return (
    <Card className="border-primary/30">
      <CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <CardTitle>{labels.title}: {nodeTitle}</CardTitle>
          <Badge variant="outline">{review.status}</Badge>
        </div>
      </CardHeader>
      <CardContent className="space-y-3">
        <dl className="grid gap-2 text-caption sm:grid-cols-2">
          <div><dt className="text-muted-foreground">{labels.risk}</dt><dd>{review.risk}</dd></div>
          <div><dt className="text-muted-foreground">{labels.diff}</dt><dd>{review.diff_files} {labels.files} · {review.diff_lines} {labels.lines}</dd></div>
          <div className="sm:col-span-2"><dt className="text-muted-foreground">{labels.digest}</dt><dd><code className="break-all">{review.evidence_digest}</code></dd></div>
        </dl>
        <details className="rounded-md border px-3 py-2">
          <summary className="cursor-pointer text-caption font-medium">{labels.evidence}</summary>
          <pre className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words text-caption">{JSON.stringify(review.evidence, null, 2)}</pre>
        </details>
        {canControl && awaitingDecision ? <div className="flex flex-wrap gap-2">
          <Button type="button" disabled={isPending || !review.evidence_digest} aria-busy={isPending} onClick={() => void onDecision("approve", review.evidence_digest)}>{labels.approve}</Button>
          <Dialog open={rejectOpen} onOpenChange={setRejectOpen}>
            <DialogTrigger render={<Button type="button" variant="outline" disabled={isPending || !review.evidence_digest} />}>{labels.reject}</DialogTrigger>
            <DialogContent>
              <DialogHeader>
                <DialogTitle>{labels.reject}</DialogTitle>
                <DialogDescription>{labels.rejectionDescription}</DialogDescription>
              </DialogHeader>
              <label className="grid gap-2 text-caption font-medium">
                {labels.reason}
                <Textarea value={reason} onChange={(event) => setReason(event.target.value)} aria-invalid={Boolean(error)} aria-describedby={error ? "deliverable-rejection-error" : undefined} placeholder={labels.reasonPlaceholder} />
              </label>
              {error ? <p id="deliverable-rejection-error" role="alert" className="text-caption text-destructive">{error}</p> : null}
              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => setRejectOpen(false)}>{labels.cancel}</Button>
                <Button type="button" variant="destructive" disabled={isPending} aria-busy={isPending} onClick={() => void reject()}>{labels.submitReject}</Button>
              </DialogFooter>
            </DialogContent>
          </Dialog>
        </div> : !canControl && awaitingDecision ? <p className="text-caption text-muted-foreground">{labels.adminOnly}</p> : null}
      </CardContent>
    </Card>
  );
}
