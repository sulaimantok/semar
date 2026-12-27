export const requireAuthStyles = {
  pending: "grid min-h-dvh place-items-center text-sm text-muted",
  failure: "flex flex-col items-center gap-3 px-4 text-center text-text",
  retry:
    "ui-action inline-flex min-h-11 items-center rounded-md border border-slate-500 px-4 text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent dark:border-slate-400",
} as const;
