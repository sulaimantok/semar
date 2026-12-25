# SEMAR Documentation

## Use it

- [Lite Profile](lite-profile.md): run SEMAR on one machine
- [Providers](providers.md): connect clouds, inventory sync, consoles, and power actions
- [Authentication and Audit](authentication.md): sign-in, roles, OIDC, and the audit log
- [Configuration](configuration.md): every environment variable
- [API](api.md): endpoints and who may call them
- [Operations](operations.md): metrics, request IDs, and audit streaming
- [Runbooks](runbooks/README.md): database roles, key rotation, backup, lost passwords, and lab checks

## Work on it

- [Contribution Guide](CONTRIBUTING.md)
- [Security Policy](../SECURITY.md): how to report a vulnerability
- [Repository Structure](repository-structure.md)
- [Web UI](../web/README.md) and its [design rules](../DESIGN.md)
- [Roadmap](ROADMAP.md)

## Background

- [Architecture decisions](adr/README.md)
- [Security review for v0.1.0](security/v0.1.0-review.md)
- Test reports: [console proxy](spikes/s1-console-proxy.md), [discovery credentials](spikes/s2-discovery-credentials.md), [Proxmox VE on arm64 with Cluster API](spikes/s3-capmox-arm64.md), and [Temporal on the Lite profile](spikes/s4-temporal-lite.md)

Some of these documents cite sections of an internal planning document as "roadmap §". That document is not public. The [Roadmap](ROADMAP.md) here is the public version.
