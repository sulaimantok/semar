# Configuration

Both services are configured through environment variables.

## semar-api

| Variable | Default | Description |
|---|---|---|
| `SEMAR_DATABASE_URL` | required | PostgreSQL URL, e.g. `postgres://semar:PASSWORD@localhost:5432/semar?sslmode=disable` |
| `SEMAR_MIGRATE_ON_START` | `true` | Apply pending migrations before serving (safe with several replicas) |
| `SEMAR_BOOTSTRAP_ADMIN_PASSWORD` | none | Creates the `admin` user (global Admin) on first start when no user exists; remove afterwards |
| `SEMAR_SESSION_TTL` | `12h` | Login session lifetime (1m to 168h) |
| `SEMAR_COOKIE_SECURE` | `true` | Secure flag of the session cookie; set `false` only for plain HTTP on localhost |
| `SEMAR_KEK_ID` | `k1` | ID of the current key-encryption key for provider credentials |
| `SEMAR_KEK` | required | Current KEK, 32 bytes base64 (`openssl rand -base64 32`); keep it outside the database host in production |
| `SEMAR_KEK_PREVIOUS` | none | Old KEKs kept for decryption during rotation: `k0=<base64>,...` |
| `SEMAR_TRUSTED_ORIGINS` | none | Comma-separated public origins of the UI (`https://semar.example.com`) when a reverse proxy rewrites `Host`; replaces the Host comparison of the CSRF check |
| `SEMAR_CONSOLE_IDLE_TIMEOUT` | `15m` | Close a console after this long without traffic |
| `SEMAR_CONSOLE_MAX_DURATION` | `4h` | Maximum length of a console session |
| `SEMAR_AUDIT_WEBHOOK_URL` | none | Receives a copy of every audit event (JSON batches, at least once, in order) |
| `SEMAR_AUDIT_WEBHOOK_SECRET` | none | Signs webhook deliveries (`X-SEMAR-Signature: sha256=<HMAC>`); at least 32 characters |
| `SEMAR_HTTP_ADDR` | `:8080` | Listen address |
| `SEMAR_METRICS_ADDR` | none | Listen address of a separate `/metrics` listener (e.g. `127.0.0.1:9090`); off when empty |
| `SEMAR_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `SEMAR_SHUTDOWN_TIMEOUT` | `15s` | Graceful shutdown limit |
| `SEMAR_ENABLE_PROVIDER_POWER` | `false` | Opt-in flag enabling OpenStack and Proxmox VM power mutations (`PowerDriver`); keeps real providers read-only (`501`) when `false` |
| `SEMAR_OIDC_ENABLED` | `false` | Enables opt-in OIDC SSO (`GET /api/v1/auth/oidc/login` and `/callback`) |
| `SEMAR_OIDC_ISSUER_URL` | none | OIDC issuer base URL (`https://`, or loopback `http://` for local tests); required when OIDC is enabled |
| `SEMAR_OIDC_CLIENT_ID` | none | OIDC confidential client ID; required when OIDC is enabled |
| `SEMAR_OIDC_CLIENT_SECRET` | none | OIDC confidential client secret; required when OIDC is enabled |
| `SEMAR_OIDC_REDIRECT_URL` | none | Registered callback URL (`https://semar.example.com/api/v1/auth/oidc/callback`); required when OIDC is enabled |
| `SEMAR_OIDC_DISPLAY_NAME` | `SSO` | Button label shown on the sign-in page (`Sign in with <displayName>`) |
| `SEMAR_OIDC_SCOPES` | `openid profile email` | Space- or comma-separated OIDC scopes requested at authorize time |
| `SEMAR_OIDC_GROUPS_CLAIM` | `groups` | ID-token claim name or dot-path (e.g. `realm_access.roles`) carrying group memberships |
| `SEMAR_OIDC_ADMIN_GROUPS` | none | Comma-separated IdP groups mapped to global `admin` (at least one role group list is required when enabled) |
| `SEMAR_OIDC_OPERATOR_GROUPS` | none | Comma-separated IdP groups mapped to global `operator` |
| `SEMAR_OIDC_VIEWER_GROUPS` | none | Comma-separated IdP groups mapped to global `viewer` |

## semar-worker

| Variable | Default | Description |
|---|---|---|
| `SEMAR_TEMPORAL_ADDRESS` | `localhost:7233` | Temporal frontend |
| `SEMAR_TEMPORAL_NAMESPACE` | `semar` | Temporal namespace |
| `SEMAR_SITE_ID` | `default` | Site(s) served by this worker, comma separated (task queue `site-<id>` each). Providers without a site belong to `default`; a provider whose site no worker serves is never synced |
| `SEMAR_SYNC_INTERVAL` | `60s` | Inventory sync interval per provider |
| `SEMAR_PAYLOAD_KEY_ID` | `k1` | ID of the current payload key |
| `SEMAR_PAYLOAD_KEY` | required | 32-byte AES key, base64 (`openssl rand -base64 32`) |
| `SEMAR_PAYLOAD_PREVIOUS_KEYS` | none | Keys kept for decryption during rotation: `k0=<base64>,...` |
| `SEMAR_DATABASE_URL` | required | PostgreSQL URL; providers are read from and the inventory is written to it |
| `SEMAR_ORPHAN_AFTER` | `3` | Consecutive syncs a resource may be missing before it is marked orphaned |
| `SEMAR_SCHEDULE_RECONCILE_INTERVAL` | `1m` | How often sync schedules are reconciled with the registered providers |
| `SEMAR_METRICS_ADDR` | none | Listen address of `/metrics` and `/healthz` (e.g. `127.0.0.1:9091`); off when empty |
| `SEMAR_KEK_ID`, `SEMAR_KEK`, `SEMAR_KEK_PREVIOUS` | none | The same keys as semar-api; open discovery credentials inside sync activities (ADR-0005). Without them only `fake` providers sync |

## Lite profile

[`compose.lite.yaml`](../deploy/compose/compose.lite.yaml) reads `deploy/compose/.env` and passes on only the variables it names. `SEMAR_ENABLE_PROVIDER_POWER`, `SEMAR_OIDC_*`, `SEMAR_TRUSTED_ORIGINS`, `SEMAR_AUDIT_WEBHOOK_*`, and `SEMAR_METRICS_ADDR` are not among them. To use one of these, add it under `environment` of the service in the Compose file.
