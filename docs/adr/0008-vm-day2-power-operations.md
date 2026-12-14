# ADR-0008: VM Day-2 Power Operations (v1)

- **Status:** Accepted
- **Date:** 2026-12-06

## Context
Phase 1 delivered read-only multi-cloud inventory discovery and interactive VNC/serial consoles across OpenStack and Proxmox VE. Phase 2 introduces VM day-2 lifecycle mutations incrementally without compromising Phase 1 stability or breaking existing read-only driver implementations (`CloudDriver`) while OpenStack and Proxmox lab verification is still pending.

## Decision
1. **Bounded v1 action set:** Phase 2 day-2 v1 covers VM power operations only: `start`, `stop`, and `reboot`. Resize, snapshots, attach/detach, and delete remain out of scope for v1.
2. **Separate optional `PowerDriver` interface:** Mutating power operations live in a dedicated optional interface `contract.PowerDriver` paired with `Capabilities.PowerOperations` and `contract.SupportsPower`. Existing read-only `CloudDriver` implementations stay intact without stubs.
3. **State idempotency and transition rules:**
   - `start`: transitions `stopped` or `paused` to `running`; calling `start` on a `running` VM is an idempotent no-op (`changed: false`).
   - `stop`: transitions `running` or `paused` to `stopped`; calling `stop` on a `stopped` VM is an idempotent no-op (`changed: false`).
   - `reboot`: requires `running` and returns `changed: true` while keeping `running`.
   - Other states (`building`, `error`, `unknown`, or `reboot` on a non-running VM) and orphaned VMs fail with `409 Conflict` (RFC 9457).
4. **Fail-closed RBAC and CSRF:** `POST /api/v1/vms/{id}/power` requires an authenticated session, CSRF protection (`X-Requested-By` and same-origin check), and the `vm:power` permission (`admin` or `operator` role covering the VM's project/provider). Callers who can see a VM only as `viewer` are rejected with `403 Forbidden`; callers without visibility into the VM receive `404 Not Found`. Unknown roles and permissions fail closed.
5. **Mandatory hash-chained audit logging:** Every power request records an `audit_events` `requested` entry before invoking any driver (refusing to execute if the audit log cannot be written), followed by `success` or `failure` with a non-sensitive error class.
6. **Provider rollout boundary and opt-in gate:** `FakeDriver` implements `PowerDriver` and is enabled by default. Real OpenStack Nova (`POST /servers/{id}/action`) and Proxmox VE (`POST /nodes/{node}/{qemu|lxc}/{vmid}/status/{start|stop|reboot}`) `PowerDriver` implementations are implemented and verified against in-process `httptest` fakes behind a fail-closed opt-in gate (`SEMAR_ENABLE_PROVIDER_POWER`, default `false`). When disabled (the default), OpenStack and Proxmox power calls fail closed with `501 Not Implemented` (RFC 9457) until real OpenStack and Proxmox lab verification is completed.

## Consequences
- Phase 1 read-only inventory sync and console proxy are unaffected, and default installations remain read-only for real provider power mutations (`SEMAR_ENABLE_PROVIDER_POWER=false`).
- `FakeDriver`, OpenStack, Proxmox, and `contracttest.RunPower` verify the behavioral contract (idempotency, invalid-state conflicts, path/ID validation, TLS pinning, secret redaction) against `httptest` fakes; live OpenStack and Proxmox lab verification remains open before flipping the default.
- `POST /api/v1/vms/{id}/power` accepts `<providerId>:<externalId>` (or an unambiguous `<externalId>`, returning `409 Conflict` if ambiguous across providers).
- The Web UI exposes day-2 power controls (`Start`, `Stop`, `Reboot`) on `/compute/vms/:providerId/:externalId` for non-orphaned VMs when `canOperate` passes, with immediate `Start`, accessible confirmation dialogs for `Stop` and `Reboot`, client-side status transition gating, immediate detail cache updates, and `501` / `409` / `403` error guidance (honestly surfacing when `SEMAR_ENABLE_PROVIDER_POWER=false` keeps OpenStack/Proxmox power disabled pending lab verification).

## Alternatives
- **Adding `PowerAction` directly to `CloudDriver`:** forces every read-only driver to carry unimplemented stubs and risks Phase 1 regressions.
- **Implementing OpenStack/Proxmox power mutations before lab verification:** mixes Phase 1 stabilization with unverified mutating provider calls.
