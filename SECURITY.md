# Security Policy

## Supported versions

There is no release yet. Security fixes go to the `main` branch only.

## Report a vulnerability

Report it privately through GitHub: open the [Security tab](https://github.com/sulaimantok/semar/security) of this repository and choose **Report a vulnerability**. Do not open a public issue or pull request for it.

Please include:

- the commit you tested and how you run SEMAR (Lite profile or your own setup);
- the provider type, and whether it was a Fake provider or a real cloud;
- the steps to reproduce it, and what an attacker gains;
- which role or access the attacker needs.

Never send real credentials, tokens, keys, or database dumps, and replace real cloud addresses and names with made-up ones. A report that works against a Fake provider is ideal. If a secret has already leaked, replace it first.

## What to expect

One person maintains SEMAR, so there is no fixed response time. Reports are read and answered as soon as possible. If the report is confirmed, the fix and its disclosure are planned with you in the private report, and you are credited if you want to be. There is no bug bounty.

## Scope

In scope is the code in this repository: the API, the worker, the web UI, the provider drivers, and the deployment files.

These are known limits, not vulnerabilities:

- The [Lite profile](docs/lite-profile.md) is for development only. It uses plain HTTP, one database role, and a Temporal UI without sign-in, all bound to `127.0.0.1`.
- The accepted risks in the [security review for v0.1.0](docs/security/v0.1.0-review.md#accepted-risks).

Report problems in OpenStack, Proxmox VE, Temporal, or PostgreSQL themselves to those projects.

For running SEMAR with fewer rights, see [database roles](docs/runbooks/database-roles.md), [OpenStack roles](docs/providers.md#openstack-roles), and [key rotation](docs/runbooks/key-rotation.md).
