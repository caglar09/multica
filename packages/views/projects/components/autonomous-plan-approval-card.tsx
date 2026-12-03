import { useEffect, useState } from "react";
import type { AutonomousProjectPlanSnapshot } from "@multica/core/types";
import { Badge } from "@multica/ui/components/ui/badge";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { Textarea } from "@multica/ui/components/ui/textarea";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@multica/ui/components/ui/card";

export interface AutonomousPlanApprovalLabels {
  title: string;
  pendingDescription: string;
  approvedDescription: string;
  digest: string;
  digestMissing: string;
  adminOnly: string;
  specificationApprovalRequired: string;
  approve: string;
  edit?: string;
  saveDraft?: string;
  addTask?: string;
  removeTask?: string;
  moveUp?: string;
  moveDown?: string;
  taskTitle?: string;
  taskDescription?: string;
  acceptanceCriteria?: string;
  requirementIds?: string;
  requiredRoleFamily?: string;
  requiredCapabilities?: string;
  risk?: string;
  maxAttempts?: string;
  parentEpic?: string;
  selectEpic?: string;
  noEpic?: string;
  draftValidationError?: string;
  dependencies?: string;
  saveError?: string;
  cancel?: string;
}

export function AutonomousPlanApprovalCard({
  plan,
  specificationApproved,
  canControl,
  isPending,
  labels,
  onApprove,
  onSaveDraft,
}: {
  plan: AutonomousProjectPlanSnapshot;
  specificationApproved: boolean;
  canControl: boolean;
  isPending: boolean;
  labels: AutonomousPlanApprovalLabels;
  onApprove: (digest: string) => void;
  onSaveDraft?: (plan: AutonomousProjectPlanSnapshot) => Promise<AutonomousProjectPlanSnapshot | null>;
}) {
  const [savedPlan, setSavedPlan] = useState(plan);
  const [draft, setDraft] = useState(plan);
  const [editing, setEditing] = useState(false);
  const [saveError, setSaveError] = useState(false);
  useEffect(() => {
    setSavedPlan(plan);
    setDraft(plan);
    setEditing(false);
  }, [plan.id, plan.revision, plan.plan_digest]);
  const awaitingApproval = savedPlan.status === "awaiting_approval";
  const dirty = JSON.stringify({ nodes: draft.nodes, edges: draft.edges }) !== JSON.stringify({ nodes: savedPlan.nodes, edges: savedPlan.edges });
  const hasEpics = draft.nodes.some((node) => node.is_epic);
  const canSaveDraft = draft.nodes.every((node) => (
    typeof node.title === "string" &&
    node.title.trim().length > 0 &&
    (node.max_attempts === 0 || node.max_attempts >= 1) &&
    node.max_attempts <= 20 &&
    (node.is_epic || ["research", "product", "architecture", "design", "observe"].includes(node.kind) || (node.acceptance_criteria?.length ?? 0) > 0) &&
    (!hasEpics || node.is_epic || Boolean(node.parent_epic_key && draft.nodes.some((epic) => epic.is_epic && epic.key === node.parent_epic_key)))
  ));

  const updateNode = (nodeIndex: number, update: (node: typeof draft.nodes[number]) => typeof draft.nodes[number]) => {
    setDraft((current) => ({
      ...current,
      nodes: current.nodes.map((node, index) => index === nodeIndex ? update(node) : node),
    }));
  };

  const moveNode = (index: number, delta: number) => {
    setDraft((current) => {
      const nodes = [...current.nodes];
      const target = index + delta;
      if (target < 0 || target >= nodes.length) return current;
      const [moved] = nodes.splice(index, 1);
      if (!moved) return current;
      nodes.splice(target, 0, moved);
      return { ...current, nodes: nodes.map((node, priority) => ({ ...node, priority })) };
    });
  };

  const saveDraft = async () => {
    setSaveError(false);
    const saved = await onSaveDraft?.(draft);
    if (saved) {
      setSavedPlan(saved);
      setDraft(saved);
      setEditing(false);
    } else setSaveError(true);
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>{labels.title}</CardTitle>
        <CardDescription>
          {awaitingApproval
            ? labels.pendingDescription
            : labels.approvedDescription}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div>
          <div className="text-caption font-medium text-muted-foreground">
            {labels.digest}
          </div>
          {savedPlan.plan_digest ? (
            <code className="mt-1 block break-all rounded bg-muted/40 p-2 font-mono text-[11px] select-all">
              {savedPlan.plan_digest}
            </code>
          ) : (
            <p className="mt-1 text-caption text-destructive">
              {labels.digestMissing}
            </p>
          )}
        </div>
        {awaitingApproval ? (
          canControl ? (
            <Button
              disabled={!savedPlan.plan_digest || !specificationApproved || isPending || dirty || editing}
              onClick={() => onApprove(savedPlan.plan_digest)}
            >
              {labels.approve}
            </Button>
          ) : (
            <p className="text-caption text-muted-foreground">
              {labels.adminOnly}
            </p>
          )
        ) : (
          <Badge variant="outline">{plan.status}</Badge>
        )}
        {awaitingApproval && canControl && !specificationApproved ? (
          <p className="text-caption text-muted-foreground" role="status">
            {labels.specificationApprovalRequired}
          </p>
        ) : null}
        {awaitingApproval && canControl && onSaveDraft ? (
          <section className="space-y-3 border-t pt-3">
            {!editing ? (
              <Button type="button" variant="outline" onClick={() => setEditing(true)}>
                {labels.edit}
              </Button>
            ) : (
              <>
                <div className="space-y-3">
                  {draft.nodes.map((node, index) => (
                    <fieldset key={node.id || node.key} className="space-y-2 rounded-md border p-3">
                      <legend className="px-1 text-caption font-medium">{node.key || node.kind}</legend>
                      <label className="grid gap-1 text-caption">
                        {labels.taskTitle}
                        <Input value={node.title} onChange={(event) => updateNode(index, (current) => ({ ...current, title: event.target.value }))} />
                      </label>
                      <label className="grid gap-1 text-caption">
                        {labels.taskDescription}
                        <Textarea value={node.description ?? ""} onChange={(event) => updateNode(index, (current) => ({ ...current, description: event.target.value }))} />
                      </label>
                      <label className="grid gap-1 text-caption">
                        {labels.acceptanceCriteria}
                        <Textarea value={(node.acceptance_criteria ?? []).join("\n")} onChange={(event) => updateNode(index, (current) => ({ ...current, acceptance_criteria: event.target.value.split("\n").filter((line) => line.trim()) }))} />
                      </label>
                      <label className="grid gap-1 text-caption">
                        {labels.requirementIds}
                        <Input value={(node.requirement_ids ?? []).join(", ")} onChange={(event) => updateNode(index, (current) => ({ ...current, requirement_ids: event.target.value.split(",").map((value) => value.trim()).filter(Boolean) }))} />
                      </label>
                      <label className="grid gap-1 text-caption">
                        {labels.requiredRoleFamily}
                        <Input value={node.required_role_family ?? ""} onChange={(event) => updateNode(index, (current) => ({ ...current, required_role_family: event.target.value || null }))} />
                      </label>
                      <label className="grid gap-1 text-caption">
                        {labels.requiredCapabilities}
                        <Input value={(node.required_capabilities ?? []).join(", ")} onChange={(event) => updateNode(index, (current) => ({ ...current, required_capabilities: event.target.value.split(",").map((value) => value.trim()).filter(Boolean) }))} />
                      </label>
                      <label className="grid gap-1 text-caption">
                        {labels.risk}
                        <select className="h-9 rounded-md border bg-background px-3 text-caption" value={node.risk} onChange={(event) => updateNode(index, (current) => ({ ...current, risk: event.target.value }))}>
                          {["low", "medium", "high", "critical"].map((risk) => <option key={risk} value={risk}>{risk}</option>)}
                        </select>
                      </label>
                      <label className="grid gap-1 text-caption">
                        {labels.maxAttempts}
                        <Input type="number" min={1} max={20} value={node.max_attempts} onChange={(event) => updateNode(index, (current) => ({ ...current, max_attempts: Math.min(20, Math.max(1, Number(event.target.value) || 1)) }))} />
                      </label>
                      {!node.is_epic ? (
                        <label className="grid gap-1 text-caption">
                          {labels.parentEpic}
                          <select className="h-9 rounded-md border bg-background px-3 text-caption" value={node.parent_epic_key ?? ""} onChange={(event) => updateNode(index, (current) => ({ ...current, parent_epic_key: event.target.value || null }))}>
                            <option value="">{labels.noEpic}</option>
                            {draft.nodes.filter((candidate) => candidate.is_epic).map((epic) => <option key={epic.key} value={epic.key}>{epic.title || epic.key}</option>)}
                          </select>
                        </label>
                      ) : null}
                      <fieldset className="grid gap-2 text-caption sm:col-span-2">
                        <legend className="font-medium">{labels.dependencies}</legend>
                        <div className="flex flex-wrap gap-3">
                          {draft.nodes.filter((candidate) => !candidate.is_epic && candidate.key !== node.key).map((candidate) => {
                            const selected = draft.edges.some((edge) => edge.from === candidate.key && edge.to === node.key);
                            return (
                              <label key={candidate.key} className="flex items-center gap-2">
                                <input type="checkbox" checked={selected} onChange={(event) => setDraft((current) => ({
                                  ...current,
                                  edges: event.target.checked
                                    ? [...current.edges, { from: candidate.key, to: node.key, type: "hard" }]
                                    : current.edges.filter((edge) => !(edge.from === candidate.key && edge.to === node.key)),
                                }))} />
                                {candidate.key}
                              </label>
                            );
                          })}
                        </div>
                      </fieldset>
                      <div className="flex flex-wrap gap-2">
                        <Button type="button" size="sm" variant="outline" disabled={index === 0} aria-label={labels.moveUp} onClick={() => moveNode(index, -1)}>{labels.moveUp}</Button>
                        <Button type="button" size="sm" variant="outline" disabled={index === draft.nodes.length - 1} aria-label={labels.moveDown} onClick={() => moveNode(index, 1)}>{labels.moveDown}</Button>
                        <Button type="button" size="sm" variant="destructive" disabled={node.is_epic || draft.nodes.length <= 1} aria-label={labels.removeTask} onClick={() => setDraft((current) => ({ ...current, nodes: current.nodes.filter((_, itemIndex) => itemIndex !== index), edges: current.edges.filter((edge) => edge.from !== node.key && edge.to !== node.key) }))}>{labels.removeTask}</Button>
                      </div>
                    </fieldset>
                  ))}
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button type="button" variant="outline" onClick={() => {
                    let suffix = draft.nodes.length + 1;
                    while (draft.nodes.some((node) => node.key === `task-${draft.revision}-${suffix}`)) suffix += 1;
                    const key = `task-${draft.revision}-${suffix}`;
                    setDraft((current) => ({ ...current, nodes: [...current.nodes, {
                      id: `draft-${key}`, key, is_epic: false, parent_epic_key: current.nodes.find((node) => node.is_epic)?.key ?? null, kind: "implementation",
                      title: "", status: "draft", priority: current.nodes.length, risk: "low",
                      required_role_family: null, required_capabilities: [], description: "",
                      assigned_role: null, assigned_agent_id: null,
                      materialized_issue_id: null, attempt: 0, max_attempts: 3, blocked_category: null,
                      blocked_reason: null, issue_status: null, workflow_state: null,
                      acceptance_criteria: [], requirement_ids: [], updated_at: "",
                    }] }));
                  }}>{labels.addTask}</Button>
                  <Button type="button" disabled={!dirty || !canSaveDraft || isPending} aria-busy={isPending} onClick={() => void saveDraft()}>{labels.saveDraft}</Button>
                  <Button type="button" variant="ghost" disabled={isPending} onClick={() => { setDraft(savedPlan); setEditing(false); }}>{labels.cancel}</Button>
                </div>
                {!canSaveDraft ? <p className="text-caption text-muted-foreground" role="status">{labels.draftValidationError}</p> : null}
                {saveError ? <p className="text-caption text-destructive" role="alert">{labels.saveError}</p> : null}
              </>
            )}
          </section>
        ) : null}
      </CardContent>
    </Card>
  );
}
