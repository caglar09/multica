export type DeploymentProvider = "vercel" | "render" | "heroku" | "railway";

export type DeploymentEnvironment = "preview" | "staging" | "production";

export type DeploymentOperationStatus =
  | "queued"
  | "dispatching"
  | "building"
  | "deploying"
  | "running"
  | "ready"
  | "succeeded"
  | "failed"
  | "canceled"
  | "retry_wait";

export interface DeploymentProviderConnection {
  id: string;
  workspace_id: string;
  provider: DeploymentProvider | string;
  name: string;
  enabled: boolean;
  created_at: string;
  updated_at: string;
  config?: {
    team_id?: string;
    team_slug?: string;
    account_name?: string;
    user_id?: string;
    scope?: string;
  };
}

export interface VercelTargetConfig {
  project_id?: string;
  project_name?: string;
  framework?: string;
  root_directory?: string;
  build_command?: string;
  output_directory?: string;
  install_command?: string;
  dev_command?: string;
  team_id?: string;
  team_slug?: string;
  environment_variables?: Record<string, string>;
}

export interface DeploymentTarget {
  id: string;
  workspace_id: string;
  project_id?: string;
  connection_id: string;
  name: string;
  environment: DeploymentEnvironment;
  external_id?: string | null;
  config: VercelTargetConfig;
  created_at: string;
  updated_at: string;
}

export interface DeploymentOperation {
  id: string;
  workspace_id: string;
  target_id: string;
  action: "deploy" | "promote" | "rollback" | "cancel";
  idempotency_key: string;
  status: DeploymentOperationStatus;
  attempt_count: number;
  max_attempts: number;
  provider_operation_id?: string | null;
  request: {
    git_ref?: string;
    commit_sha?: string;
    commit_message?: string;
    environment?: DeploymentEnvironment;
    target_name?: string;
    initiator?: string;
    approval_reference?: string;
  };
  evidence: {
    url?: string;
    inspector_url?: string;
    deployment_id?: string;
    build_time_ms?: number;
    error?: string;
    diagnostics?: string;
  };
  last_error?: string | null;
  created_at: string;
  updated_at: string;
}

export interface DiscoveredVercelProject {
  id: string;
  name: string;
  framework?: string | null;
  updated_at?: number | string;
  account_id?: string;
  latest_deployment_url?: string | null;
}

export interface DeploymentRecipe {
  id: string;
  name: string;
  framework: string;
  description: string;
  defaultRootDir: string;
  defaultBuildCommand: string;
  defaultOutputDir: string;
  defaultInstallCommand: string;
  defaultDevCommand: string;
}

export interface CreateDeploymentTargetInput {
  workspace_id?: string;
  project_id?: string;
  connection_id: string;
  name: string;
  environment: DeploymentEnvironment;
  external_id?: string | null;
  config: VercelTargetConfig;
}

export interface TriggerDeploymentInput {
  target_id: string;
  action?: "deploy" | "promote" | "rollback";
  git_ref?: string;
  commit_sha: string;
  commit_message?: string;
  environment: DeploymentEnvironment;
  approval_reference?: string;
}
