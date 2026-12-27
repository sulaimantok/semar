export const removeProviderFormStyles = {
  form: "flex min-w-0 flex-col gap-3 rounded-xl border border-red-700/45 bg-red-50 p-4 text-sm text-red-950 sm:p-5 dark:border-red-400/45 dark:bg-red-950/50 dark:text-red-100",
  title: "min-w-0 text-base font-semibold [overflow-wrap:anywhere]",
  field: "flex min-w-0 flex-col gap-1.5",
  label: "min-w-0 font-medium [overflow-wrap:anywhere]",
  name: "whitespace-pre-wrap font-semibold",
  hint: "min-w-0 text-xs text-red-950 [overflow-wrap:anywhere] dark:text-red-100",
  input:
    "min-h-11 w-full max-w-md rounded-md border border-slate-500 bg-surface px-3 py-2 text-sm text-text outline-none focus-visible:border-red-700 focus-visible:ring-2 focus-visible:ring-red-700/40 dark:border-slate-400 dark:focus-visible:border-red-300 dark:focus-visible:ring-red-300/40",
  actions: "flex flex-wrap items-center gap-2",
  submit:
    "ui-action min-h-11 min-w-0 max-w-full rounded-md border border-red-700 bg-red-700 px-3 py-2 font-medium text-white [overflow-wrap:anywhere] hover:bg-red-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-red-700 disabled:border-border disabled:bg-surface disabled:text-muted dark:border-red-400 dark:bg-red-400 dark:text-slate-950 dark:hover:bg-red-300 dark:focus-visible:outline-red-300 dark:disabled:border-border dark:disabled:bg-surface dark:disabled:text-muted",
  cancel:
    "ui-action min-h-11 rounded-md border border-slate-500 bg-panel px-3 py-2 text-text hover:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent dark:border-slate-400",
} as const;
