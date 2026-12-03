// @vitest-environment node
import { describe, expect, it } from "vitest";
import type { AutonomousRuntimeOption } from "@multica/core/types";
import { isTeamRuntimeOnline, resolveInitialTeamRuntimeId } from "./autonomous-team-config";

const runtimes: AutonomousRuntimeOption[] = [
  { id: "offline-default", name: "Offline", provider: "codex", runtime_mode: "local", status: "offline" },
  { id: "online-runtime", name: "Online", provider: "codex", runtime_mode: "local", status: "online" },
];

describe("autonomous team runtime selection", () => {
  it("falls back from an offline project default to an online runtime", () => {
    expect(resolveInitialTeamRuntimeId("offline-default", runtimes)).toBe("online-runtime");
  });

  it("keeps an online default and blocks confirmation when a selected runtime goes offline", () => {
    expect(resolveInitialTeamRuntimeId("online-runtime", runtimes)).toBe("online-runtime");
    expect(isTeamRuntimeOnline("offline-default", runtimes)).toBe(false);
  });

  it("leaves the selection empty when no runtime is online", () => {
    expect(resolveInitialTeamRuntimeId(null, [runtimes[0]!])).toBe("");
  });
});
