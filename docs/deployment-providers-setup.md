# Deployment Providers Platform — Setup & Configuration Guide

**Audience:** Platform Operators, Cloud Administrators, and Self-Hosted Multica Users  
**Subsystem:** Deployment Providers Control Plane (Vercel Connector Reference)  

---

## 1. Introduction

Multica provides a provider-neutral deployment control plane enabling engineering teams to connect external cloud hosting platforms (such as Vercel) directly to their workspaces. Once connected, Multica projects can map to remote hosting services as deployment targets, trigger preview or production builds from specific git commits, ingest live status webhooks, and surface build logs and URLs.

This guide details the setup instructions for:
- **Multica Cloud (SaaS):** Multi-tenant OAuth 2.0 Integration App configuration.
- **Self-Hosted Multica:** Personal Access Token (PAT) and webhook configuration.

---

## 2. Multica Cloud: OAuth 2.0 Integration Setup

For Multica Cloud instances, Vercel connects seamlessly via the Vercel Integrations Marketplace using OAuth 2.0.

### 2.1 Registering the Vercel Integration Partner App

1. Log in to your [Vercel Dashboard](https://vercel.com/dashboard) and navigate to **Integrations Console** -> **Create Integration**.
2. Fill out the application details:
   - **Integration Name:** `Multica Cloud Deployment Connector`
   - **Homepage URL:** `https://multica.ai`
   - **Icon & Description:** Upload standard Multica branding assets.
3. Configure the **OAuth Settings**:
   - **Redirect URI:** `https://app.multica.ai/api/integrations/deployment/vercel/callback`
   - **Scopes:** `deployments:read`, `deployments:write`, `projects:read`, `teams:read`, `user:read`.
4. Configure the **Webhook Ingestion**:
   - **Webhook URL:** `https://app.multica.ai/api/integrations/deployment/vercel/webhook`
   - **Events Subscribed:**
     - `deployment.created`
     - `deployment.building`
     - `deployment.ready`
     - `deployment.error`
     - `deployment.canceled`
5. Note the generated credentials:
   - **Client ID**
   - **Client Secret**
   - **Webhook Secret** (HMAC signing secret)

### 2.2 Configuring Cloud Server Environment Variables

On the Multica Cloud backend instances, set the following environment variables:

```bash
# Vercel OAuth Credentials
MULTICA_DEPLOYMENT_VERCEL_CLIENT_ID="oac_xxxxxxxxxxxx"
MULTICA_DEPLOYMENT_VERCEL_CLIENT_SECRET="sec_xxxxxxxxxxxx"
MULTICA_DEPLOYMENT_VERCEL_WEBHOOK_SECRET="whsec_xxxxxxxxxxxx"

# Cryptographic KeyRing (AES-256-GCM SecretBox)
# Format: 32-byte hex-encoded string (64 hex characters)
MULTICA_DEPLOYMENT_SECRETBOX_KEY_V1="0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
```

### 2.3 User Experience in Multica Cloud

1. A workspace owner or administrator navigates to **Settings → Integrations → Deployment Providers**.
2. Click **Connect Vercel**.
3. The user is redirected to `vercel.com` to select their personal account or team and authorize Multica.
4. Upon approval, Vercel redirects back to Multica's callback endpoint.
5. Multica seals the access token and refresh token into PostgreSQL using `crypto/secretbox` (Key ID `1`) and validates the connection before marking it `active`.

---

## 3. Self-Hosted Multica: Personal Access Token (PAT) Setup

Self-hosted Multica instances operate in private or single-tenant environments and do not require registering a public Vercel Marketplace App. Administrators configure Vercel using Personal Access Tokens (PAT).

### 3.1 Generating a Vercel Personal Access Token

1. Log in to Vercel and navigate to [Account Settings → Tokens](https://vercel.com/account/tokens).
2. Click **Create Token**.
3. Set a descriptive name (e.g. `Multica-Self-Hosted-Deployments`).
4. Select the appropriate **Scope**:
   - **Full Account:** If managing projects across all teams.
   - **Specific Team:** Recommended if deployments are restricted to a single team.
5. Set an appropriate expiration period according to your organizational security policy.
6. Copy the generated token (`vercel_tok_...`). *Note: Vercel displays this token only once.*

### 3.2 Connecting Vercel in Self-Hosted Multica UI

1. In Multica, navigate to **Settings → Integrations → Deployment Providers** (or `/settings/integrations`).
2. Click **Connect Vercel** (or **Add Provider Connection**).
3. Select **Personal Access Token (PAT)** as the authentication method.
4. Input the configuration:
   - **Connection Name:** e.g., `Engineering Production Vercel`
   - **Personal Access Token:** Paste `vercel_tok_...`
   - **Team ID / Slug (Optional):** Enter your team ID (e.g. `team_xxxx`) if deploying on behalf of a Vercel Team.
5. Click **Verify & Connect**.
   - Multica performs a real-time pre-flight handshake with Vercel's `/v2/user` and `/v2/teams` endpoints.
   - If valid, the token is encrypted at rest using the local `SecretBox` master key and stored. Plaintext tokens are zeroed from memory immediately.

### 3.3 Configuring Webhooks for Self-Hosted Deployments

To receive real-time build updates without relying entirely on polling reconciliation:

1. In your Vercel Project (or Team Settings), open **Settings → Webhooks**.
2. Click **Create Webhook**.
3. **Endpoint URL:** `https://<your-multica-domain>/api/integrations/deployment/vercel/webhook`
4. **Events:** Check `Deployment Created`, `Deployment Building`, `Deployment Ready`, `Deployment Error`, and `Deployment Canceled`.
5. Copy the generated **Webhook Secret**.
6. On your self-hosted server, configure:
   ```bash
   MULTICA_DEPLOYMENT_VERCEL_WEBHOOK_SECRET="whsec_xxxxxxxxxxxx"
   ```
   Or supply the secret during connection creation in the Multica UI.

---

## 4. Attaching Deployment Targets to Projects

Once a connection is established, project administrators can map project repositories to Vercel targets:

1. Open the target project in Multica and switch to the **Deployments** tab.
2. Click **Add Deployment Target** → **Vercel**.
3. Select the active Vercel connection.
4. Multica automatically lists existing Vercel projects via `GET /v9/projects`.
5. Select the remote project and configure environment settings:
   - **Target Environment:** `preview` (default for branches/PRs) or `production` (default for main/releases).
   - **Branch Filter:** Optional branch regex pattern (e.g., `feat/*` or `main`).
   - **Root Directory:** Relative path in repository (e.g. `./apps/web`).
   - **Build & Install Commands:** Custom build command overrides if needed.
6. Click **Save Target**.

---

## 5. Security & Operational Guardrails

### 5.1 Production Deployment Confirmation

To prevent accidental outages:
- Triggering a **production** deployment or promoting a preview build to production is restricted to workspace **Owner** and **Admin** roles.
- The UI surfaces a high-visibility confirmation modal (`ProductionDeployConfirmDialog`) requiring explicit user confirmation before the backend invokes Vercel.
- API callers must pass `"confirmed": true` or a valid `"approval_reference": "..."` in the JSON request body. Requests lacking confirmation are rejected with HTTP 400 Bad Request.

### 5.2 Secret Protection & Zero-Leak Guarantee

- Provider tokens and webhook secrets are stored exclusively in the `auth_config` column as AES-256-GCM encrypted envelopes.
- All API endpoints (`GET /api/workspaces/{id}/deployment-connections`) mask credentials, returning only prefixes (e.g. `vercel_tok_****`).
- The log redaction pipeline automatically filters out bearer tokens, secrets, and auth headers from telemetry, stdout, and error responses.
- Inbound webhooks are verified using constant-time HMAC comparison (`hmac.Equal`) to eliminate timing side-channel attacks.
