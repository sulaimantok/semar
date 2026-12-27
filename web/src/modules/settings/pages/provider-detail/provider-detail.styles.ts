import { settingsUi } from "../../constants/ui-styles";

export const providerDetailStyles = {
  ...settingsUi,
  back: "inline-flex min-h-11 items-center self-start text-sm text-muted hover:text-text focus-visible:outline-2 focus-visible:outline-accent",
  titleRow: "flex flex-wrap items-center justify-between gap-3",
  titleActions: "flex flex-wrap items-center gap-2",
  title: "min-w-0 text-xl font-semibold tracking-tight [overflow-wrap:anywhere]",
  grid: "grid gap-4 lg:grid-cols-2",
  facts: "grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-sm",
  factLabel: "text-muted",
  factValue: "min-w-0 break-all [overflow-wrap:anywhere]",
  status: "inline-flex items-center gap-1.5 font-medium whitespace-nowrap",
  dot: "size-2 shrink-0 rounded-full",
  dotHealthy: "bg-ok",
  dotDegraded: "bg-warn",
  dotUnreachable: "bg-danger",
  refused: "min-w-0",
  errorText: "min-w-0 break-all [overflow-wrap:anywhere] font-mono text-xs text-danger",
  skeletonRows: "flex flex-col gap-2",
  skeletonRow: "h-4 rounded bg-border/45",
} as const;
