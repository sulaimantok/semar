export const loginStyles = {
  page: "grid min-h-dvh place-items-center bg-surface px-4",
  card: "flex w-full max-w-sm flex-col gap-4 rounded-xl border border-border bg-panel p-6",
  header: "flex flex-col gap-1",
  title: "text-xl font-semibold tracking-tight",
  subtitle: "text-sm text-muted",
  alertSlot: "flex min-h-10 items-center",
  form: "flex flex-col gap-4",
  field: "flex flex-col gap-1.5",
  label: "text-sm font-medium",
  input:
    "min-h-11 rounded-md border border-border bg-surface px-3 py-2 text-sm outline-none focus-visible:border-accent focus-visible:ring-2 focus-visible:ring-accent/30",
  error:
    "w-full min-w-0 break-words [overflow-wrap:anywhere] rounded-md border border-danger/40 bg-danger/10 px-3 py-2 text-sm text-danger",
  submit:
    "ui-action min-h-11 rounded-md bg-accent px-3 py-2 text-sm font-medium text-white hover:opacity-90 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:opacity-60",
  ssoSection: "flex min-h-[4.75rem] flex-col gap-3",
  ssoButton:
    "ui-action inline-flex min-h-11 w-full min-w-0 items-center justify-center rounded-md border border-border bg-surface px-3 py-2 text-sm font-medium text-text hover:bg-border/40 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
  ssoLabel: "min-w-0 max-w-full break-words [overflow-wrap:anywhere] text-center",
  ssoPlaceholder: "flex min-h-[4.75rem] flex-col gap-3",
  ssoPlaceholderDivider: "h-4 w-full rounded bg-border/35",
  ssoPlaceholderButton: "min-h-11 w-full rounded-md border border-border/50 bg-surface",
  divider: "flex items-center gap-3 text-xs text-muted",
  dividerLine: "h-px flex-1 bg-border",
} as const;
