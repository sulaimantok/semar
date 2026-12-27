export const userMenuStyles = {
  root: "flex flex-col gap-3",
  row: "flex items-center justify-between gap-2 px-2",
  failure:
    "min-w-0 break-words [overflow-wrap:anywhere] rounded-md border border-red-700 bg-red-50 px-3 py-2 text-sm text-red-900 dark:border-red-400 dark:bg-red-950/60 dark:text-red-100",
  notice: "min-w-0 rounded-md border border-border bg-surface px-3 py-2 text-sm text-text",
  requestId: "mt-1 block break-all font-mono text-xs",
  retry:
    "ui-action mt-2 inline-flex min-h-11 items-center rounded-md border border-current px-3 text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent aria-disabled:cursor-not-allowed aria-disabled:opacity-60",
  who: "min-w-0",
  name: "truncate text-sm font-medium",
  role: "truncate text-xs text-muted",
  logout:
    "ui-action inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center rounded-md px-2 py-2 text-xs text-muted hover:bg-surface hover:text-text focus-visible:outline-2 focus-visible:outline-accent disabled:opacity-50",
  logoutIcon: "size-4",
} as const;
