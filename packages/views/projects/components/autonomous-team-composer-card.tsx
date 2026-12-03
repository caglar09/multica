import { useEffect, useState } from "react";
import type { AutonomousTeamDraft, AutonomousTeamPlan, AutonomousTeamPlanRole } from "@multica/core/types";
import { Button } from "@multica/ui/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@multica/ui/components/ui/card";
import { Input } from "@multica/ui/components/ui/input";

export interface AutonomousTeamComposerLabels {
  title: string;
  edit: string;
  cancel: string;
  addRole: string;
  removeRole: string;
  role: string;
  displayName: string;
  family: string;
  allowedGlobs: string;
  forbiddenGlobs: string;
  canExecuteShell: string;
  canMutateRepo: string;
  canApproveQa: string;
  save: string;
  digest: string;
  saveError: string;
}

function isProtectedRole(role: AutonomousTeamPlanRole, plan: AutonomousTeamPlan): boolean {
  return role.required === true || role.role === plan.implementation_role || /^(qa|review|quality_assurance|reviewer)$/i.test(role.role);
}

export function AutonomousTeamComposerCard({
  draft,
  canControl,
  isPending,
  labels,
  onSave,
}: {
  draft: AutonomousTeamDraft;
  canControl: boolean;
  isPending: boolean;
  labels: AutonomousTeamComposerLabels;
  onSave: (plan: AutonomousTeamPlan) => Promise<string | null>;
}) {
  const [plan, setPlan] = useState(draft.plan);
  const [editing, setEditing] = useState(false);
  const [digest, setDigest] = useState(draft.selection_digest ?? "");
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    setPlan(draft.plan);
    setDigest(draft.selection_digest ?? "");
    setEditing(false);
  }, [draft.updated_at, draft.selection_digest]);

  const updateRole = (index: number, update: (role: AutonomousTeamPlanRole) => AutonomousTeamPlanRole) => {
    setPlan((current) => ({ ...current, roles: (current.roles ?? []).map((role, i) => i === index ? update(role) : role) }));
  };

  const save = async () => {
    setFailed(false);
    const selectionDigest = await onSave(plan);
    if (selectionDigest) {
      setDigest(selectionDigest);
      setEditing(false);
    } else setFailed(true);
  };

  if (!canControl || draft.status !== "awaiting_configuration") return null;

  return (
    <Card className="mb-4">
      <CardHeader><CardTitle>{labels.title}</CardTitle></CardHeader>
      <CardContent className="space-y-3">
        <div className="space-y-3">
          {(plan.roles ?? []).map((role, index) => (
            <fieldset key={`${role.role}:${index}`} className="grid gap-2 rounded-md border p-3 sm:grid-cols-2">
              <legend className="px-1 text-caption font-medium">{role.display_name}</legend>
              <label className="grid gap-1 text-caption">{labels.role}<Input value={role.role} disabled={isProtectedRole(role, plan) || !editing} onChange={(event) => updateRole(index, (current) => ({ ...current, role: event.target.value }))} /></label>
              <label className="grid gap-1 text-caption">{labels.displayName}<Input value={role.display_name} disabled={!editing} onChange={(event) => updateRole(index, (current) => ({ ...current, display_name: event.target.value }))} /></label>
              <label className="grid gap-1 text-caption">{labels.family}<Input value={role.family} disabled={!editing} onChange={(event) => updateRole(index, (current) => ({ ...current, family: event.target.value }))} /></label>
              <label className="grid gap-1 text-caption">{labels.allowedGlobs}<Input value={role.authority?.allowed_write_globs.join(", ") ?? ""} disabled={!editing} onChange={(event) => updateRole(index, (current) => ({ ...current, authority: { allowed_write_globs: event.target.value.split(",").map((value) => value.trim()).filter(Boolean), forbidden_globs: current.authority?.forbidden_globs ?? [], can_execute_shell: current.authority?.can_execute_shell ?? false, can_mutate_repo: current.authority?.can_mutate_repo ?? false, can_approve_qa: current.authority?.can_approve_qa ?? false } }))} /></label>
              <label className="grid gap-1 text-caption">{labels.forbiddenGlobs}<Input value={role.authority?.forbidden_globs?.join(", ") ?? ""} disabled={!editing} onChange={(event) => updateRole(index, (current) => ({ ...current, authority: { allowed_write_globs: current.authority?.allowed_write_globs ?? [], forbidden_globs: event.target.value.split(",").map((value) => value.trim()).filter(Boolean), can_execute_shell: current.authority?.can_execute_shell ?? false, can_mutate_repo: current.authority?.can_mutate_repo ?? false, can_approve_qa: current.authority?.can_approve_qa ?? false } }))} /></label>
              <div className="flex flex-wrap gap-3 text-caption sm:col-span-2">
                {(["can_execute_shell", "can_mutate_repo", "can_approve_qa"] as const).map((permission) => {
                  const label = permission === "can_execute_shell" ? labels.canExecuteShell : permission === "can_mutate_repo" ? labels.canMutateRepo : labels.canApproveQa;
                  return <label key={permission} className="flex items-center gap-2"><input type="checkbox" checked={Boolean(role.authority?.[permission])} disabled={!editing || permission === "can_approve_qa" && role.role !== "qa_engineer"} onChange={(event) => updateRole(index, (current) => ({ ...current, authority: { allowed_write_globs: current.authority?.allowed_write_globs ?? [], forbidden_globs: current.authority?.forbidden_globs ?? [], can_execute_shell: permission === "can_execute_shell" ? event.target.checked : current.authority?.can_execute_shell ?? false, can_mutate_repo: permission === "can_mutate_repo" ? event.target.checked : current.authority?.can_mutate_repo ?? false, can_approve_qa: permission === "can_approve_qa" ? event.target.checked : current.authority?.can_approve_qa ?? false } }))} />{label}</label>;
                })}
                {editing && !isProtectedRole(role, plan) ? <Button type="button" size="sm" variant="destructive" onClick={() => setPlan((current) => ({ ...current, roles: (current.roles ?? []).filter((_, i) => i !== index) }))}>{labels.removeRole}</Button> : null}
              </div>
            </fieldset>
          ))}
        </div>
        {digest ? <p className="break-all text-caption text-muted-foreground">{labels.digest}: <code>{digest}</code></p> : null}
        {editing ? (
          <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" onClick={() => setPlan((current) => {
            const roles = current.roles ?? [];
            let suffix = roles.length + 1;
            while (roles.some((role) => role.role === `new_role_${suffix}`)) suffix += 1;
            return { ...current, roles: [...roles, { role: `new_role_${suffix}`, family: "implementation", display_name: "New role", required: false, authority: { allowed_write_globs: [], forbidden_globs: [], can_execute_shell: false, can_mutate_repo: false, can_approve_qa: false } }] };
          })}>{labels.addRole}</Button>
            <Button type="button" disabled={isPending || !plan.roles?.length} aria-busy={isPending} onClick={() => void save()}>{labels.save}</Button>
            <Button type="button" variant="ghost" disabled={isPending} onClick={() => { setPlan(draft.plan); setEditing(false); }}>{labels.cancel}</Button>
          </div>
        ) : <Button type="button" variant="outline" onClick={() => setEditing(true)}>{labels.edit}</Button>}
        {failed ? <p role="alert" className="text-caption text-destructive">{labels.saveError}</p> : null}
      </CardContent>
    </Card>
  );
}
