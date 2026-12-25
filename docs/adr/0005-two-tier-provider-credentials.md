# ADR-0005: Two-Tier Provider Credentials

- **Status:** Accepted (amended 2026-12-03 for S2, corrected 2026-12-25)
- **Date:** 2026-10-12

## Context
Inventory discovery needs visibility across projects (hypervisors, Placement, resources not yet mapped), while least privilege requires mutations to be scoped per Project. OpenStack Application Credentials are always project-scoped and belong to the user who created them; a Proxmox token scoped to one pool cannot see nodes or storage outside that pool.

## Decision
A `ProviderCredential` entity with a `purpose`:

| Purpose | OpenStack | Proxmox | Count |
|---|---|---|---|
| `discovery` | Project-scoped Application Credential or project-scoped password auth (`reader` on one project; for `all_projects: "true"`, a read-only discovery role via policy override such as `semar-discovery`, or project `admin` where policy overrides are not allowed; roles corrected below) | Cluster-wide `PVEAuditor` token | 1 per provider |
| `mutate` | Application Credential per project | Per-pool token + custom role | 1 per ProjectMapping |
| `capi` | Dedicated Application Credential for CAPO | Dedicated token for CAPMOX | 1 per Project |
| `cluster` | Restricted Application Credential for CCM/CSI | Restricted token for CCM/CSI | 1 per workload cluster |

## Amendment (S2, 2026-12-03)
S2 drops system-scoped and domain-scoped Keystone tokens for OpenStack `discovery` because modern Nova and Placement reject them on compute and placement discovery endpoints.

OpenStack `discovery` now authenticates with a project-scoped token via either:
- an Application Credential (`application_credential_id`, `application_credential_secret`), or
- project-scoped password auth (`username`, `password`, and `project_name` or `project_id`, with `user_domain_name` and `project_domain_name` defaulting to `Default` when `project_name` is used).

The `all_projects` secret field (`"true"` or `"false"`, default `"false"`) controls cross-project Nova and Cinder listing (`all_tenants=1`), regardless of auth method:
- `all_projects: "false"` (default): lists resources in the token's project with the `reader` role.
- `all_projects: "true"`: requires a read-only discovery role via Nova/Cinder/Placement policy override (such as `semar-discovery`) or project `admin` where policy overrides are not allowed.

## Correction (2026-12-25)
The text above says that `reader` is enough for `all_projects: "false"`. That covers VMs, volumes, networks, security groups, and images, but not hypervisors and capacity: the default Nova and Placement policies refuse those to a `reader`. A sync then saves the other lists and marks the provider `degraded`. For complete inventory, both settings need a read-only discovery role via policy override together with `reader`, or project `admin`. The custom role alone is not enough either, because Nova's default policy asks for `reader` to list servers. The two-tier decision itself does not change.

## Consequences
- Full discovery without granting broad mutation rights.
- Application Credentials are created by a **dedicated service user**; rotation = create new → swap → delete old, and must propagate to CAPI identity Secrets.
- `cluster` credentials are readable by a workload cluster's cluster-admin, so their scope is minimal and they are rotated when the cluster is deleted.
- The Proxmox ACL list is documented in a runbook and exercised by the mutating contract tests.

## Alternatives
- **One admin credential per provider:** simple, but a leak means full access.
- **Per-project credentials only:** cannot see hypervisors, capacity, or `unassigned` resources.
