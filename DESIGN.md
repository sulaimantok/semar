# SEMAR Web UI Design & Hardening Baseline

Dial: ENERGY 1 / RHYTHM 1 / MOTION 1

This document defines the design and engineering baseline for `semar/web`, an operational cloud control-plane interface for VM inventory, capacity overview, day-2 power controls, consoles, and provider/site/project configuration.

## 1. Visual Identity & Tokens

- **Direction:** Calm, high-density operational control plane. High contrast, uniform card and table structure, single accent color (`--color-accent`), and explicit status semantics (`--color-ok`, `--color-warn`, `--color-danger`).
- **Color system:** Light by default with OS `prefers-color-scheme: dark` support via OKLCH CSS variables in `web/src/index.css` (`--color-surface`, `--color-panel`, `--color-border`, `--color-text`, `--color-muted`, `--color-accent`, `--color-accent-hover`, `--color-accent-foreground`, `--color-ok`, `--color-warn`, `--color-danger`). Every text/surface pairing must satisfy WCAG AA (4.5:1 normal text, 3:1 large text and interactive component boundaries).
- **Typography:** System-safe `--font-sans` (`"Inter", ui-sans-serif, system-ui, sans-serif`) and platform monospace for IDs, architectures, IPs, and request IDs. Zero external webfont downloads (`fonts.googleapis.com` or similar) to eliminate font-swap layout shifts and offline dependencies.
- **Numeric alignment:** Apply `font-variant-numeric: tabular-nums` (`tabular-nums`) to all dynamic numbers, capacities, vCPU/memory columns, and relative timestamps (`Updated`) so updates never jitter horizontally.
- **Styling architecture:** All component styles live in co-located `*.styles.ts` files (never inline `style` objects for static styling, never external CSS patch scripts). Feature modules communicate only through their `index.ts` barrel.

## 2. Zero-CLS Baseline

Every async boundary and interactive state change must make its final geometry known before data arrives:

- **Async OIDC SSO & alert slots (`/login`):**
  - Keep the Username, Password, and `Sign in` form anchored immediately below the card header so async resolution of `GET /api/v1/auth/providers` never shifts form inputs or the submit button, whether OIDC is enabled or disabled.
  - Render a height-matched reserved placeholder while `useAuthProviders()` is pending, and reserve a stable alert slot (`min-h-10`) so credential or OIDC errors do not push controls under the user's cursor.
- **Loading skeletons over single-line text:**
  - Async pages and cards (`VmDetailPage`, `OverviewPage` Build card, `CapacityOverview`, `VmListPage`, `ProviderDetailPage`) must render structural placeholders/skeletons whose height and grid layout match the loaded content instead of collapsing to a single-line `Loading…` paragraph.
- **Filter & feedback slot stability:**
  - Reserve stable height (`min-h-11`) for `GlobalFilterBar` active indicator/reset controls so toggling Site/Project filters does not shift page content below the header bar.
  - Reserve stable height (`min-h-11`) for `VmPowerControls` feedback and unavailable banners so `Start`/`Stop`/`Reboot` responses do not push VM detail cards downward.
- **Scrollbar stability:**
  - Set `scrollbar-gutter: stable` on `html` so vertical scrollbar appearance and modal body scroll locks never shift page content horizontally.

## 3. `break-ui` Resilience Checklist

All views must tolerate worst-case production strings (long hostnames, unbreakable UUIDs/emails, multi-IP lists, long provider names, 1-letter labels, and empty/missing optional fields):

- **Flex/grid shrinking protection:** Place `min-w-0` on flex and grid text containers (`UserMenu`, `titleGroup`, `ssoButton` label, table cells, `<dd>` fact values) so long unbreakable strings never push sibling actions or badges off-screen.
- **Non-wrapping badges:** Apply `whitespace-nowrap shrink-0` to status chips, `orphaned` badges, and `unassigned` badges, and top-align (`items-start`) when paired with wrappable names.
- **Safe line breaking:** Apply `overflow-wrap: anywhere` / `break-words` to VM names, provider/site/project names, IP lists, `errorText`, and `requestId` (`break-all` for opaque IDs and request tokens).
- **Truncation with inspection fallback:** Whenever `truncate` is used (`UserMenu` username and role, `VmConsolePage` back link `← {name}`, long table metadata), always include a `title` attribute carrying the full string.
- **Touch & mobile tap targets:** Ensure interactive controls in navigation, header, login, power controls, and filter/action toolbars meet a minimum `44px` (`min-h-11`) tap target height without horizontal page overflow at `320px`+ viewports.

## 4. Hard Motion Rules

Operational tools are used dozens to hundreds of times per day. Restraint is mandatory:

- **Zero animations on high-frequency surfaces:**
  - **0 animations** on sidebar navigation links and route changes.
  - **0 animations** on VNC / Serial console tab switches.
  - **0 animations** on `GlobalFilterBar` selection/reset changes.
  - **0 animations** on VM inventory table refreshes, pagination, or row mounts.
  - **0 infinite loops** (no pulsing dots, glowing borders, or shimmer loops).
- **Forbidden `transition-all`:** Never use `transition-all` in CSS or Tailwind utilities. Always declare exact properties (`transition-colors` or `transform, opacity, background-color, border-color, color`).
- **Composite-only motion:** Animate only `transform` and `opacity` (plus color properties for button/link state). Never animate layout or paint properties (`width`, `height`, `margin`, `padding`, `top`, `left`, `box-shadow`).
- **Timing & easing tokens:**
  - Define `--ease-out: cubic-bezier(0.23, 1, 0.32, 1)` in `web/src/index.css`. Never use `ease-in` for UI interactions.
  - Confirmation modals (`VmPowerControls` Stop/Reboot) animate on **entrance only** via `@starting-style` (`opacity: 0 -> 1`, `transform: scale(0.95) -> 1`, never `scale(0)`, `transform-origin: center`, `180ms` within the `150–200ms` budget using `var(--ease-out)`) and unmount synchronously on close with **0 exit animation** (on Cancel, Escape, backdrop click, request completion, or VM switch) to avoid leaving interactive DOM or closing-timer races on destructive confirmations, paired with a body scroll lock that cleans up on close and unmount.
  - Action buttons provide crisp press feedback (`:active { transform: scale(0.97); }`) when enabled.
- **Pointer & reduced-motion gating:**
  - Gate hover styles behind `@media (hover: hover) and (pointer: fine)` so touch devices do not get sticky hover states.
  - Honor `@media (prefers-reduced-motion: reduce)` by removing transform motion (`scale` press/modal scaling) while keeping gentle opacity/color feedback.

## 5. Accessibility & Copy Rules

- Use native semantic elements (`<button type="button">`, `<a href>`, `<label for>`, `role="dialog"` with `aria-modal="true"` and Escape/Tab focus management).
- Deleting something SEMAR cannot bring back (`RemoveProviderForm`, `RemoveCredentialForm`) opens an inline danger box, not a modal. It names the target (including ID when different from the display name), asks for its exact name or key in a labelled input that receives focus, and names the target again on the submit button, which stays disabled until the value matches. Errors stay visible inside the box. Cancel and Escape always work, clear the input, and return focus to the button that opened the box. Long names wrap.
- Enabled controls show `cursor: pointer`; disabled controls show `cursor: not-allowed`; every focused element keeps a high-contrast `:focus-visible` outline.
- Keep UI copy direct and factual without em dashes (U+2014) in prose, status messages, or documentation.

## 6. Zero New Dependencies Policy

- No JS animation libraries (`motion/react`, `framer-motion`, spring physics, or stagger packages).
- No external webfonts.
- No Playwright + `ffmpeg` video capture harness in repo or CI (keep local test execution lightweight for 8GB RAM hosts; use Vitest + Testing Library component checks).
- No production `Demo data / Worst case` UI toggles.
- `web/package.json` runtime dependencies and `go.mod` / `go.sum` must remain unchanged by UI hardening work.
