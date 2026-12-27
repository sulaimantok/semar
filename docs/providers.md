# Providers

A provider is one OpenStack region, one Proxmox VE cluster, or one built-in Fake cloud. Register it under **Settings**, **Providers**.

SEMAR has read inventory and capacity and opened VNC consoles on one real OpenStack lab. Everything else on this page has been tested against mock APIs only. That includes Proxmox VE as a whole and power actions on both. Before you rely on a cloud, run the read-only [lab check](runbooks/lab-verification.md) against it.

## Credentials

OpenStack and Proxmox VE need a **discovery** credential (purpose `discovery`, scope `provider`) before they sync. The worker decrypts it only while it syncs, and it is never handed to Temporal. A provider without one is skipped, and its sync status says why.

| Provider | Secret fields | Role needed for inventory |
|---|---|---|
| OpenStack (application credential) | `application_credential_id`, `application_credential_secret`, optional `all_projects` (`"true"`/`"false"`, default `"false"`) | `reader`; [more](#openstack-roles) for hypervisors and capacity |
| OpenStack (password, project-scoped) | `username`, `password`, `project_name` (or `project_id`), optional `user_domain_name` (default `Default`), optional `project_domain_name` (default `Default` when `project_name` is used), optional `all_projects` (`"true"`/`"false"`, default `"false"`) | `reader`; [more](#openstack-roles) for hypervisors and capacity |
| Proxmox VE | `token_id` (`user@realm!name`), `token_secret` | `PVEAuditor` on `/` |

For OpenStack `discovery` credentials, use either application credential fields or password fields, not both in the same secret:

- Password auth requires `project_name` or `project_id`. `user_domain_name` defaults to `Default`, and `project_domain_name` defaults to `Default` when `project_name` is used.
- `all_projects` accepts `"true"` or `"false"` (default `"false"`). When `"false"`, Nova and Cinder list only the token's project; when `"true"`, SEMAR adds `all_tenants=1` for cross-project discovery.
- Provider endpoints (`AuthURL`) must use `http` or `https` without embedded credentials (`user:pass@`).

To delete a credential on the provider's page, type its purpose and scope, such as `discovery:provider`. The page shows what stops working before you confirm. `DELETE /api/v1/providers/{id}/credentials` does not ask. Either way the credential stays valid at the cloud until you revoke it there.

### OpenStack roles

With `reader`, SEMAR syncs the VMs, volumes, networks, security groups, and images of one project. It cannot sync hypervisors and their capacity: by default Nova lists hypervisors only for `admin`, and Placement answers only `admin` or `service`. The provider then stays `degraded`, its page names the refused lists, and the overview shows hypervisor capacity as unknown. VMs show no host, and their architecture is known only when the image or volume records it. [Refused lists](#refused-lists) has the details.

For everything, including hypervisors, use one of these, always scoped to a project:

- **A custom read-only role together with `reader`.** `reader` covers the VMs, volumes, networks, security groups, and images of its own project. The custom role, for example `semar-discovery`, adds hypervisors and capacity through policy overrides in Nova and Placement. The custom role alone is not enough, because Nova asks for `reader` to list VMs by default. An application credential must include both roles. With `all_projects` set to `"true"`, Nova and Cinder must also let it list every project. Without overrides in Neutron and Glance, networks, security groups, and images stay limited to its own project, plus shared and public ones. This setup has not been tried on a real cloud yet.
- **The `admin` role** on a dedicated project, if you cannot change policies. In OpenStack this role can usually change the whole cloud, so treat the credential with that in mind. SEMAR uses it to read, and also for consoles and power actions when the VM's scope has no `mutate` credential.

The one real lab sync used an application credential with admin-level rights and saw the VMs of a single project. Syncing with `reader` alone, password sign-in, and `all_projects` set to `"true"` have been tested only against a mock API.

[Test report S2](spikes/s2-discovery-credentials.md) lists each call and its default policy.

### Proxmox VE certificates

Self-signed Proxmox clusters are trusted by pinning the certificate's SHA-256 fingerprint (`tlsFingerprint` on the provider, from `pvenode cert info`); the pin is checked on every connection, including resumed TLS sessions.

## Inventory sync

<img src="diagrams/inventory-sync.svg" alt="Inventory sync: a Temporal schedule per provider starts semar-worker, every 60 seconds by default. If the provider was removed, the run is skipped. The worker opens the credential and lists hosts, VMs, images, networks, volumes, and security groups. If a credential is missing or a list fails, nothing is changed, the reason is recorded, and temporary errors are retried. A list refused for lack of access rights does not count as failed. A result older than the last sync is discarded. Otherwise one transaction works out the project, saves rows and changes, marks resources missing three times as orphaned, and keeps the last known state of refused lists. The API and web UI read these rows, never the provider.">

A worker serves the sites in `SEMAR_SITE_ID`, normally one per site. The Lite profile and small labs can list several, such as `default,lab`. Providers without a site belong to `default`. A provider in a site that no worker serves is never synced.

Every `SEMAR_SCHEDULE_RECONCILE_INTERVAL` the worker creates a schedule for each new provider of its sites and deletes the schedules of removed ones. Each sync reads the full inventory and applies it in one transaction:

- snapshots older than the last applied one are discarded;
- resources leased by an in-flight operation are left untouched;
- project ownership is worked out from the project mappings: the provider scope (OpenStack project ID, `pool:<name>`) first, then VM rules `tag:<tag>` and `name:<pattern>` (most specific first);
- a resource missing for `SEMAR_ORPHAN_AFTER` consecutive syncs is marked orphaned (never deleted) and restored if it reappears;
- resources of a refused list are not counted as missing;
- every create, change, orphaning and restore is appended to `resource_changes`.

Changing or removing a mapping does not wait for a sync. Saved resources get their new project in the same transaction, including orphaned ones and those of a refused list, and the change is added to their history. Lists, consoles, and power actions follow at once. A console that is already open closes within a minute if the user no longer has access.

After a failed sync a provider is `degraded`. After three failures in a row it is `unreachable`.

### Refused lists

When the login works but the cloud refuses a single list (HTTP 403, or 401 with a fresh token), SEMAR saves the other lists and sets the provider to `degraded`. The provider's page and `deniedLists` in its sync status name what was refused. The cloud's own error text goes only to the worker log.

- Resources of a refused list keep their last known state. Their data age keeps growing, and they are not marked orphaned or added to the history.
- If only the capacity or the CPU architecture is refused, hypervisors are still listed. Their last known values stay, or show as unknown if there are none. In OpenStack both come from Placement. In Proxmox VE a token without `Sys.Audit` gets neither.
- A VM or image keeps its last known architecture while a source for it is refused. The first sync of a new VM may use the host's architecture instead of the image's, and a later sync corrects it.
- Capacity totals are marked incomplete. A number SEMAR never knew is shown as unknown, not as 0.
- A refused login, or a cloud that refuses every list, still fails the sync. Timeouts and server errors are still retried.

Apart from hypervisor details, Proxmox VE usually leaves out what a token may not see instead of refusing it. SEMAR cannot tell that apart from a resource that is gone, so give the token `PVEAuditor` on `/`.

`GET /api/v1/resources` and the web UI read these saved rows, never the provider. [Visibility](authentication.md#visibility) explains who sees what.

The VM list searches these rows by part of a name, a full ID, or a full IP address, and filters them by site, project, provider, status, and CPU architecture. The filters are part of the page address, so a link opens the same view. When a provider refused its VM list, the page warns that results may be incomplete instead of saying that nothing matches.

The overview page adds up capacity from the same rows and links to the VMs in error state. This one uses made-up data from Fake providers:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/overview-dark.png">
  <img src="images/overview.png" alt="Overview page: API status, a notice that some VMs are in error state with a link to them, VMs by status and architecture, and vCPU and memory in use compared with what the hypervisors have, from Fake providers" width="840">
</picture>

## Consoles

**VNC console** and **Serial console** on a VM's page open a console through SEMAR. They need an admin or operator role that covers the VM.

<img src="diagrams/console-session.svg" alt="Console session in ten steps: the browser asks semar-api for a console. semar-api checks the role, stores a token hash, and returns a token that works once within 30 seconds. The browser opens a WebSocket with the token as a subprotocol. semar-api uses up the token and checks the role again. It refuses a wrong Origin, a missing session, a used or expired token, or a missing role. It then asks the provider for a console with the stored credential, keeps the URL and ticket to itself, connects, and relays screen and keyboard. SEMAR closes the session after 15 minutes idle, after 4 hours, or when the session or role is gone, and writes audit entries.">

The token is tied to the user, the sign-in session, and the VM. For Proxmox VE, SEMAR also answers the VNC password, which is the ticket itself.

| Provider | VNC | Serial | Credential used |
|---|---|---|---|
| OpenStack | Nova `remote-consoles` (noVNC proxy) | Nova serial proxy | `mutate` credential for `project:<id>` of the VM, else discovery |
| Proxmox VE | `vncproxy` + `vncwebsocket` | `termproxy` (needs a serial port on the VM) | `mutate` credential for the VM's `pool:<name>`, else discovery; needs `VM.Console` |

A read-only discovery credential cannot open consoles, so store a `mutate` credential for the scope as well.

Sessions close after `SEMAR_CONSOLE_IDLE_TIMEOUT` without traffic, after `SEMAR_CONSOLE_MAX_DURATION`, or within a minute of signing out or losing access to the VM. Each user may have 5 consoles open at a time. Fake providers show a generated test screen and a terminal that repeats what you type.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/console-dark.png">
  <img src="images/console.png" alt="VNC console page connected to a Fake VM, showing color bars as a test screen" width="840">
</picture>

## Power actions

**Start**, **Stop**, and **Reboot** on a VM's page need an admin or operator role that covers the VM. They work on Fake providers. For OpenStack and Proxmox VE they answer 501 until you set `SEMAR_ENABLE_PROVIDER_POWER=true` on `semar-api`. They have not been tried on a real cloud, so test on a VM you can afford to lose.

<img src="diagrams/vm-power.svg" alt="Power action in seven steps: the browser sends start, stop, or reboot. semar-api writes an audit entry first, then loads the VM and checks the role. It refuses with 404 for a VM the caller cannot see, 403 for viewers, 409 for a VM gone from the provider, and 501 while provider power is off, which is the default. It reads the current state, answers no change if the VM is already there, or 409 if the state does not allow the action. Otherwise it sends the action, writes the outcome to the audit log, and returns the new status. The inventory row is not touched; the next sync reads the new state, except on Fake providers.">

**Stop** and **Reboot** ask first and name the exact VM, provider, and project. The buttons are on the VM page, shown here for a Fake VM:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/vm-detail-dark.png">
  <img src="images/vm-detail.png" alt="VM page with provider, project, and data age above the Start, Stop, and Reboot buttons, then console links, location and ownership, and specification" width="840">
</picture>

- If the audit entry cannot be written, nothing is sent.
- The credential is the `mutate` credential for the VM's scope, or discovery when there is none.
- The VM list shows the new state after the next sync. A Fake provider keeps showing the old state, because `semar-api` and `semar-worker` each hold their own copy of the made-up data.

[ADR-0008](adr/0008-vm-day2-power-operations.md) explains the design.

## Changing a provider

Edit a provider in place with **Edit** on its page or `PATCH /api/v1/providers/{id}`. Do not register it twice. Its ID and type are fixed, and it cannot be pointed at another provider's cloud. Provider names cannot contain line breaks (`\r` or `\n`) or only whitespace (including `U+0085` and `U+FEFF`) on create or update; an older provider whose name has line breaks must be renamed to a single line before saving other edits. Changing endpoints or region clears the last connection check. Moving it to another site moves its schedule to that site's worker within one `SEMAR_SCHEDULE_RECONCILE_INTERVAL`.

**Check connection**, or `POST /api/v1/providers/{id}/validate`, asks the cloud for its identity and highest API versions and records them. Two providers can never share a cloud identity, which also catches one cloud registered under two URLs. Provider error details go to the server log. Clients only see the kind of error: refused credentials, unreachable, or timeout. The check does not list any inventory, so it can pass with a role that may not read every list.

### Removing a provider

**Remove provider** on its page asks you to type the provider's name first. Names containing backslashes or legacy line breaks are displayed and matched with `\`, `\r`, and `\n` escaped as `\\`, `\r`, and `\n`, so a real newline (shown as `A\nB`) never collides with a literal backslash sequence (shown as `A\\nB`); type the escaped text shown in the prompt to remove it. `DELETE /api/v1/providers/{id}` does not ask. Both permanently delete the provider and everything SEMAR recorded about it: credentials, project mappings, role bindings for that provider, resources, their change history, and sync status. Nothing at the cloud changes.

- The audit log keeps every event, including the removal.
- A sync that is still running cannot save anything afterwards. An open console closes within a minute.
- The same ID or the same cloud can be registered again. It starts empty, so store its credential and create its mappings and role bindings again.

To keep the history, back up the database first ([backup and restore](runbooks/backup-restore.md)).

Older builds only hid a removed provider and kept its records. Upgrading from one of them deletes those records too, and going back to the older build does not restore them, so back up the database before the upgrade.
