export const vmPowerControlsStyles = {
  section: "flex flex-col gap-3 rounded-xl border border-border bg-panel p-4 sm:p-5",
  header: "flex flex-wrap items-center justify-between gap-2",
  title: "text-xs font-medium uppercase tracking-wider text-muted",
  actions: "flex flex-wrap items-center gap-2.5",
  buttonBase:
    "ui-action inline-flex min-h-11 min-w-[5.5rem] items-center justify-center rounded-md border px-4 py-2 text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:border-border disabled:bg-surface disabled:text-muted disabled:opacity-65",
  startButton: "border-accent bg-accent text-white hover:opacity-90 dark:text-slate-950",
  stopButton:
    "border-red-700/80 bg-panel text-red-800 hover:bg-red-50 focus-visible:outline-red-700 dark:border-red-400/80 dark:text-red-200 dark:hover:bg-red-950/60 dark:focus-visible:outline-red-300",
  rebootButton: "border-slate-500 bg-panel text-text hover:bg-surface dark:border-slate-400",
  feedbackSlot: "flex min-h-11 flex-col justify-center gap-2",
  unavailableBanner:
    "w-full min-w-0 break-words [overflow-wrap:anywhere] rounded-md border border-amber-700/40 bg-amber-50 px-3 py-2 text-sm text-amber-950 dark:border-amber-400/40 dark:bg-amber-950/40 dark:text-amber-100",
  successBanner:
    "flex w-full min-w-0 flex-wrap items-center justify-between gap-3 rounded-md border border-emerald-700/40 bg-emerald-50 px-3 py-1 text-sm text-emerald-950 focus:outline-none dark:border-emerald-400/40 dark:bg-emerald-950/50 dark:text-emerald-100",
  feedbackText: "min-w-0 break-words [overflow-wrap:anywhere]",
  dismissButton:
    "ui-action inline-flex min-h-11 shrink-0 items-center justify-center rounded px-3 py-2 text-xs font-medium underline underline-offset-2 hover:bg-emerald-900/10 focus-visible:outline-2 focus-visible:outline-accent dark:hover:bg-emerald-100/10",
  errorBanner:
    "flex w-full min-w-0 flex-col gap-1 rounded-md border border-red-700/45 bg-red-50 px-3 py-2 text-sm text-red-900 break-words [overflow-wrap:anywhere] focus:outline-none dark:border-red-400/45 dark:bg-red-950/50 dark:text-red-100",
  requestId: "min-w-0 break-all [overflow-wrap:anywhere] font-mono text-xs",
  backdrop: "ui-modal-backdrop fixed inset-0 z-50 flex items-center justify-center bg-slate-950/60 p-4",
  dialog:
    "ui-modal-panel flex w-full max-w-md flex-col gap-4 rounded-xl border border-border bg-panel p-5 shadow-xl focus:outline-none",
  dialogTitle: "min-w-0 break-words [overflow-wrap:anywhere] text-base font-semibold text-text",
  dialogDescription: "min-w-0 break-words [overflow-wrap:anywhere] text-sm text-text",
  dialogScope: "flex flex-col gap-1.5 rounded-lg border border-border bg-surface p-3 text-xs",
  dialogScopeRow: "grid grid-cols-[6.5rem_minmax(0,1fr)] items-baseline gap-2",
  dialogScopeLabel: "text-muted",
  dialogScopeValue: "flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 break-words [overflow-wrap:anywhere] text-text",
  dialogScopeId: "font-mono text-[11px] text-muted break-all",
  dialogScopeMono: "font-mono break-all",
  dialogScopeNumeric: "tabular-nums",
  dialogActions: "flex flex-wrap-reverse items-center justify-end gap-2.5",
  cancelButton: "border-slate-500 bg-panel text-text hover:bg-surface dark:border-slate-400",
  confirmStopButton:
    "border-red-700 bg-red-700 text-white hover:bg-red-800 focus-visible:outline-red-700 dark:border-red-400 dark:bg-red-400 dark:text-slate-950 dark:hover:bg-red-300 dark:focus-visible:outline-red-300",
  confirmRebootButton: "border-accent bg-accent text-white hover:opacity-90 dark:text-slate-950",
} as const;
