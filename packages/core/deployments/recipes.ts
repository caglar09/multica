import type { DeploymentRecipe } from "../types/deployment";

export const FRAMEWORK_RECIPES: readonly DeploymentRecipe[] = [
  {
    id: "nextjs",
    name: "Next.js",
    framework: "nextjs",
    description:
      "Production-grade React framework with hybrid static & server rendering",
    defaultRootDir: "./",
    defaultBuildCommand: "npm run build",
    defaultOutputDir: ".next",
    defaultInstallCommand: "npm install",
    defaultDevCommand: "next dev",
  },
  {
    id: "vite",
    name: "Vite",
    framework: "vite",
    description: "Next Generation Frontend Tooling for modern web projects",
    defaultRootDir: "./",
    defaultBuildCommand: "npm run build",
    defaultOutputDir: "dist",
    defaultInstallCommand: "npm install",
    defaultDevCommand: "vite",
  },
  {
    id: "remix",
    name: "Remix",
    framework: "remix",
    description:
      "Full stack web framework focused on web standards and modern UX",
    defaultRootDir: "./",
    defaultBuildCommand: "npm run build",
    defaultOutputDir: "build",
    defaultInstallCommand: "npm install",
    defaultDevCommand: "remix dev",
  },
  {
    id: "astro",
    name: "Astro",
    framework: "astro",
    description: "The web framework for content-driven websites",
    defaultRootDir: "./",
    defaultBuildCommand: "npm run build",
    defaultOutputDir: "dist",
    defaultInstallCommand: "npm install",
    defaultDevCommand: "astro dev",
  },
  {
    id: "nuxtjs",
    name: "Nuxt",
    framework: "nuxtjs",
    description: "Intuitive Vue framework for hybrid web applications",
    defaultRootDir: "./",
    defaultBuildCommand: "npm run build",
    defaultOutputDir: ".output",
    defaultInstallCommand: "npm install",
    defaultDevCommand: "nuxi dev",
  },
  {
    id: "static",
    name: "Static HTML",
    framework: "static",
    description:
      "Pre-rendered static HTML, CSS, and client-side JavaScript assets",
    defaultRootDir: "./",
    defaultBuildCommand: "",
    defaultOutputDir: "public",
    defaultInstallCommand: "",
    defaultDevCommand: "",
  },
  {
    id: "custom",
    name: "Other / Custom",
    framework: "custom",
    description: "Custom project structure and build configuration",
    defaultRootDir: "./",
    defaultBuildCommand: "",
    defaultOutputDir: "",
    defaultInstallCommand: "",
    defaultDevCommand: "",
  },
] as const;

export interface RecipeDetectionHints {
  files?: string[];
  dependencies?: Record<string, string>;
  rootDir?: string;
}

export function detectRecipe(hints?: RecipeDetectionHints): DeploymentRecipe {
  if (!hints) {
    return FRAMEWORK_RECIPES[0]!; // Default to Next.js
  }

  const files = hints.files ?? [];
  const deps = hints.dependencies ?? {};

  // 1. Next.js detection
  if (
    deps["next"] ||
    files.some(
      (f) =>
        f.includes("next.config.") ||
        f === "next.config.js" ||
        f === "next.config.mjs" ||
        f === "next.config.ts",
    )
  ) {
    return getRecipe("nextjs");
  }

  // 2. Astro detection
  if (
    deps["astro"] ||
    files.some(
      (f) =>
        f.includes("astro.config.") ||
        f === "astro.config.mjs" ||
        f === "astro.config.ts",
    )
  ) {
    return getRecipe("astro");
  }

  // 3. Remix detection
  if (
    deps["@remix-run/react"] ||
    deps["@remix-run/node"] ||
    files.some((f) => f.includes("remix.config."))
  ) {
    return getRecipe("remix");
  }

  // 4. Nuxt detection
  if (
    deps["nuxt"] ||
    deps["nuxt3"] ||
    files.some((f) => f.includes("nuxt.config."))
  ) {
    return getRecipe("nuxtjs");
  }

  // 5. Vite detection
  if (
    deps["vite"] ||
    files.some(
      (f) =>
        f.includes("vite.config.") ||
        f === "vite.config.ts" ||
        f === "vite.config.js",
    )
  ) {
    return getRecipe("vite");
  }

  // Default fallback to Next.js if inconclusive, or Custom if files provided
  if (files.length > 0) {
    return getRecipe("custom");
  }

  return getRecipe("nextjs");
}

export function getRecipe(frameworkIdOrFramework: string): DeploymentRecipe {
  const match = FRAMEWORK_RECIPES.find(
    (r) =>
      r.id === frameworkIdOrFramework || r.framework === frameworkIdOrFramework,
  );
  return (
    match ?? {
      id: frameworkIdOrFramework,
      name: frameworkIdOrFramework,
      framework: frameworkIdOrFramework,
      description: "Custom configuration",
      defaultRootDir: "./",
      defaultBuildCommand: "",
      defaultOutputDir: "",
      defaultInstallCommand: "",
      defaultDevCommand: "",
    }
  );
}
