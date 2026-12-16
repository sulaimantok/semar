export const userMenuStyles = {
  root: "flex items-center justify-between gap-2 px-2",
  who: "min-w-0",
  name: "truncate text-sm font-medium",
  role: "truncate text-xs text-muted",
  logout:
    "ui-action inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center rounded-md px-2 py-2 text-xs text-muted hover:bg-surface hover:text-text focus-visible:outline-2 focus-visible:outline-accent disabled:opacity-50",
  logoutIcon: "size-4",
} as const;
