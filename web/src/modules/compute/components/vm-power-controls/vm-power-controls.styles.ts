export const vmPowerControlsStyles = {
  section: "flex flex-col gap-3 rounded-xl border border-border bg-panel p-4 sm:p-5",
  header: "flex flex-wrap items-center justify-between gap-2",
  title: "text-xs font-medium uppercase tracking-wider text-muted",
  actions: "flex flex-wrap items-center gap-2.5",
  buttonBase:
    "inline-flex min-h-11 min-w-[5.5rem] cursor-pointer items-center justify-center rounded-md border px-4 py-2 text-sm font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:cursor-not-allowed disabled:border-border disabled:bg-surface disabled:text-muted disabled:opacity-65",
  startButton: "border-accent bg-accent text-white hover:opacity-90 dark:text-slate-950",
  stopButton:
    "border-red-700/80 bg-panel text-red-800 hover:bg-red-50 focus-visible:outline-red-700 dark:border-red-400/80 dark:text-red-200 dark:hover:bg-red-950/60 dark:focus-visible:outline-red-300",
  rebootButton: "border-slate-500 bg-panel text-text hover:bg-surface dark:border-slate-400",
  unavailableBanner:
    "rounded-md border border-amber-700/40 bg-amber-50 px-3 py-2 text-sm text-amber-950 dark:border-amber-400/40 dark:bg-amber-950/40 dark:text-amber-100",
  successBanner:
    "flex flex-wrap items-center justify-between gap-3 rounded-md border border-emerald-700/40 bg-emerald-50 px-3 py-2 text-sm text-emerald-950 focus:outline-none dark:border-emerald-400/40 dark:bg-emerald-950/50 dark:text-emerald-100",
  dismissButton:
    "inline-flex min-h-11 cursor-pointer items-center justify-center rounded px-3 py-2 text-xs font-medium underline underline-offset-2 hover:bg-emerald-900/10 focus-visible:outline-2 focus-visible:outline-accent dark:hover:bg-emerald-100/10",
  errorBanner:
    "flex flex-col gap-1 rounded-md border border-red-700/45 bg-red-50 px-3 py-2 text-sm text-red-900 focus:outline-none dark:border-red-400/45 dark:bg-red-950/50 dark:text-red-100",
  requestId: "font-mono text-xs",
  backdrop: "fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4",
  dialog:
    "flex w-full max-w-md flex-col gap-4 rounded-xl border border-border bg-panel p-5 shadow-xl focus:outline-none",
  dialogTitle: "text-base font-semibold text-text",
  dialogDescription: "text-sm text-text",
  dialogActions: "flex flex-wrap-reverse items-center justify-end gap-2.5",
  cancelButton: "border-slate-500 bg-panel text-text hover:bg-surface dark:border-slate-400",
  confirmStopButton:
    "border-red-700 bg-red-700 text-white hover:bg-red-800 focus-visible:outline-red-700 dark:border-red-400 dark:bg-red-400 dark:text-slate-950 dark:hover:bg-red-300 dark:focus-visible:outline-red-300",
  confirmRebootButton: "border-accent bg-accent text-white hover:opacity-90 dark:text-slate-950",
} as const;
