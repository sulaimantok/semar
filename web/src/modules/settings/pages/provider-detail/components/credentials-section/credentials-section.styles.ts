import { settingsUi } from "../../../../constants/ui-styles";

export const credentialsSectionStyles = {
  ...settingsUi,
  sectionTitleFocus:
    "self-start rounded-sm text-lg font-semibold tracking-tight focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent",
  tbodyRow: "last:[&>td]:border-b-0",
  confirmRow: "last:[&>td]:border-b-0",
  confirmCell: "border-b border-border bg-surface/50 p-4",
  numeric: "whitespace-nowrap tabular-nums",
  rowActions: "text-right",
  mobileList: "flex flex-col divide-y divide-border rounded-xl border border-border bg-panel",
  mobileCard: "flex flex-col gap-2.5 p-4",
  mobileCardHead: "flex items-start justify-between gap-3",
  mobileCardMeta: "flex min-w-0 flex-col gap-0.5",
  mobilePurpose: "min-w-0 font-medium break-words [overflow-wrap:anywhere]",
  mobileScope: "min-w-0 font-mono text-xs text-muted break-all",
  detailsButton:
    "ui-action inline-flex min-h-11 self-start items-center gap-1.5 rounded-md border border-slate-500 bg-surface px-3 py-2 text-xs font-medium text-text hover:bg-border/30 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent dark:border-slate-400",
  detailsIcon: "size-3.5 shrink-0",
  mobileDetailsList: "flex flex-col gap-1.5 rounded-lg border border-border bg-surface p-3 text-xs",
  mobileDetailsRow: "grid grid-cols-[5rem_minmax(0,1fr)] items-baseline gap-2",
  mobileDetailsLabel: "text-muted",
  mobileDetailsValue: "min-w-0 break-words [overflow-wrap:anywhere] text-text",
  dangerBox:
    "flex min-w-0 flex-col gap-3 rounded-xl border border-red-700 bg-red-50 p-4 text-sm text-red-950 dark:border-red-400 dark:bg-red-950/50 dark:text-red-100",
  dangerBoxTitle:
    "flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-1 text-base font-semibold [overflow-wrap:anywhere]",
  dangerBoxText: "min-w-0 break-words [overflow-wrap:anywhere]",
  providerIdTag: "rounded bg-panel/80 px-1.5 py-0.5 font-mono text-xs font-normal text-text break-all",
  dangerMeta: "flex flex-col gap-1.5 rounded-lg border border-red-700/40 bg-panel p-3 text-xs text-text dark:border-red-400/40",
  dangerMetaRow: "grid grid-cols-[5.5rem_minmax(0,1fr)] items-baseline gap-2",
  dangerMetaLabel: "text-muted",
  dangerMetaValue: "flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 break-words [overflow-wrap:anywhere]",
  dangerMetaMono: "font-mono break-all",
  dangerField: "flex min-w-0 flex-col gap-1.5",
  dangerLabel: "min-w-0 font-medium [overflow-wrap:anywhere]",
  dangerTarget: "whitespace-pre-wrap font-mono font-semibold break-all",
  dangerInput:
    "min-h-11 w-full max-w-md rounded-md border border-slate-500 bg-surface px-3 py-2 text-sm text-text outline-none focus-visible:border-red-700 focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-red-700 dark:border-slate-400 dark:focus-visible:border-red-300 dark:focus-visible:outline-red-300",
  dangerActions: "flex flex-wrap items-center gap-2",
  dangerSubmit:
    "ui-action min-h-11 min-w-0 max-w-full rounded-md border border-red-700 bg-red-700 px-3 py-2 font-medium text-white [overflow-wrap:anywhere] hover:bg-red-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-red-700 disabled:border-border disabled:bg-surface disabled:text-muted dark:border-red-400 dark:bg-red-400 dark:text-slate-950 dark:hover:bg-red-300 dark:focus-visible:outline-red-300 dark:disabled:border-border dark:disabled:bg-surface dark:disabled:text-muted",
  dangerCancel:
    "ui-action min-h-11 rounded-md border border-slate-500 bg-panel px-3 py-2 text-text hover:bg-surface focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent dark:border-slate-400",
  srOnly: "sr-only",
  secretLegend: "text-sm font-medium sm:col-span-2",
  note: "text-xs text-muted sm:col-span-2",
} as const;
