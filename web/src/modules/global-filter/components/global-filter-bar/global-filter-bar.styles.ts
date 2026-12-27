export const globalFilterBarStyles = {
  root: "flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-border bg-panel px-4 py-2 md:px-8",
  field: "flex min-w-0 max-w-full items-center gap-2",
  label: "inline-flex shrink-0 items-center gap-1.5 text-xs font-medium uppercase tracking-wider text-muted",
  labelIcon: "size-3.5 shrink-0",
  select:
    "min-h-11 max-w-full min-w-0 rounded-md border border-border bg-surface px-2.5 py-1.5 text-sm focus-visible:outline-2 focus-visible:outline-accent",
  selectActive: "border-accent text-accent-hover",
  statusSlot: "flex min-h-11 min-w-[10.5rem] items-center gap-2",
  active: "inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-full bg-accent/10 px-2.5 py-1 text-xs font-medium text-accent-hover",
  dot: "size-1.5 shrink-0 rounded-full bg-accent-hover",
  reset:
    "ui-action inline-flex min-h-11 shrink-0 items-center rounded-md px-3 py-1.5 text-sm text-muted hover:bg-surface hover:text-text focus-visible:outline-2 focus-visible:outline-accent",
} as const;
