# Lite Profile

The Lite profile runs all of SEMAR except the web UI on one machine with Docker Compose. It is for development and trying things out, not for production. The [quick start](../README.md#quick-start) sets it up.

| Service | Address | Purpose |
|---|---|---|
| `semar-api` | `127.0.0.1:8080` | API |
| `semar-worker` | none | Inventory sync |
| Temporal | `127.0.0.1:7233` | Runs sync schedules |
| Temporal UI | `127.0.0.1:8233` | Shows sync runs. It has no sign-in |
| PostgreSQL 16 | `127.0.0.1:5432` | SEMAR and Temporal databases |

All ports are bound to `127.0.0.1`. In an [earlier test](spikes/s4-temporal-lite.md#5-resource-footprint-idle-steady-state) the idle containers used about 250 MiB of memory together. Building the image needs more.

## Secrets in `.env`

The quick start generates these four values:

| Variable | Notes |
|---|---|
| `POSTGRES_PASSWORD` | Goes into a database URL, so use letters and digits only. `openssl rand -hex 16` is safe |
| `SEMAR_BOOTSTRAP_ADMIN_PASSWORD` | At least 12 characters. Creates the `admin` user on first start |
| `SEMAR_KEK` | Encrypts provider credentials: `openssl rand -base64 32` |
| `SEMAR_PAYLOAD_KEY` | Encrypts data that Temporal stores: `openssl rand -base64 32` |

Keep `SEMAR_KEK`. Without it, stored provider credentials cannot be read.

After the first sign-in, set `SEMAR_BOOTSTRAP_ADMIN_PASSWORD` to an empty value in `deploy/compose/.env`. It is ignored once a user exists. Save the password somewhere else first.

## Everyday commands

Run these from the repository root:

```bash
make lite-up      # build, then start or update
make lite-logs    # follow the worker
make lite-down    # stop and keep the data
```

Before you update to a newer version, [back up the database](runbooks/backup-restore.md#lite-profile). To delete the data as well:

```bash
docker compose -f deploy/compose/compose.lite.yaml down -v
```

## Web UI

`npm run build` and `npm run preview` in `web/` serve the built UI on `http://localhost:4173`. Both that server and the development server (`npm run dev`, port 5173) forward API calls to `http://127.0.0.1:8080`. Set `SEMAR_API_URL` to use another address.

Use the built UI for VNC consoles. In the development server they disconnect at once, because React mounts the console twice there. Serial consoles work in both.

## Try projects with the Fake provider

1. Register a Fake provider as in the quick start.
2. Add a project under **Settings**, **Projects**, and map it to the scope `proj-a` of that provider.
3. VMs in `proj-a` now belong to the project. If the provider has not synced yet, wait for its first sync. Pick it in the **Project** filter at the top to see only those.

## Common problems

- **A provider never syncs.** The worker serves only the sites in `SEMAR_SITE_ID`, which is `default` unless you change it. A provider with no site belongs to `default`. To use more sites, set for example `SEMAR_SITE_ID=default,lab` in `.env` and run `make lite-up`.
- **A cloud uses a private CA.** Put its PEM certificate in [`deploy/compose/extra-ca`](../deploy/compose/extra-ca/README.md).
- **A setting in `.env` has no effect.** Compose passes on only some variables. See [Configuration](configuration.md#lite-profile).
