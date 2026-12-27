export const capacityOverviewStyles = {
  section: "flex flex-col gap-4",
  heading: "flex flex-col gap-1",
  title: "text-lg font-semibold tracking-tight",
  subtitle: "text-sm text-muted",
  grid: "grid gap-4 sm:grid-cols-2 lg:grid-cols-3",
  card: "flex min-h-[11.25rem] flex-col gap-3 rounded-xl border border-border bg-panel p-5",
  skeletonCard: "flex min-h-[11.25rem] flex-col gap-3 rounded-xl border border-border bg-panel p-5",
  skeletonTitle: "h-4 w-28 rounded bg-border/60",
  skeletonStat: "h-9 w-20 rounded bg-border/50",
  skeletonLine: "h-4 w-3/4 rounded bg-border/45",
  cardTitle: "text-xs font-medium uppercase tracking-wider text-muted",
  stat: "text-3xl font-semibold tabular-nums",
  statUnit: "ml-1 text-sm font-normal text-muted",
  hint: "text-sm text-muted tabular-nums",
  // Native <progress>, styled through its vendor pseudo-elements.
  meter:
    "h-2 w-full appearance-none overflow-hidden rounded-full bg-border [&::-moz-progress-bar]:bg-accent [&::-webkit-progress-bar]:bg-border [&::-webkit-progress-value]:rounded-full [&::-webkit-progress-value]:bg-accent",
  meterRow: "flex flex-col gap-1.5",
  meterLabel: "flex justify-between gap-2 text-sm tabular-nums",
  attentionBanner:
    "flex flex-wrap items-center justify-between gap-2.5 rounded-xl border border-red-700 bg-red-50 px-4 py-3 text-sm font-medium text-red-900 dark:border-red-400 dark:bg-red-950/50 dark:text-red-100",
  attentionContent: "flex min-w-0 items-center gap-2.5",
  attentionIcon: "size-4 shrink-0",
  attentionText: "min-w-0 break-words [overflow-wrap:anywhere] tabular-nums",
  attentionLink:
    "ui-action inline-flex min-h-11 shrink-0 items-center rounded-md border border-red-700 bg-panel px-3 py-1.5 text-xs font-semibold text-red-900 hover:bg-red-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-red-700 md:min-h-9 dark:border-red-300 dark:bg-red-950 dark:text-red-100 dark:hover:bg-red-900/60 dark:focus-visible:outline-red-300",
  breakdown: "flex flex-wrap items-center gap-2",
  chip: "inline-flex shrink-0 items-center whitespace-nowrap rounded-md border border-border px-2 py-0.5 text-xs tabular-nums",
  chipError:
    "border-red-700 bg-red-50 font-medium text-red-900 dark:border-red-400 dark:bg-red-950/50 dark:text-red-100",
  chipLink:
    "ui-action min-h-11 px-3 hover:bg-red-100 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-red-700 md:min-h-7 md:px-2 dark:hover:bg-red-900/60 dark:focus-visible:outline-red-300",
  error: "text-sm text-danger",
  empty:
    "rounded-xl border border-dashed border-border p-8 text-center text-sm text-muted",
} as const;
