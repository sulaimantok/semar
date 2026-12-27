# Repository Structure

SEMAR has two services, `semar-api` and `semar-worker`, and a web UI. The [architecture diagram](../README.md#high-level-design) shows how they fit together.

| Component | Location | Notes |
|---|---|---|
| API server | `cmd/semar-api`, `internal/api` | Health/readiness/version, Settings, auth, credential and inventory endpoints; RFC 9457 errors; `X-Request-ID`; CSRF protection; 1 MiB body limit |
| Auth | `internal/auth`, `internal/api/auth.go`, `internal/api/oidc.go` | Local users (argon2id), opt-in OIDC SSO (PKCE + JWKS), server-side sessions, role bindings, per-operation access policies (fail closed) |
| Generated API layer | `internal/api/gen` | Strict `net/http` server generated from the spec (`go generate ./...`) |
| Worker | `cmd/semar-worker`, `internal/workflow` | Temporal worker: per-provider sync Schedules reconciled with the registered providers, inventory persisted to PostgreSQL, AES-256-GCM payload codec with key rotation |
| OpenAPI contract | `api/openapi.yaml` | Source of truth for the frontend ↔ backend contract |
| Driver contract | `internal/driver/contract` | Provider-neutral model, read-only `CloudDriver` interface, and optional `PowerDriver` contract |
| Contract test suite | `internal/driver/contracttest` | Run by every driver on each PR (OpenStack and Proxmox against in-process API fakes); one read-only lab run exists for OpenStack, none for Proxmox VE |
| OpenStack driver | `internal/driver/openstack` | Keystone v3 (application credential or project-scoped password auth), Nova with per-call microversions, capacity from Placement, Glance, Neutron, Cinder; plain `net/http` |
| Proxmox driver | `internal/driver/proxmox` | API token, one `/cluster/resources` call, node failover, guest-agent IPs, TLS certificate pinning for self-signed clusters |
| Driver registry | `internal/driver/registry` | Builds a provider's driver from its discovery credential; shared by worker and API |
| Lab verification harness | `cmd/semar-labcheck`, `internal/labcheck` | Read-only pre-release verification CLI for OpenStack and Proxmox VE labs (`make lab-verify`) |
| Fake Driver | `internal/driver/fake` | Deterministic inventory + fault injection (latency, error rate, fail-next) |
| Web UI | `web/` | React + Vite + TypeScript + Tailwind; sign-in, global Site/Project filter, Overview (API status, capacity), Compute (VM list with search and filters, VM detail), Settings (providers, sites, projects, mappings, credentials); module-based layout, API types generated from the spec (see [web/README.md](../web/README.md) and [DESIGN.md](../DESIGN.md)) |
| Store | `internal/store`, `internal/model`, `internal/secret` | PostgreSQL (pgx) with embedded goose migrations: sites, projects, providers, project mappings, users, sessions, role bindings, append-only hash-chained audit log, inventory cache with change history and sync status; credentials sealed with envelope encryption (ADR-0004) |
| Lite profile | `deploy/compose/` | PostgreSQL + Temporal + UI + SEMAR (development only) |
| Decisions and test reports | `docs/adr/`, `docs/spikes/` | ADR-0001 to ADR-0009, test reports S1 to S4 |
| Runbooks | `docs/runbooks/` | Database roles, key rotation, break-glass, backup and restore, [lab verification](runbooks/lab-verification.md) |
| Console proxy | `internal/console`, `internal/api/console.go` | WebSocket bridge to provider consoles: RFB auth relay, Proxmox termproxy framing, limits, audit |
| Audit streaming | `internal/auditsink` | Signed, ordered, at-least-once delivery of the audit log to a webhook |
| Metrics | `internal/metrics` | Prometheus text exposition for API and worker (no client library) |
| Request IDs, build info | `internal/requestid`, `internal/version` | `X-Request-ID` handling, and the version set at build time |
| Settings loader | `internal/config` | Reads and checks the [environment variables](configuration.md) |
| Diagrams and images | `docs/diagrams/`, `docs/images/` | Each diagram has an editable `.excalidraw` source and an `.svg` export |
| Licenses | `LICENSE`, `NOTICE`, `THIRD_PARTY_NOTICES`, `third_party_licenses/` | SEMAR's license, and the notices of the Go modules in the binaries. The container image includes them in `/usr/share/doc/semar/` |
| CI | `.github/workflows/ci.yml` | Checks run on each pull request |
