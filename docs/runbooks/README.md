# Runbooks

| Runbook | When |
|---|---|
| [Database roles](database-roles.md) | Production setup and every upgrade: migrations as owner, services as a role that owns nothing |
| [Key rotation](key-rotation.md) | Rotating the payload key, the KEK, or a provider credential |
| [Break-glass access](break-glass.md) | Lost admin password, disabled account, identity provider down |
| [Backup and restore](backup-restore.md) | Backups of the database and keys, and restore tests |
| [Lab verification](lab-verification.md) | Pre-release read-only verification against OpenStack and Proxmox VE labs (S1-S3) |
