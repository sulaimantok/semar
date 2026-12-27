# SEMAR Web

React + Vite + TypeScript + Tailwind single-page app for SEMAR.

## Pages

| Route | Module | What it shows |
|---|---|---|
| `/login` | `auth` | Sign-in (uniform error messages, rate-limit notice, same-app redirects only) |
| every page | `auth` | User menu with sign-out: retry when it fails, notice when the browser has a newer sign-in; tabs of the same browser follow each other's sign-in and sign-out |
| every page | `global-filter` | Site / Project filter above the page, remembered per user in each browser, default All, with an active indicator and reset |
| `/` | `system` | API status, build, and the Capacity Overview from `compute` (follows the global filter; error counts link to `/compute?status=error` with the active Site/Project scope) |
| `/compute` | `compute` | VM list from the inventory cache with data age, server-side search (name substring, full external ID, full IP including secondary IPs), Status / Provider / Site / Project / Arch filters synced to the URL, partial/unknown inventory indicators, removable filter chips, clear all, and cursor paging |
| `/compute/vms/:providerId/:externalId` | `compute` | VM detail: provider, project, and data age above the power controls, location and ownership, specification, data age, change history; orphaned VMs flagged; console links and day-2 power controls (`Start`, `Stop`, `Reboot`) for Admin/Operator; OpenStack/Proxmox power remains `501` under default `SEMAR_ENABLE_PROVIDER_POWER=false` while real lab verification is still open |
| `/compute/vms/:providerId/:externalId/console/:kind` | `compute` | VNC (noVNC) or serial (xterm.js) console through SEMAR's proxy; loaded on demand |
| `/settings/providers`, `/settings/providers/:id` | `settings` | Providers, their sync status, write-only credentials (deleting one asks for its purpose and scope), removal |
| `/settings/sites`, `/settings/projects` | `settings` | Sites; projects and their mappings to OpenStack projects / Proxmox pools |

Every page is scoped by the API to the signed-in user's role bindings. Forms that change settings render for global admins only; the API enforces the same rule.

## Layout

Follows a module-based architecture:

- `src/routes/` — thin route table; mounts module pages inside the app shell.
- `src/modules/<feature>/` — one folder per product capability. Other code imports a module **only** through its `index.ts` barrel (enforced by ESLint).
- `src/modules/<feature>/pages/<page>/` — every route is a folder with its component, `*.styles.ts`, `index.ts` and `README.md`.
- `src/shared/api-client/` — the only code that talks to the network. Types are generated from `../api/openapi.yaml`.
- Server state lives in TanStack Query hooks; UI state never mirrors server data. Styles live in co-located `*.styles.ts` files, never inline.
- UI design tokens, zero-CLS rules, worst-case string resilience, and motion constraints are documented in `../DESIGN.md`.

## Commands

```bash
npm ci
npm run dev        # http://localhost:5173, proxies /api, /healthz, /readyz to SEMAR_API_URL (default http://127.0.0.1:8080)
npm run gen:api    # regenerate src/shared/api-client/schema.gen.ts after editing api/openapi.yaml
npm run typecheck
npm run lint
npm test
npm run build
```

Navigation entries for features that are not released yet stay hidden (`released: false` in `src/shared/components/app-shell/nav-items.ts`).
