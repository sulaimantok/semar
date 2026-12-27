import { AlertTriangle } from "lucide-react";
import { Link } from "react-router";

import { useGlobalFilter } from "@/modules/global-filter";
import { cn } from "@/shared/utils/cn";
import { formatMemoryMiB } from "@/shared/utils/format";

import { useCapacity } from "../../hooks/use-capacity";
import type { ICountByKey } from "../../services/compute-service";

import { capacityOverviewStyles as styles } from "./capacity-overview.styles";

function percent(used: number, total: number): number {
  return total > 0 ? Math.min(100, Math.round((used / total) * 100)) : 0;
}

function errorVmsHref(siteId?: string, projectId?: string): string {
  const params = new URLSearchParams({ status: "error" });
  if (siteId) params.set("siteId", siteId);
  if (projectId) params.set("projectId", projectId);
  return `/compute?${params.toString()}`;
}

function Breakdown({
  label,
  counts,
  errorHref,
}: {
  label: string;
  counts: ICountByKey[];
  errorHref?: string;
}) {
  if (counts.length === 0) return null;
  return (
    <ul className={styles.breakdown} aria-label={label}>
      {counts.map((c) => {
        const isErrorLink = !!errorHref && c.key === "error" && c.count > 0;
        return (
          <li key={c.key} className={isErrorLink ? undefined : styles.chip}>
            {isErrorLink ? (
              <Link className={cn(styles.chip, styles.chipError, styles.chipLink)} to={errorHref}>
                {c.key} · {c.count}
              </Link>
            ) : (
              `${c.key} · ${c.count}`
            )}
          </li>
        );
      })}
    </ul>
  );
}

interface IMeterProps {
  label: string;
  /** Undefined when the provider does not reveal its capacity. */
  used?: number;
  total?: number;
  format: (n: number) => string;
}

function Meter({ label, used, total, format }: IMeterProps) {
  if (used === undefined || total === undefined) {
    return (
      <div className={styles.meterLabel}>
        <span>{label}</span>
        <span className={styles.hint}>Unknown</span>
      </div>
    );
  }
  const pct = percent(used, total);
  return (
    <div className={styles.meterRow}>
      <div className={styles.meterLabel}>
        <span>{label}</span>
        <span className={styles.hint}>
          {format(used)} / {format(total)} ({pct}%)
        </span>
      </div>
      <progress className={styles.meter} aria-label={`${label} used`} value={pct} max={100} />
    </div>
  );
}

/**
 * Capacity Overview: totals over the VMs the signed-in user may see. The API
 * applies the same scoping as the VM list, so a project viewer only ever
 * sees their projects; physical capacity is shown to global roles only.
 */
export function CapacityOverview() {
  const { siteId, projectId, isActive } = useGlobalFilter();
  const { data, isPending, isError } = useCapacity({ siteId, projectId });
  const hasData = !!data && (data.vms.total > 0 || data.vms.incomplete || !!data.hypervisors?.total || !!data.hypervisors?.incomplete);
  // A provider refused its VM list and no VM is known: 0 would be a guess.
  const vmsUnknown = !!data && data.vms.incomplete && data.vms.total === 0;
  const errorCount = data?.vms.byStatus.find((s) => s.key === "error")?.count ?? 0;
  const errorHref = errorVmsHref(siteId, projectId);

  return (
    <section className={styles.section} aria-labelledby="capacity-title">
      <header className={styles.heading}>
        <h2 id="capacity-title" className={styles.title}>
          Capacity
        </h2>
        <p className={styles.subtitle}>
          {isActive ? "Within the global filter." : "Across the providers and projects you can see."}
        </p>
      </header>

      {isError && (
        <p className={styles.error} role="alert">
          Could not load capacity.
        </p>
      )}
      {isPending && (
        <div className={styles.grid} role="status" aria-busy="true" aria-label="Loading capacity">
          {[0, 1, 2].map((idx) => (
            <div key={idx} className={styles.skeletonCard} aria-hidden="true">
              <div className={styles.skeletonTitle} />
              <div className={styles.skeletonStat} />
              <div className={styles.skeletonLine} />
            </div>
          ))}
        </div>
      )}

      {data && !hasData && (
        <p className={styles.empty}>
          No inventory yet. Capacity appears after a provider is registered and its first sync completes.
        </p>
      )}

      {data && hasData && (
        <>
          {errorCount > 0 && (
            <div className={styles.attentionBanner} role="status">
              <div className={styles.attentionContent}>
                <AlertTriangle className={styles.attentionIcon} aria-hidden="true" />
                <span className={styles.attentionText}>
                  {errorCount} virtual {errorCount === 1 ? "machine is" : "machines are"} in error state.
                </span>
              </div>
              <Link className={styles.attentionLink} to={errorHref}>
                View error VMs
              </Link>
            </div>
          )}
          <div className={styles.grid}>
          <article className={styles.card} aria-labelledby="capacity-vms">
            <h3 id="capacity-vms" className={styles.cardTitle}>
              Virtual machines
            </h3>
            <p className={styles.stat}>{vmsUnknown ? "Unknown" : data.vms.total}</p>
            <Breakdown label="VMs by status" counts={data.vms.byStatus} errorHref={errorHref} />
            <Breakdown label="VMs by architecture" counts={data.vms.byArch} />
            {data.vms.incomplete && <p className={styles.hint}>Incomplete: a provider refused access to its VM list.</p>}
          </article>

          <article className={styles.card} aria-labelledby="capacity-allocated">
            <h3 id="capacity-allocated" className={styles.cardTitle}>
              Allocated to VMs
            </h3>
            {vmsUnknown ? (
              <p className={styles.stat}>Unknown</p>
            ) : (
              <>
                <p className={styles.stat}>
                  {data.vms.vcpus}
                  <span className={styles.statUnit}>vCPU</span>
                </p>
                <p className={styles.hint}>{formatMemoryMiB(data.vms.memoryMiB)} memory</p>
              </>
            )}
          </article>

          {data.hypervisors && (
            <article className={styles.card} aria-labelledby="capacity-physical">
              <h3 id="capacity-physical" className={styles.cardTitle}>
                Hypervisors
              </h3>
              <p className={styles.stat}>
                {data.hypervisors.incomplete && data.hypervisors.total === 0 ? "Unknown" : data.hypervisors.total}
              </p>
              <Meter label="vCPU" used={data.hypervisors.vcpusUsed} total={data.hypervisors.vcpus} format={String} />
              <Meter
                label="Memory"
                used={data.hypervisors.memoryMiBUsed}
                total={data.hypervisors.memoryMiB}
                format={formatMemoryMiB}
              />
              <Breakdown label="Hypervisors by architecture" counts={data.hypervisors.byArch} />
              {data.hypervisors.incomplete && (
                <p className={styles.hint}>Incomplete: a provider refused access to its hypervisors or their capacity.</p>
              )}
            </article>
          )}
          </div>
        </>
      )}
    </section>
  );
}
