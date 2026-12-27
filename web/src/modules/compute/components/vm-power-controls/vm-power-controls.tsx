import { useEffect, useId, useRef, useState } from "react";

import { canOperate, useMe } from "@/modules/auth";
import { ApiError } from "@/shared/api-client";
import { cn } from "@/shared/utils/cn";
import { formatAge } from "@/shared/utils/format";

import { useVmPower } from "../../hooks/use-vm-power";
import type { IPowerAction, IResource, IVmPowerResult } from "../../services/compute-service";

import { vmPowerControlsStyles as styles } from "./vm-power-controls.styles";

type IConfirmAction = Extract<IPowerAction, "stop" | "reboot">;

interface IConfirmTarget {
  action: IConfirmAction;
  vmKey: string;
  vmLabel: string;
}

interface IActiveRequest {
  action: IPowerAction;
  vmKey: string;
}

type IFeedback =
  | { kind: "success"; vmKey: string; action: IPowerAction; result: IVmPowerResult }
  | { kind: "error"; vmKey: string; error: unknown };

interface IActionMeta {
  label: string;
  progressLabel: string;
  allowedStatuses: ReadonlySet<string>;
}

const ACTION_META: Record<IPowerAction, IActionMeta> = {
  start: {
    label: "Start",
    progressLabel: "Starting...",
    allowedStatuses: new Set(["stopped", "paused"]),
  },
  stop: {
    label: "Stop",
    progressLabel: "Stopping...",
    allowedStatuses: new Set(["running", "paused"]),
  },
  reboot: {
    label: "Reboot",
    progressLabel: "Rebooting...",
    allowedStatuses: new Set(["running"]),
  },
};

const READY_STATUSES = new Set(["running", "stopped", "paused"]);

const FOCUSABLE_SELECTOR =
  'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

function isActionAllowed(action: IPowerAction, status: string): boolean {
  return ACTION_META[action].allowedStatuses.has(status);
}

function successMessage(action: IPowerAction, result: IVmPowerResult): string {
  if (!result.changed) {
    if (action === "start") return `VM is already ${result.status} (no change)`;
    if (action === "stop") return `VM is already ${result.status} (no change)`;
    return `VM reboot requested (status: ${result.status}, no change)`;
  }
  if (action === "start") return `VM started (status: ${result.status})`;
  if (action === "stop") return `VM stopped (status: ${result.status})`;
  return `VM rebooted (status: ${result.status})`;
}

function errorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.status === 501) {
      return "VM power operations are not enabled for this provider (SEMAR_ENABLE_PROVIDER_POWER=false by default for OpenStack and Proxmox until real lab verification is complete, or the provider does not support power operations).";
    }
    if (err.status === 409) {
      return "This VM is not in a valid state for that action. The VM state may have changed, and the VM details are being refreshed.";
    }
    if (err.status === 403) {
      return "You do not have permission to run power operations on this VM. An Admin or Operator role covering this VM's project or provider is required.";
    }
    if (err.status === 404) {
      return "This virtual machine could not be found or is outside the scope you can access.";
    }
    if (err.status === 422) {
      return err.problem?.detail || "The power request was invalid for this virtual machine.";
    }
    if (err.status === 502 || err.status === 503 || err.status === 504) {
      return err.problem?.detail || "The cloud provider could not complete the power operation right now. Try again shortly.";
    }
    return err.problem?.detail || err.message || "Power operation failed.";
  }
  return "Cannot reach the SEMAR API to execute the power operation.";
}

function confirmCopy(action: IConfirmAction, vmLabel: string): { title: string; description: string; confirmLabel: string } {
  if (action === "stop") {
    return {
      title: `Stop ${vmLabel}?`,
      description: `Stop virtual machine "${vmLabel}". Running processes and guest workloads will be shut down until you start the VM again.`,
      confirmLabel: "Confirm Stop",
    };
  }
  return {
    title: `Reboot ${vmLabel}?`,
    description: `Reboot virtual machine "${vmLabel}". Active sessions and in-progress guest tasks will be interrupted during restart.`,
    confirmLabel: "Confirm Reboot",
  };
}

export interface IVmPowerControlsProps {
  resource: IResource;
  providerName?: string;
  projectName?: string;
}

/**
 * Day-2 VM power controls (`Start`, `Stop`, `Reboot`) for authorized Operators
 * and Admins on non-orphaned VMs.
 */
export function VmPowerControls({ resource, providerName, projectName }: IVmPowerControlsProps) {
  const me = useMe();
  const power = useVmPower();
  const vmKey = `${resource.providerId}:${resource.externalId}`;

  const [confirmTarget, setConfirmTarget] = useState<IConfirmTarget | null>(null);
  const [activeRequest, setActiveRequest] = useState<IActiveRequest | null>(null);
  const [feedback, setFeedback] = useState<IFeedback | null>(null);

  const currentVmKeyRef = useRef(vmKey);
  currentVmKeyRef.current = vmKey;

  const activeConfirm = confirmTarget && confirmTarget.vmKey === vmKey ? confirmTarget : null;
  const visibleFeedback = feedback && feedback.vmKey === vmKey ? feedback : null;
  const isPendingForCurrentVm = power.isPending && activeRequest?.vmKey === vmKey;

  const dialogRef = useRef<HTMLDivElement>(null);
  const cancelButtonRef = useRef<HTMLButtonElement>(null);
  const triggerButtonRef = useRef<HTMLButtonElement | null>(null);
  const feedbackRef = useRef<HTMLDivElement>(null);
  const wasDialogVmKeyRef = useRef<string | null>(null);
  const isPendingRef = useRef(false);
  isPendingRef.current = isPendingForCurrentVm;

  const headingId = useId();
  const dialogTitleId = useId();
  const dialogDescId = useId();

  const allowedByRbac =
    !resource.orphanedAt &&
    canOperate(me.data, { projectId: resource.projectId, providerId: resource.providerId });

  useEffect(() => {
    setConfirmTarget(null);
    setActiveRequest(null);
    setFeedback(null);
    wasDialogVmKeyRef.current = null;
    triggerButtonRef.current = null;
  }, [vmKey]);

  const isDialogOpen = Boolean(activeConfirm);

  useEffect(() => {
    if (!isDialogOpen) return;
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = previousOverflow;
    };
  }, [isDialogOpen]);

  useEffect(() => {
    if (!activeConfirm) {
      if (wasDialogVmKeyRef.current !== null && wasDialogVmKeyRef.current === currentVmKeyRef.current) {
        const trigger = triggerButtonRef.current;
        if (trigger && trigger.isConnected && !trigger.disabled) {
          trigger.focus();
        } else {
          feedbackRef.current?.focus();
        }
      }
      wasDialogVmKeyRef.current = null;
      return;
    }

    wasDialogVmKeyRef.current = activeConfirm.vmKey;
    cancelButtonRef.current?.focus();

    function onKeyDown(e: KeyboardEvent) {
      if (e.key === "Escape") {
        if (!isPendingRef.current) {
          e.preventDefault();
          setConfirmTarget(null);
        }
        return;
      }
      if (e.key !== "Tab") return;

      const dialog = dialogRef.current;
      if (!dialog) return;
      const focusable = Array.from(dialog.querySelectorAll<HTMLElement>(FOCUSABLE_SELECTOR));
      const first = focusable[0];
      const last = focusable[focusable.length - 1];
      if (!first || !last) {
        e.preventDefault();
        dialog.focus();
        return;
      }
      const active = document.activeElement;

      if (e.shiftKey) {
        if (active === first || !dialog.contains(active)) {
          e.preventDefault();
          last.focus();
        }
      } else if (active === last || !dialog.contains(active)) {
        e.preventDefault();
        first.focus();
      }
    }

    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [activeConfirm]);

  if (!allowedByRbac) {
    return null;
  }

  const status = resource.status || "unknown";
  const vmLabel = resource.name || resource.externalId;
  const isUnavailable = !READY_STATUSES.has(status);
  const pendingAction = isPendingForCurrentVm && activeRequest ? activeRequest.action : null;

  function runPowerAction(action: IPowerAction, expectedVmKey?: string) {
    if (expectedVmKey && expectedVmKey !== vmKey) return;
    if (!allowedByRbac || isPendingForCurrentVm || !isActionAllowed(action, status)) return;

    const submitted = {
      providerId: resource.providerId,
      externalId: resource.externalId,
      vmKey,
    };

    setFeedback(null);
    setActiveRequest({ action, vmKey: submitted.vmKey });
    power.mutate(
      { providerId: submitted.providerId, externalId: submitted.externalId, action },
      {
        onSuccess: (result) => {
          if (currentVmKeyRef.current !== submitted.vmKey) return;
          setConfirmTarget(null);
          setActiveRequest(null);
          setFeedback({ kind: "success", vmKey: submitted.vmKey, action, result });
        },
        onError: (err) => {
          if (currentVmKeyRef.current !== submitted.vmKey) return;
          setConfirmTarget(null);
          setActiveRequest(null);
          setFeedback({ kind: "error", vmKey: submitted.vmKey, error: err });
        },
      },
    );
  }

  function openConfirmation(action: IConfirmAction, trigger: HTMLButtonElement) {
    if (!allowedByRbac || isPendingForCurrentVm || !isActionAllowed(action, status)) return;
    triggerButtonRef.current = trigger;
    setFeedback(null);
    setConfirmTarget({ action, vmKey, vmLabel });
  }

  const dialogContent = activeConfirm ? confirmCopy(activeConfirm.action, activeConfirm.vmLabel) : null;
  const scopeProvider = providerName || resource.providerId;
  const showProviderId = Boolean(providerName && providerName !== resource.providerId);
  const scopeProject = projectName || resource.projectId || "unassigned";
  const showProjectId = Boolean(projectName && resource.projectId && projectName !== resource.projectId);
  const requestId =
    visibleFeedback?.kind === "error" && visibleFeedback.error instanceof ApiError
      ? visibleFeedback.error.requestId
      : undefined;

  return (
    <section
      className={styles.section}
      aria-labelledby={headingId}
      aria-busy={isPendingForCurrentVm ? "true" : undefined}
    >
      <div className={styles.header}>
        <h2 id={headingId} className={styles.title}>
          Power controls
        </h2>
      </div>

      <div className={styles.actions}>
        <button
          type="button"
          className={cn(styles.buttonBase, styles.startButton)}
          disabled={isPendingForCurrentVm || !isActionAllowed("start", status)}
          onClick={() => runPowerAction("start")}
        >
          {pendingAction === "start" ? ACTION_META.start.progressLabel : ACTION_META.start.label}
        </button>
        <button
          type="button"
          className={cn(styles.buttonBase, styles.stopButton)}
          disabled={isPendingForCurrentVm || !isActionAllowed("stop", status)}
          onClick={(e) => openConfirmation("stop", e.currentTarget)}
        >
          {ACTION_META.stop.label}
        </button>
        <button
          type="button"
          className={cn(styles.buttonBase, styles.rebootButton)}
          disabled={isPendingForCurrentVm || !isActionAllowed("reboot", status)}
          onClick={(e) => openConfirmation("reboot", e.currentTarget)}
        >
          {ACTION_META.reboot.label}
        </button>
      </div>

      <div className={styles.feedbackSlot}>
        {isUnavailable && (
          <p className={styles.unavailableBanner}>
            Power controls are unavailable while this VM is in the &quot;{status}&quot; state. Start, Stop, and Reboot
            require a running, stopped, or paused state.
          </p>
        )}

        {visibleFeedback?.kind === "success" && (
          <div
            ref={feedbackRef}
            tabIndex={-1}
            className={styles.successBanner}
            role="status"
            aria-live="polite"
          >
            <span className={styles.feedbackText}>{successMessage(visibleFeedback.action, visibleFeedback.result)}</span>
            <button
              type="button"
              className={styles.dismissButton}
              aria-label="Dismiss power status message"
              onClick={() => setFeedback(null)}
            >
              Dismiss
            </button>
          </div>
        )}

        {visibleFeedback?.kind === "error" && (
          <div ref={feedbackRef} tabIndex={-1} className={styles.errorBanner} role="alert">
            <span className={styles.feedbackText}>{errorMessage(visibleFeedback.error)}</span>
            {requestId && <span className={styles.requestId}>Request ID: {requestId}</span>}
          </div>
        )}
      </div>

      {activeConfirm && dialogContent && (
        <div
          className={styles.backdrop}
          onClick={(e) => {
            if (e.target === e.currentTarget && !isPendingForCurrentVm) {
              setConfirmTarget(null);
            }
          }}
        >
          <div
            ref={dialogRef}
            tabIndex={-1}
            className={styles.dialog}
            role="dialog"
            aria-modal="true"
            aria-labelledby={dialogTitleId}
            aria-describedby={dialogDescId}
            aria-busy={isPendingForCurrentVm ? "true" : undefined}
          >
            <h3 id={dialogTitleId} className={styles.dialogTitle}>
              {dialogContent.title}
            </h3>
            <p id={dialogDescId} className={styles.dialogDescription}>
              {dialogContent.description}
            </p>
            <dl className={styles.dialogScope} aria-label="Target scope">
              <div className={styles.dialogScopeRow}>
                <dt className={styles.dialogScopeLabel}>Provider</dt>
                <dd className={styles.dialogScopeValue}>
                  <span>{scopeProvider}</span>
                  {showProviderId && <span className={styles.dialogScopeId}>{resource.providerId}</span>}
                </dd>
              </div>
              <div className={styles.dialogScopeRow}>
                <dt className={styles.dialogScopeLabel}>Project</dt>
                <dd className={styles.dialogScopeValue}>
                  <span>{scopeProject}</span>
                  {showProjectId && <span className={styles.dialogScopeId}>{resource.projectId}</span>}
                </dd>
              </div>
              {resource.externalScope && (
                <div className={styles.dialogScopeRow}>
                  <dt className={styles.dialogScopeLabel}>External scope</dt>
                  <dd className={cn(styles.dialogScopeValue, styles.dialogScopeMono)}>{resource.externalScope}</dd>
                </div>
              )}
              <div className={styles.dialogScopeRow}>
                <dt className={styles.dialogScopeLabel}>VM ID</dt>
                <dd className={cn(styles.dialogScopeValue, styles.dialogScopeMono)}>{resource.externalId}</dd>
              </div>
              <div className={styles.dialogScopeRow}>
                <dt className={styles.dialogScopeLabel}>Last observed</dt>
                <dd className={cn(styles.dialogScopeValue, styles.dialogScopeNumeric)} title={resource.observedAt}>
                  {formatAge(resource.observedAt)}
                </dd>
              </div>
            </dl>
            <div className={styles.dialogActions}>
              <button
                ref={cancelButtonRef}
                type="button"
                className={cn(styles.buttonBase, styles.cancelButton)}
                disabled={isPendingForCurrentVm}
                onClick={() => setConfirmTarget(null)}
              >
                Cancel
              </button>
              <button
                type="button"
                className={cn(
                  styles.buttonBase,
                  activeConfirm.action === "stop" ? styles.confirmStopButton : styles.confirmRebootButton,
                )}
                disabled={isPendingForCurrentVm}
                onClick={() => runPowerAction(activeConfirm.action, activeConfirm.vmKey)}
              >
                {isPendingForCurrentVm ? ACTION_META[activeConfirm.action].progressLabel : dialogContent.confirmLabel}
              </button>
            </div>
          </div>
        </div>
      )}
    </section>
  );
}
