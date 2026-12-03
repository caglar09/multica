import type { AutonomousRuntimeOption } from "@multica/core/types";

export function resolveInitialTeamRuntimeId(
  defaultRuntimeId: string | null,
  runtimes: AutonomousRuntimeOption[],
): string {
  if (defaultRuntimeId && runtimes.some((runtime) => runtime.id === defaultRuntimeId && runtime.status === "online")) {
    return defaultRuntimeId;
  }
  return runtimes.find((runtime) => runtime.status === "online")?.id ?? "";
}

export function isTeamRuntimeOnline(runtimeId: string, runtimes: AutonomousRuntimeOption[]): boolean {
  return runtimes.some((runtime) => runtime.id === runtimeId && runtime.status === "online");
}
