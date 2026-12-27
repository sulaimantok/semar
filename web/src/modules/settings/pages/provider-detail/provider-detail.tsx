import { useId, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";

import { useIsAdmin } from "@/modules/auth";
import { cn } from "@/shared/utils/cn";
import { formatAge } from "@/shared/utils/format";

import { ApiErrorAlert } from "../../components/api-error-alert";
import { useDeleteProvider } from "../../hooks/use-settings-mutations";
import { useProvider, useSites, useSyncStatus } from "../../hooks/use-settings-queries";
import type { IDeniedList } from "../../services/settings-service";
import { formatProviderNameForDisplay } from "../../utils/provider-name";

import { ConnectionCard } from "./components/connection-card";
import { CredentialsSection } from "./components/credentials-section";
import { EditProviderForm } from "./components/edit-provider-form";
import { RemoveProviderForm } from "./components/remove-provider-form";
import { providerDetailStyles as styles } from "./provider-detail.styles";

const healthDot: Record<string, string> = {
  healthy: styles.dotHealthy,
  degraded: styles.dotDegraded,
  unreachable: styles.dotUnreachable,
};

const deniedListLabel: Record<IDeniedList, string> = {
  hypervisor: "hypervisors",
  hypervisor_capacity: "hypervisor capacity",
  hypervisor_arch: "CPU architecture",
  vm: "VMs",
  image: "images",
  network: "networks",
  volume: "volumes",
  security_group: "security groups",
};

export function ProviderDetailPage() {
  const { providerId = "" } = useParams();
  const isAdmin = useIsAdmin();
  const [editing, setEditing] = useState(false);
  const [removing, setRemoving] = useState(false);
  const removeButton = useRef<HTMLButtonElement>(null);
  const removeFormId = useId();
  const remove = useDeleteProvider();
  const navigate = useNavigate();
  const provider = useProvider(providerId);
  const sites = useSites();

  if (provider.isPending) return <p className={styles.muted}>Loading…</p>;
  if (provider.isError) {
    return (
      <div className={styles.section}>
        <Link className={styles.back} to="/settings/providers">
          ← Providers
        </Link>
        <ApiErrorAlert error={provider.error} />
      </div>
    );
  }
  const p = provider.data;

  function cancelRemove() {
    setRemoving(false);
    removeButton.current?.focus();
  }

  function toggleRemove() {
    if (removing) return cancelRemove();
    remove.reset();
    setRemoving(true);
  }

  const site = p.siteId ? (sites.data?.find((s) => s.id === p.siteId)?.name ?? p.siteId) : undefined;
  const displayName = formatProviderNameForDisplay(p.name);

  return (
    <div className={styles.section}>
      <Link className={styles.back} to="/settings/providers">
        ← Providers
      </Link>
      <div className={styles.titleRow}>
        <h2 className={styles.title}>{displayName}</h2>
        {isAdmin && (
          <div className={styles.titleActions}>
            {!editing && (
              <button type="button" className={styles.secondary} onClick={() => setEditing(true)}>
                Edit
              </button>
            )}
            <button
              ref={removeButton}
              type="button"
              className={styles.danger}
              aria-expanded={removing}
              aria-controls={removing ? removeFormId : undefined}
              onClick={toggleRemove}
            >
              Remove provider
            </button>
          </div>
        )}
      </div>

      {isAdmin && removing && (
        <RemoveProviderForm
          key={`remove-${p.id}`}
          id={removeFormId}
          name={p.name}
          isPending={remove.isPending}
          error={remove.error}
          onRemove={() => remove.mutate(p.id, { onSuccess: () => navigate("/settings/providers", { replace: true }) })}
          onCancel={cancelRemove}
        />
      )}
      {isAdmin && editing && <EditProviderForm provider={p} onDone={() => setEditing(false)} />}

      <div className={styles.grid}>
        <section className={styles.card} aria-labelledby="provider-facts">
          <h3 id="provider-facts" className={styles.sectionTitle}>
            Provider
          </h3>
          <dl className={styles.facts}>
            <dt className={styles.factLabel}>ID</dt>
            <dd className={cn(styles.factValue, styles.mono)}>{p.id}</dd>
            <dt className={styles.factLabel}>Type</dt>
            <dd className={styles.factValue}>{p.type}</dd>
            <dt className={styles.factLabel}>Site</dt>
            <dd className={styles.factValue}>{site ?? "—"}</dd>
            <dt className={styles.factLabel}>Region</dt>
            <dd className={styles.factValue}>{p.regionName || "—"}</dd>
            <dt className={styles.factLabel}>Endpoints</dt>
            <dd className={cn(styles.factValue, styles.mono)}>{p.endpoints.join(", ")}</dd>
            <dt className={styles.factLabel}>Fingerprint</dt>
            <dd className={cn(styles.factValue, styles.mono)}>{p.fingerprint}</dd>
            <dt className={styles.factLabel}>TLS pin</dt>
            <dd className={cn(styles.factValue, styles.mono)}>{p.tlsFingerprint || "system CAs"}</dd>
          </dl>
        </section>
        <SyncStatusCard providerId={p.id} site={p.siteId ?? "default"} />
        <ConnectionCard provider={p} canCheck={isAdmin} />
      </div>

      <CredentialsSection key={`credentials-${p.id}`} provider={p} enabled={isAdmin} />
    </div>
  );
}

function SyncStatusCard({ providerId, site }: { providerId: string; site: string }) {
  const status = useSyncStatus(providerId);
  return (
    <section className={styles.card} aria-labelledby="provider-sync">
      <h3 id="provider-sync" className={styles.sectionTitle}>
        Inventory sync
      </h3>
      {status.isPending && (
        <div className={styles.skeletonRows} role="status" aria-busy="true" aria-label="Loading sync status">
          <div className={cn(styles.skeletonRow, "w-24")} />
          <div className={cn(styles.skeletonRow, "w-36")} />
          <div className={cn(styles.skeletonRow, "w-32")} />
        </div>
      )}
      {status.isError && <ApiErrorAlert error={status.error} />}
      {status.data === null && (
        <p className={styles.muted}>
          Not synced yet. A semar-worker serving site <span className={styles.mono}>{site}</span> (
          <span className={styles.mono}>SEMAR_SITE_ID</span>) runs the first sync within one sync interval; if none is
          running, this provider is never synced.
        </p>
      )}
      {status.data && (
        <dl className={styles.facts}>
          <dt className={styles.factLabel}>Status</dt>
          <dd className={styles.status} role="status">
            <span className={cn(styles.dot, healthDot[status.data.status])} aria-hidden="true" />
            {status.data.status}
          </dd>
          <dt className={styles.factLabel}>Last success</dt>
          <dd className={styles.factValue}>
            {status.data.lastSuccessAt ? formatAge(status.data.lastSuccessAt) : "never"}
          </dd>
          <dt className={styles.factLabel}>Last attempt</dt>
          <dd className={styles.factValue}>{formatAge(status.data.lastAttemptAt)}</dd>
          <dt className={styles.factLabel}>Failures</dt>
          <dd className={styles.factValue}>{status.data.consecutiveFailures}</dd>
          {status.data.deniedLists.length > 0 && (
            <>
              <dt className={styles.factLabel}>Access refused</dt>
              <dd className={styles.refused}>
                {status.data.deniedLists.map((l) => deniedListLabel[l]).join(", ")}. SEMAR keeps their last known state.
              </dd>
            </>
          )}
          {status.data.lastError && (
            <>
              <dt className={styles.factLabel}>Last error</dt>
              <dd className={styles.errorText}>{status.data.lastError}</dd>
            </>
          )}
        </dl>
      )}
    </section>
  );
}
