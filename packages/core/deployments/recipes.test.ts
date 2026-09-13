import { describe, it, expect } from "vitest";
import { detectRecipe, getRecipe, FRAMEWORK_RECIPES } from "./recipes";

describe("Framework Recipes", () => {
  it("defines standard framework recipes with required build presets", () => {
    expect(FRAMEWORK_RECIPES.length).toBeGreaterThan(5);

    const nextRecipe = getRecipe("nextjs");
    expect(nextRecipe.framework).toBe("nextjs");
    expect(nextRecipe.defaultOutputDir).toBe(".next");
    expect(nextRecipe.defaultBuildCommand).toContain("build");

    const viteRecipe = getRecipe("vite");
    expect(viteRecipe.framework).toBe("vite");
    expect(viteRecipe.defaultOutputDir).toBe("dist");
  });

  it("detects Next.js from dependencies or files", () => {
    const fromDeps = detectRecipe({
      dependencies: { next: "15.0.0", react: "19.0.0" },
    });
    expect(fromDeps.framework).toBe("nextjs");

    const fromFiles = detectRecipe({
      files: ["next.config.js", "package.json"],
    });
    expect(fromFiles.framework).toBe("nextjs");
  });

  it("detects Vite from dependencies or config files", () => {
    const fromDeps = detectRecipe({
      dependencies: { vite: "6.0.0" },
    });
    expect(fromDeps.framework).toBe("vite");

    const fromFiles = detectRecipe({
      files: ["vite.config.ts", "package.json"],
    });
    expect(fromFiles.framework).toBe("vite");
  });

  it("detects Remix from dependencies or config files", () => {
    const fromDeps = detectRecipe({
      dependencies: { "@remix-run/react": "2.0.0" },
    });
    expect(fromDeps.framework).toBe("remix");
  });

  it("detects Astro from dependencies or config files", () => {
    const fromFiles = detectRecipe({
      files: ["astro.config.mjs"],
    });
    expect(fromFiles.framework).toBe("astro");
  });

  it("falls back to default Next.js when no hints provided", () => {
    const defaultRecipe = detectRecipe();
    expect(defaultRecipe.framework).toBe("nextjs");
  });

  it("falls back to custom if unrecognized files provided", () => {
    const customRecipe = detectRecipe({
      files: ["Makefile", "main.go"],
    });
    expect(customRecipe.framework).toBe("custom");
  });
});
