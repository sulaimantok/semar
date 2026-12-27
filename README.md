<p align="center">
  <img src="docs/images/logo.svg" alt="SEMAR" width="380">
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="License: Apache-2.0"></a>
  <a href="https://github.com/sulaimantok/semar/actions/workflows/ci.yml?query=branch%3Amain"><img src="https://github.com/sulaimantok/semar/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI status on main"></a>
  <img src="https://img.shields.io/badge/go-1.26-00ADD8?logo=go&amp;logoColor=white" alt="Go 1.26">
  <img src="https://img.shields.io/badge/builds%20for-amd64%20%7C%20arm64-555555?logo=linux&amp;logoColor=white" alt="Builds for Linux on amd64 and arm64">
</p>

<p align="center">
  <b>A self-hosted web portal that shows the VMs of several OpenStack and Proxmox VE clouds in one list and opens their consoles.</b>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/virtual-machines-dark.png">
    <img src="docs/images/virtual-machines.png" alt="Virtual machines page: a search box and filters above one table with the arm64 VMs of several providers, showing status, provider, site, project, architecture, vCPU, memory, IP address, and how old the data is" width="840">
  </picture>
</p>

<p align="center">
  <sub>The real app with made-up data from its built-in Fake provider.</sub>
</p>

> [!WARNING]
> SEMAR is in development. There is no release yet, and it is not ready for
> production. [What works today](#what-works-today) lists what has been tested
> and how.

## Why SEMAR

Running OpenStack next to Proxmox VE means two web interfaces, two sets of
accounts, and no single answer to "which VMs do we have, and who owns them?"

SEMAR reads each cloud on a schedule and keeps the result in one database:

- **One list for every cloud.** Search VMs by name, ID, or IP address, and filter
  them by site, project, provider, status, or CPU architecture. Each row shows
  how old its data is.
- **One set of roles.** Admin, operator, and viewer mean the same thing on every
  cloud, and a project can group resources from several of them.
- **Cloud credentials stay on the server.** They are encrypted in the database.
  Consoles run through SEMAR, so the browser never gets a provider address or
  ticket.

The name stands for System for Enterprise Multi-cloud & Application Runtime.

## Features

- **Inventory:** VMs, hypervisors, images, networks, volumes, and security
  groups, read every 60 seconds by default. The web UI shows VMs and capacity.
  The API returns all of them.
- **Change history:** each VM page lists when it was created, changed, or went
  missing. A resource that disappears is marked orphaned, not deleted.
- **Capacity:** vCPU and memory in use against what the hypervisors have.
- **Consoles:** VNC and serial in the browser, with a time limit and an audit
  record for each session.
- **Projects:** map an OpenStack project, a Proxmox pool, a tag, or a name
  pattern to a SEMAR project.
- **Access:** local accounts with admin, operator, and viewer roles, and an audit
  log that shows if a past entry was altered.
- **Power actions:** start, stop, and reboot. Off by default for real clouds.
- **Single sign-on:** OpenID Connect (OIDC). Off by default.

### What works today

| Area | State | Tested with |
| --- | --- | --- |
| Fake provider | Works | Built-in made-up data, no cloud needed |
| OpenStack inventory and capacity | Works with admin-level rights | One real lab cloud, and a mock API |
| OpenStack inventory with the `reader` role, without hypervisors | Not confirmed | Mock API only |
| OpenStack VNC console | Works | One real lab cloud, and a mock API |
| OpenStack serial console | Not confirmed | Mock API only |
| Proxmox VE inventory and consoles | Not confirmed | Mock API only |
| Power actions on OpenStack and Proxmox VE | Off by default | Mock API only |
| OIDC sign-in | Off by default | Mock identity provider only |
| Kubernetes clusters, metrics, and logs | Planned | Not built yet |

## High-level design

The web UI talks only to `semar-api`. A separate `semar-worker` reads the clouds
and saves what it finds, so opening a page never waits for a cloud.

<img src="docs/diagrams/architecture.svg" alt="Architecture: the operator's browser opens the web UI, which talks to semar-api over HTTP and WebSocket. semar-api and semar-worker share PostgreSQL. Temporal starts sync runs on semar-worker and keeps its own databases in the same PostgreSQL. semar-worker reads inventory from the providers: OpenStack, Proxmox VE, and the built-in Fake provider. semar-api contacts providers for connection checks, consoles, and power actions, which are off by default.">

| Component | Responsibility |
| --- | --- |
| Web UI | Overview, VM list and detail, consoles, and settings |
| `semar-api` | Sign-in, roles, audit log, settings, inventory queries, console proxy, and power actions |
| `semar-worker` | Reads each provider and saves the result. Keeps one sync schedule per provider |
| Temporal | Starts each sync on time, retries it, and never runs two for the same provider at once |
| PostgreSQL | Settings, inventory, encrypted credentials, sessions, and the audit log |

Step-by-step flows:

- [How inventory sync works](docs/providers.md#inventory-sync)
- [How consoles work](docs/providers.md#consoles)
- [How power actions work](docs/providers.md#power-actions)
- [How OIDC sign-in works](docs/authentication.md#oidc-sign-in)

## Quick start

This builds SEMAR from source and runs it on one machine with made-up data. The
ports are reachable only from that machine.

1. Get the code and create `.env` with random secrets:

   ```bash
   git clone https://github.com/sulaimantok/semar.git
   cd semar
   cp deploy/compose/.env.example deploy/compose/.env
   sed -i.bak \
     -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$(openssl rand -hex 16)|" \
     -e "s|^SEMAR_BOOTSTRAP_ADMIN_PASSWORD=.*|SEMAR_BOOTSTRAP_ADMIN_PASSWORD=$(openssl rand -hex 12)|" \
     -e "s|^SEMAR_KEK=.*|SEMAR_KEK=$(openssl rand -base64 32)|" \
     -e "s|^SEMAR_PAYLOAD_KEY=.*|SEMAR_PAYLOAD_KEY=$(openssl rand -base64 32)|" \
     deploy/compose/.env && rm deploy/compose/.env.bak
   ```

2. Build and start PostgreSQL, Temporal, the worker, and the API:

   ```bash
   make lite-up
   ```

3. Build and serve the web UI. This command keeps running:

   ```bash
   cd web
   npm ci
   npm run build
   npm run preview
   ```

4. Open `http://localhost:4173` and sign in as `admin` with
   `SEMAR_BOOTSTRAP_ADMIN_PASSWORD` from `deploy/compose/.env`.

5. Under **Settings**, **Providers**, register a provider of type
   **Fake (testing)**. Any ID, name, and URL will do, such as `fake-1`, `Fake 1`,
   and `https://fake.example.com`. Its VMs show up under **Compute** within about
   two minutes.

[Lite Profile](docs/lite-profile.md) covers stopping, deleting the data, and
common problems. To connect a real cloud, see
[Providers](docs/providers.md#credentials).

## Requirements

- Linux on amd64 or arm64. The quick start above was last run on arm64.
- Docker with Compose, `make`, `git`, and `openssl`.
- Node.js 24 or newer for the web UI.
- Free local ports 4173, 5432, 7233, 8080, and 8233.
- For a real cloud: an endpoint this machine can reach and a credential.
  On OpenStack the `reader` role covers VMs, and hypervisor capacity
  [needs more](docs/providers.md#openstack-roles).
  Proxmox VE needs `PVEAuditor` on `/`, and `VM.Console` for consoles.

## Known limits

- **No releases or published images.** You build from source, and database or API
  changes can arrive without notice.
- **Development setup only.** The Compose stack uses plain HTTP and one database
  account, and its Temporal UI has no sign-in. There is no production deployment
  guide yet.
- **The web UI is not in the container image.** You run it with npm for now.
- **No user management yet.** You get the first `admin` account, plus OIDC users
  if you turn it on. Limiting a person to one project works in the API but can
  only be set in the database.
- **An OpenStack `reader` role gives no hypervisor capacity.** OpenStack allows
  that only for administrators by default. SEMAR syncs what the role may read,
  marks the provider degraded, and names the refused lists. Neither `reader` nor
  a custom read-only role has been tried on a real cloud yet.
- **You cannot create, resize, or delete VMs.** Power actions are the only change
  SEMAR can make to a cloud.
- **Power actions on the Fake provider do not last.** The VM returns to its old
  status when the page refreshes.
- **Removing a provider cannot be undone.** Its resources and their history are
  deleted from SEMAR. The audit log stays, and the cloud itself is not changed.

## Documentation

- [Lite Profile](docs/lite-profile.md)
- [Providers](docs/providers.md)
- [Authentication and Audit](docs/authentication.md)
- [Configuration](docs/configuration.md)
- [API](docs/api.md)
- [Operations](docs/operations.md)
- [Repository Structure](docs/repository-structure.md)
- [Roadmap](docs/ROADMAP.md)
- [Contribution Guide](docs/CONTRIBUTING.md)

The [documentation index](docs/README.md) also lists runbooks, design decisions,
and test reports.

## Roadmap

None of these versions is released yet:

- **v0.1.0:** inventory and consoles, checked against real OpenStack and Proxmox
  VE clouds.
- **v0.2.0:** power actions and OIDC checked against real systems, then creating
  and changing VMs.
- **v0.3.0:** moving VMs from VMware to OpenStack, then to Proxmox VE.
- **v0.4.0:** backup and recovery through
  [ops-dras](https://github.com/sulaimantok/ops-dras).
- **v0.5.0:** Docker and Podman hosts, then Kubernetes clusters on OpenStack.

The [full roadmap](docs/ROADMAP.md) lists what is left for each version and what
comes after.

## Contributing

Bug reports and pull requests are welcome. Start with the
[Contribution Guide](docs/CONTRIBUTING.md) for local setup, tests, and how to add
a provider. Reports from people running Proxmox VE are especially useful right
now, because SEMAR has not been tried on a real one.

Never put `.env` files, credentials, or real cloud addresses in an issue or a
commit. Report security problems privately, as described in the
[Security Policy](SECURITY.md), not in an issue.

## License

Copyright 2026 Sulaiman (Sulaiman Al Farisi)

SEMAR is licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE)
for the full text, [NOTICE](NOTICE) for attribution details, and
[THIRD_PARTY_NOTICES](THIRD_PARTY_NOTICES) for the packages it includes.
