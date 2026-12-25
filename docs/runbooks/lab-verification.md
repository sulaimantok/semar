# Runbook: lab verification (S1-S3 before v0.1.0)

`semar-labcheck` (`make lab-verify`) runs non-mutating, read-only smoke checks against OpenStack and Proxmox VE labs using the same drivers and TLS pinning code as `semar-api` and `semar-worker`. Use it before tagging `v0.1.0` to close out spikes S1, S2, and S3 without modifying any VM or cloud resource.

## Scope across S1-S3

| Spike | What `semar-labcheck` verifies (read-only) | Additional sign-off step |
|---|---|---|
| S1 (console proxy) | Endpoint reachability, SHA-256 TLS certificate pinning, and Proxmox node failover | Exercise VNC/serial consoles through a running SEMAR stack with a `mutate` credential (below) |
| S2 (discovery credentials) | OpenStack Keystone v3 (`application_credential` and project-scoped password, with `all_projects`), Nova microversion, Placement capacity, Glance, Neutron, Cinder; Proxmox API token, `/cluster/resources`, node health, QEMU guest-agent IPs | Compare `all_projects=true` counts against a cloud-admin baseline |
| S3 (architecture & nodes) | Reported `amd64`/`arm64` compute nodes, Placement traits, Glance image architectures, and Proxmox node kernel architectures | Record whether an `arm64` compute node is present for post-Phase 1 CAPMOX/OpenStack validation |

`semar-labcheck` performs only Keystone authentication (`POST /auth/tokens`) and HTTP `GET` calls. It never opens console tickets or mutates VMs, networks, or volumes.

## Preparation

Never pass tokens, passwords, or secrets as CLI flags (`semar-labcheck` rejects unknown flags and has no secret flags). Supply credentials through `0600` JSON secret files or environment variables in a clean shell.

### 1. Prepare credential files (recommended)

The JSON schemas match `PUT /api/v1/providers/{id}/credentials`:

For every check to pass, both OpenStack credentials need more than the `reader` role, even with `all_projects` set to `"false"`. `openstack.nova_placement` lists hypervisors and reads Placement, and fails without that access. A sync still saves the other lists. Use a custom read-only role with policy overrides together with `reader`, or `admin` on a dedicated project. See [OpenStack roles](../providers.md#openstack-roles).

OpenStack application credential (`os-appcred.json`):

```json
{
  "application_credential_id": "<app-cred-id>",
  "application_credential_secret": "<app-cred-secret>",
  "all_projects": "true"
}
```

OpenStack project-scoped password (`os-password.json`, optional second file to verify both Keystone auth modes in one run):

```json
{
  "username": "<username>",
  "password": "<password>",
  "project_name": "<project-name>",
  "user_domain_name": "Default",
  "project_domain_name": "Default",
  "all_projects": "false"
}
```

Proxmox VE API token (`pve-token.json`, token needs `PVEAuditor` on `/`):

```json
{
  "token_id": "semar@pve!discovery",
  "token_secret": "<token-uuid>"
}
```

Restrict file permissions before running:

```bash
chmod 600 os-appcred.json os-password.json pve-token.json
```

### 2. Obtain the SHA-256 TLS fingerprint (self-signed endpoints)

For Proxmox VE (or OpenStack behind an internal CA/self-signed certificate), read the leaf certificate SHA-256 fingerprint on a node with `pvenode cert info` or via OpenSSL:

```bash
openssl s_client -connect pve1.lab.example:8006 </dev/null 2>/dev/null \
  | openssl x509 -noout -fingerprint -sha256
```

### 3. Environment variables

| Variable | Provider | Description |
|---|---|---|
| `SEMAR_LAB_PROVIDER` | All | `all` (default), `openstack`, or `proxmox` |
| `SEMAR_LAB_TIMEOUT` | All | Per-request HTTP timeout (default `30s`) |
| `SEMAR_LAB_OS_AUTH_URL` | OpenStack | Keystone v3 URL (`https://keystone.lab.example:5000/v3`, no embedded userinfo) |
| `SEMAR_LAB_OS_REGION` | OpenStack | Region name (e.g. `RegionOne`) |
| `SEMAR_LAB_OS_INTERFACE` | OpenStack | Catalog endpoint interface: `public` (default), `internal`, or `admin` |
| `SEMAR_LAB_OS_TLS_FINGERPRINT` | OpenStack | Optional SHA-256 leaf certificate pin |
| `SEMAR_LAB_OS_ALL_PROJECTS` | OpenStack | Explicit `true` or `false` (`all_tenants=1` on Nova and Cinder) |
| `SEMAR_LAB_OS_SECRET_FILE` | OpenStack | Path to discovery JSON secret file (application credential or password) |
| `SEMAR_LAB_OS_PASSWORD_SECRET_FILE` | OpenStack | Optional path to a separate password-auth JSON file to verify both modes together |
| `SEMAR_LAB_OS_APP_CRED_ID`, `SEMAR_LAB_OS_APP_CRED_SECRET` | OpenStack | Env alternative to secret file for application credentials |
| `SEMAR_LAB_OS_USERNAME`, `SEMAR_LAB_OS_PASSWORD`, `SEMAR_LAB_OS_PROJECT_NAME`, `SEMAR_LAB_OS_PROJECT_ID`, `SEMAR_LAB_OS_USER_DOMAIN`, `SEMAR_LAB_OS_PROJECT_DOMAIN` | OpenStack | Env alternative to secret file for project-scoped password auth |
| `SEMAR_LAB_PVE_ENDPOINTS` | Proxmox VE | Comma-separated API URLs for cluster nodes (e.g. `https://pve1.lab:8006,https://pve2.lab:8006`) |
| `SEMAR_LAB_PVE_TLS_FINGERPRINT` | Proxmox VE | SHA-256 certificate fingerprint for pinned TLS verification |
| `SEMAR_LAB_PVE_SECRET_FILE` | Proxmox VE | Path to Proxmox token JSON file |
| `SEMAR_LAB_PVE_TOKEN_ID`, `SEMAR_LAB_PVE_TOKEN_SECRET` | Proxmox VE | Env alternative to secret file (`user@realm!name` and secret) |

## Execution

Run both suites via `make lab-verify` (unconfigured providers are reported as `SKIP`):

```bash
export SEMAR_LAB_OS_AUTH_URL='https://keystone.lab.example:5000/v3'
export SEMAR_LAB_OS_REGION='RegionOne'
export SEMAR_LAB_OS_SECRET_FILE='./os-appcred.json'
export SEMAR_LAB_OS_PASSWORD_SECRET_FILE='./os-password.json'

export SEMAR_LAB_PVE_ENDPOINTS='https://pve1.lab.example:8006,https://pve2.lab.example:8006'
export SEMAR_LAB_PVE_TLS_FINGERPRINT='AA:BB:CC:...'
export SEMAR_LAB_PVE_SECRET_FILE='./pve-token.json'

make lab-verify
```

To emit structured JSON (for release sign-off logs) or filter to one provider:

```bash
make lab-verify LAB_VERIFY_ARGS='--json' > lab-verify-report.json
make lab-verify LAB_VERIFY_ARGS='--provider openstack --os-all-projects=true'
make lab-verify LAB_VERIFY_ARGS='--provider proxmox --pve-secret-file ./pve-token.json'
```

Exit codes:

- `0`: at least one check ran and zero checks failed.
- `1`: one or more checks failed, or configuration is invalid.
- `2`: every check was skipped (no provider configured).

`semar-labcheck` scrubs loaded credentials and token headers from stdout, JSON output, and error messages before printing.

## Release sign-off evidence (v0.1.0)

Before tagging `v0.1.0`, capture and verify the following evidence from the real lab run:

1. **S2 OpenStack discovery & auth:**
   - Both `openstack.auth.app_credential` and `openstack.auth.password` pass (or the single supported lab auth mode passes and the unused one shows `SKIP`).
   - `openstack.nova_placement`, `openstack.nova_glance`, `openstack.neutron`, and `openstack.cinder` all report `PASS`. Record which role the credential has; a pass with `admin` does not show that a read-only role is enough.
   - With `--os-all-projects=true`, confirm `projects_seen`, `servers`, and `volumes` match a cloud-admin inventory count for the lab.
2. **S2 Proxmox VE discovery, failover & TLS pinning:**
   - `proxmox.tls_pin` reports `PASS` with the lab cluster's SHA-256 fingerprint (and a negative test with a mismatched pin fails with `tls_pin_mismatch`).
   - `proxmox.auth` reports `PASS` with `PVEAuditor` and records the live PVE version.
   - `proxmox.failover` reports `PASS` with at least two configured node URLs (re-run once with one node URL unreachable or stopped to confirm failover).
   - `proxmox.cluster_resources`, `proxmox.guest_agent_ips`, and `proxmox.networks_volumes` all report `PASS`.
3. **S1 console proxy end-to-end (live stack):**
   - Start SEMAR (`make lite-up` or staging stack), register the lab providers, and store a scoped `mutate` credential (`member` on the test OpenStack project; `VM.Console` on the Proxmox pool).
   - Open VNC and serial consoles in the UI for a running OpenStack VM and a running Proxmox VM; record whether `nova-serialproxy` is enabled in the lab cloud, confirm `vncwebsocket` accepts the Proxmox API token, and verify `semar-api audit-verify` shows paired console open/close events with no provider tokens in logs.
4. **S3 architecture inventory:**
   - Archive the sanitized `lab-verify-report.json` output showing the `architectures` arrays for OpenStack hypervisors/images and Proxmox nodes (`amd64` and `arm64`).
