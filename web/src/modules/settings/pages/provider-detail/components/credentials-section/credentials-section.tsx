import { ChevronDown, ChevronUp } from "lucide-react";
import { Fragment, useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent } from "react";

import { useMediaQuery } from "@/shared/hooks/use-media-query";
import { cn } from "@/shared/utils/cn";
import { formatAge } from "@/shared/utils/format";

import { ApiErrorAlert } from "../../../../components/api-error-alert";
import { FormField } from "../../../../components/form-field";
import { CREDENTIAL_PURPOSES, SECRET_FIELDS } from "../../../../constants/settings";
import { useDeleteCredential, usePutCredential } from "../../../../hooks/use-settings-mutations";
import { useCredentials } from "../../../../hooks/use-settings-queries";
import type { ICredential, ICredentialPurpose, IProvider } from "../../../../services/settings-service";
import { formatProviderNameForDisplay } from "../../../../utils/provider-name";

import { credentialsSectionStyles as styles } from "./credentials-section.styles";

export interface ICredentialsSectionProps {
  provider: IProvider;
  /** Credentials are admin-only; others see a note instead of a 403. */
  enabled: boolean;
}

function credentialKey(cred: Pick<ICredential, "purpose" | "scope">): string {
  return `${cred.purpose}:${cred.scope}`;
}

function deleteImpact(purpose: ICredentialPurpose): string {
  if (purpose === "discovery") {
    return "Deleting this discovery credential stops future inventory syncs for this provider until a replacement is stored.";
  }
  if (purpose === "mutate") {
    return "Deleting this mutate credential stops VM lifecycle operations for this scope until a replacement is stored.";
  }
  if (purpose === "capi") {
    return "Deleting this Cluster API credential stops Cluster API operations for this scope until a replacement is stored.";
  }
  return "Deleting this cluster credential stops operations that rely on it for this scope until a replacement is stored.";
}

export function CredentialsSection({ provider, enabled }: ICredentialsSectionProps) {
  const credentials = useCredentials(provider.id, enabled);
  const del = useDeleteCredential(provider.id);
  const rows = credentials.data ?? [];
  const isMobile = useMediaQuery("(max-width: 767px)");

  const [confirmTarget, setConfirmTarget] = useState<ICredential | null>(null);
  const [expandedIds, setExpandedIds] = useState<ReadonlySet<string>>(() => new Set());
  const [deletedNotice, setDeletedNotice] = useState<{ providerId: string; message: string } | null>(null);
  const [deleteError, setDeleteError] = useState<{ providerId: string; error: unknown } | null>(null);
  const [pendingProviderId, setPendingProviderId] = useState<string | null>(null);

  const triggerButtonsRef = useRef<Map<string, HTMLButtonElement>>(new Map());
  const sectionTitleRef = useRef<HTMLHeadingElement>(null);
  const providerIdRef = useRef(provider.id);
  providerIdRef.current = provider.id;
  const mountedRef = useRef(true);
  const resetDeleteRef = useRef(del.reset);
  resetDeleteRef.current = del.reset;

  const isPendingForCurrentProvider = del.isPending && pendingProviderId === provider.id;
  const visibleDeleteError = deleteError?.providerId === provider.id ? deleteError.error : null;
  const visibleDeletedNotice = deletedNotice?.providerId === provider.id ? deletedNotice.message : null;

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    setConfirmTarget(null);
    setExpandedIds(new Set());
    setDeletedNotice(null);
    setDeleteError(null);
    setPendingProviderId(null);
    triggerButtonsRef.current.clear();
    resetDeleteRef.current();
  }, [provider.id]);

  function setTriggerRef(id: string, el: HTMLButtonElement | null) {
    if (el) triggerButtonsRef.current.set(id, el);
    else triggerButtonsRef.current.delete(id);
  }

  function closeConfirmation(restoreId?: string) {
    if (isPendingForCurrentProvider) return;
    setConfirmTarget(null);
    setDeleteError(null);
    del.reset();
    if (restoreId) {
      const btn = triggerButtonsRef.current.get(restoreId);
      if (btn && btn.isConnected && !btn.disabled) {
        btn.focus();
      } else {
        sectionTitleRef.current?.focus();
      }
    }
  }

  function toggleDeleteConfirmation(cred: ICredential) {
    if (isPendingForCurrentProvider) return;
    if (confirmTarget?.id === cred.id) {
      closeConfirmation(cred.id);
      return;
    }
    del.reset();
    setDeleteError(null);
    setDeletedNotice(null);
    setConfirmTarget(cred);
  }

  function submitDelete(target: ICredential) {
    if (isPendingForCurrentProvider) return;
    const submittedProviderId = provider.id;
    const key = credentialKey(target);
    setDeleteError(null);
    setPendingProviderId(submittedProviderId);
    del.mutate(
      { purpose: target.purpose, scope: target.scope },
      {
        onSuccess: () => {
          if (!mountedRef.current || providerIdRef.current !== submittedProviderId) return;
          triggerButtonsRef.current.delete(target.id);
          setPendingProviderId(null);
          setDeleteError(null);
          setConfirmTarget(null);
          setDeletedNotice({ providerId: submittedProviderId, message: `Deleted ${key} credential.` });
          sectionTitleRef.current?.focus();
        },
        onError: (err) => {
          if (!mountedRef.current || providerIdRef.current !== submittedProviderId) return;
          setPendingProviderId(null);
          setDeleteError({ providerId: submittedProviderId, error: err });
        },
      },
    );
  }

  function toggleDetails(id: string) {
    setExpandedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  return (
    <section className={styles.section} aria-labelledby="credentials-title">
      <header>
        <h3 ref={sectionTitleRef} id="credentials-title" tabIndex={-1} className={styles.sectionTitleFocus}>
          Credentials
        </h3>
        <p className={styles.sectionHint}>
          Write-only: secrets are sealed with envelope encryption and are never shown again.
        </p>
      </header>

      {!enabled ? (
        <p className={styles.empty}>Only global admins can view or manage credentials.</p>
      ) : (
        <>
          {credentials.isError && <ApiErrorAlert error={credentials.error} />}
          {visibleDeletedNotice && (
            <p className={styles.success} role="status">
              {visibleDeletedNotice}
            </p>
          )}
          {credentials.isPending ? (
            <p className={styles.muted}>Loading…</p>
          ) : rows.length === 0 ? (
            <p className={styles.empty}>
              No credentials stored. OpenStack and Proxmox providers need a discovery credential for inventory sync.
            </p>
          ) : isMobile ? (
            <ul className={styles.mobileList} aria-label="Stored credentials">
              {rows.map((c) => {
                const isExpanded = expandedIds.has(c.id);
                const isConfirming = confirmTarget?.id === c.id;
                const encodedId = encodeURIComponent(c.id);
                const detailsId = `credential-details-${encodedId}`;
                const formId = `credential-delete-${encodedId}`;
                const rotatedText = formatAge(c.rotatedAt);
                const expiresText = c.expiresAt ? new Date(c.expiresAt).toLocaleDateString() : "—";
                return (
                  <li key={c.id} className={styles.mobileCard}>
                    <div className={styles.mobileCardHead}>
                      <div className={styles.mobileCardMeta}>
                        <span className={styles.mobilePurpose}>{c.purpose}</span>
                        <span className={styles.mobileScope}>{c.scope}</span>
                      </div>
                      <button
                        ref={(el) => setTriggerRef(c.id, el)}
                        type="button"
                        className={styles.danger}
                        disabled={isPendingForCurrentProvider}
                        aria-expanded={isConfirming}
                        aria-controls={isConfirming ? formId : undefined}
                        aria-label={`Delete ${c.purpose} credential for ${c.scope}`}
                        onClick={() => toggleDeleteConfirmation(c)}
                      >
                        Delete
                      </button>
                    </div>
                    <button
                      type="button"
                      className={styles.detailsButton}
                      aria-expanded={isExpanded}
                      aria-controls={isExpanded ? detailsId : undefined}
                      aria-label={`${isExpanded ? "Hide" : "Show"} details for ${c.purpose} credential ${c.scope}`}
                      onClick={() => toggleDetails(c.id)}
                    >
                      Details
                      {isExpanded ? (
                        <ChevronUp className={styles.detailsIcon} aria-hidden="true" />
                      ) : (
                        <ChevronDown className={styles.detailsIcon} aria-hidden="true" />
                      )}
                    </button>
                    {isExpanded && (
                      <dl id={detailsId} className={styles.mobileDetailsList}>
                        <div className={styles.mobileDetailsRow}>
                          <dt className={styles.mobileDetailsLabel}>Owner</dt>
                          <dd className={styles.mobileDetailsValue}>{c.owner || "—"}</dd>
                        </div>
                        <div className={styles.mobileDetailsRow}>
                          <dt className={styles.mobileDetailsLabel}>Rotated</dt>
                          <dd className={cn(styles.mobileDetailsValue, styles.numeric)} title={c.rotatedAt}>
                            {rotatedText}
                          </dd>
                        </div>
                        <div className={styles.mobileDetailsRow}>
                          <dt className={styles.mobileDetailsLabel}>Expires</dt>
                          <dd className={cn(styles.mobileDetailsValue, styles.numeric)}>{expiresText}</dd>
                        </div>
                      </dl>
                    )}
                    {isConfirming && (
                      <RemoveCredentialForm
                        id={formId}
                        provider={provider}
                        credential={c}
                        isPending={isPendingForCurrentProvider}
                        error={visibleDeleteError}
                        onRemove={() => submitDelete(c)}
                        onCancel={() => closeConfirmation(c.id)}
                      />
                    )}
                  </li>
                );
              })}
            </ul>
          ) : (
            <div className={styles.tableWrap}>
              <table className={styles.table}>
                <thead>
                  <tr>
                    <th className={styles.th}>Purpose</th>
                    <th className={styles.th}>Scope</th>
                    <th className={styles.th}>Owner</th>
                    <th className={styles.th}>Rotated</th>
                    <th className={styles.th}>Expires</th>
                    <th className={styles.th}>
                      <span className={styles.srOnly}>Actions</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((c) => {
                    const isConfirming = confirmTarget?.id === c.id;
                    const formId = `credential-delete-${encodeURIComponent(c.id)}`;
                    const rotatedText = formatAge(c.rotatedAt);
                    const expiresText = c.expiresAt ? new Date(c.expiresAt).toLocaleDateString() : "—";
                    return (
                      <Fragment key={c.id}>
                        <tr className={styles.tbodyRow}>
                          <td className={styles.td}>{c.purpose}</td>
                          <td className={cn(styles.td, styles.mono)}>{c.scope}</td>
                          <td className={styles.td}>{c.owner || "—"}</td>
                          <td className={cn(styles.td, styles.numeric)} title={c.rotatedAt}>
                            {rotatedText}
                          </td>
                          <td className={cn(styles.td, styles.numeric)}>{expiresText}</td>
                          <td className={cn(styles.td, styles.rowActions)}>
                            <button
                              ref={(el) => setTriggerRef(c.id, el)}
                              type="button"
                              className={styles.danger}
                              disabled={isPendingForCurrentProvider}
                              aria-expanded={isConfirming}
                              aria-controls={isConfirming ? formId : undefined}
                              aria-label={`Delete ${c.purpose} credential for ${c.scope}`}
                              onClick={() => toggleDeleteConfirmation(c)}
                            >
                              Delete
                            </button>
                          </td>
                        </tr>
                        {isConfirming && (
                          <tr className={styles.confirmRow}>
                            <td colSpan={6} className={styles.confirmCell}>
                              <RemoveCredentialForm
                                id={formId}
                                provider={provider}
                                credential={c}
                                isPending={isPendingForCurrentProvider}
                                error={visibleDeleteError}
                                onRemove={() => submitDelete(c)}
                                onCancel={() => closeConfirmation(c.id)}
                              />
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
          <PutCredentialForm provider={provider} />
        </>
      )}
    </section>
  );
}

interface IRemoveCredentialFormProps {
  id: string;
  provider: IProvider;
  credential: ICredential;
  isPending: boolean;
  error: unknown;
  onRemove: () => void;
  onCancel: () => void;
}

/**
 * Inline danger box following DESIGN.md section 5 for non-recoverable
 * credential deletion. Never holds or displays any secret value.
 */
function RemoveCredentialForm({
  id,
  provider,
  credential,
  isPending,
  error,
  onRemove,
  onCancel,
}: IRemoveCredentialFormProps) {
  const targetKey = credentialKey(credential);
  const [typed, setTyped] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const titleId = useId();
  const warningId = useId();
  const inputId = useId();
  const matches = typed === targetKey;
  const providerName = formatProviderNameForDisplay(provider.name);
  const showProviderId = provider.id !== provider.name;

  useEffect(() => {
    inputRef.current?.focus();
  }, [error]);

  function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (matches && !isPending) onRemove();
  }

  function onKeyDown(e: KeyboardEvent) {
    if (e.key !== "Escape") return;
    if (isPending) {
      e.preventDefault();
      return;
    }
    e.preventDefault();
    onCancel();
  }

  return (
    <form
      id={id}
      className={styles.dangerBox}
      aria-labelledby={titleId}
      aria-busy={isPending}
      onSubmit={onSubmit}
      onKeyDown={onKeyDown}
    >
      <h4 id={titleId} className={styles.dangerBoxTitle}>
        Delete {targetKey} credential from {providerName}
        {showProviderId && <span className={styles.providerIdTag}>{provider.id}</span>}
      </h4>
      <p id={warningId} className={styles.dangerBoxText}>
        {deleteImpact(credential.purpose)} Secrets are write-only and cannot be recovered after deletion.
      </p>
      <dl className={styles.dangerMeta} aria-label="Credential target">
        <div className={styles.dangerMetaRow}>
          <dt className={styles.dangerMetaLabel}>Provider</dt>
          <dd className={styles.dangerMetaValue}>
            <span>{providerName}</span>
            {showProviderId && <span className={styles.providerIdTag}>{provider.id}</span>}
          </dd>
        </div>
        <div className={styles.dangerMetaRow}>
          <dt className={styles.dangerMetaLabel}>Purpose</dt>
          <dd className={styles.dangerMetaValue}>{credential.purpose}</dd>
        </div>
        <div className={styles.dangerMetaRow}>
          <dt className={styles.dangerMetaLabel}>Scope</dt>
          <dd className={cn(styles.dangerMetaValue, styles.dangerMetaMono)}>{credential.scope}</dd>
        </div>
      </dl>
      <div className={styles.dangerField}>
        <label htmlFor={inputId} className={styles.dangerLabel}>
          Type <span className={styles.dangerTarget}>{targetKey}</span> to continue
        </label>
        <input
          ref={inputRef}
          id={inputId}
          className={styles.dangerInput}
          value={typed}
          onChange={(e) => setTyped(e.target.value)}
          aria-describedby={warningId}
          autoComplete="off"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
        />
      </div>
      <ApiErrorAlert error={error} variant="onDanger" />
      <div className={styles.dangerActions}>
        <button type="submit" className={styles.dangerSubmit} disabled={!matches || isPending}>
          {isPending ? "Deleting…" : `Delete ${targetKey}`}
        </button>
        <button
          type="button"
          className={styles.dangerCancel}
          disabled={isPending}
          onClick={() => {
            if (!isPending) onCancel();
          }}
        >
          Cancel
        </button>
      </div>
    </form>
  );
}

function emptySecret(provider: IProvider): Record<string, string> {
  return Object.fromEntries(SECRET_FIELDS[provider.type].map((f) => [f, ""]));
}

function PutCredentialForm({ provider }: { provider: IProvider }) {
  const put = usePutCredential(provider.id);
  const [purpose, setPurpose] = useState<ICredentialPurpose>("discovery");
  const [scope, setScope] = useState("provider");
  const [owner, setOwner] = useState("");
  const [expires, setExpires] = useState("");
  const [secret, setSecret] = useState<Record<string, string>>(() => emptySecret(provider));
  const meta = CREDENTIAL_PURPOSES.find((p) => p.value === purpose)!;

  const onPurpose = (value: ICredentialPurpose) => {
    setPurpose(value);
    setScope(CREDENTIAL_PURPOSES.find((p) => p.value === value)?.fixedScope ?? "");
  };

  const onSubmit = (e: FormEvent) => {
    e.preventDefault();
    put.mutate(
      {
        purpose,
        scope,
        owner: owner || undefined,
        expiresAt: expires ? new Date(`${expires}T00:00:00Z`).toISOString() : undefined,
        secret,
      },
      // Drop the secret from memory as soon as the server has it.
      { onSettled: () => setSecret(emptySecret(provider)) },
    );
  };

  return (
    <form className={styles.card} onSubmit={onSubmit} aria-labelledby="put-credential-title" autoComplete="off">
      <h4 id="put-credential-title" className={styles.sectionTitle}>
        Store or replace a credential
      </h4>
      <div className={styles.form}>
        <ApiErrorAlert error={put.error} />
        <FormField label="Purpose">
          <select className={styles.input} value={purpose} onChange={(e) => onPurpose(e.target.value as ICredentialPurpose)}>
            {CREDENTIAL_PURPOSES.map((p) => (
              <option key={p.value} value={p.value}>
                {p.label}
              </option>
            ))}
          </select>
        </FormField>
        <FormField label="Scope" hint={`Allowed: ${meta.scopeHint}`}>
          <input
            className={styles.input}
            required
            readOnly={!!meta.fixedScope}
            value={scope}
            onChange={(e) => setScope(e.target.value)}
          />
        </FormField>
        <FormField label="Owner" optional hint="Account that owns the credential at the provider">
          <input className={styles.input} value={owner} onChange={(e) => setOwner(e.target.value)} />
        </FormField>
        <FormField label="Expires" optional>
          <input className={styles.input} type="date" value={expires} onChange={(e) => setExpires(e.target.value)} />
        </FormField>
        <p className={styles.secretLegend}>Secret</p>
        {Object.keys(secret).map((field) => (
          <FormField key={field} label={field} wide>
            <input
              className={styles.input}
              type="password"
              required
              autoComplete="new-password"
              spellCheck={false}
              value={secret[field]}
              onChange={(e) => setSecret((s) => ({ ...s, [field]: e.target.value }))}
            />
          </FormField>
        ))}
        <p className={styles.note}>Storing a credential with the same purpose and scope replaces the existing one.</p>
        <div className={styles.actions}>
          <button type="submit" className={styles.primary} disabled={put.isPending}>
            {put.isPending ? "Storing…" : "Store credential"}
          </button>
          {put.isSuccess && (
            <span className={styles.success} role="status">
              Stored {put.data.purpose} credential for {put.data.scope}.
            </span>
          )}
        </div>
      </div>
    </form>
  );
}
