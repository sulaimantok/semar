import { AlertTriangle, ChevronDown, ChevronUp, Search, ShieldAlert, X } from "lucide-react";
import { type ChangeEvent, type FormEvent, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useLocation, useNavigationType, useSearchParams } from "react-router";

import { useGlobalFilter, useProjectOptions, useSiteOptions } from "@/modules/global-filter";
import { ApiError } from "@/shared/api-client";
import { useMediaQuery } from "@/shared/hooks/use-media-query";
import { cn } from "@/shared/utils/cn";
import { formatAge, formatMemoryMiB } from "@/shared/utils/format";

import { useCapacity } from "../../hooks/use-capacity";
import { useProviders } from "../../hooks/use-providers";
import { useVmPages } from "../../hooks/use-vm-pages";
import type { IArch, IResource, IVmStatus } from "../../services/compute-service";
import { vmPath } from "../../utils/vm-path";

import { vmListStyles as styles } from "./vm-list.styles";

const statusDot: Record<string, string> = {
  running: styles.dotRunning,
  stopped: styles.dotStopped,
  paused: styles.dotWarn,
  building: styles.dotWarn,
  error: styles.dotError,
  unknown: styles.dotUnknown,
};

function num(v: unknown): number | undefined {
  return typeof v === "number" ? v : undefined;
}

function ips(v: unknown): string {
  return Array.isArray(v) ? v.filter((x) => typeof x === "string").join(", ") : "";
}

const ARCHES: readonly IArch[] = ["amd64", "arm64", "unknown"];
const VM_STATUSES: readonly IVmStatus[] = ["running", "stopped", "paused", "building", "error", "unknown"];
const SEARCH_DEBOUNCE_MS = 250;
const MAX_SEARCH_LENGTH = 255;

function parseArch(value: string | null): IArch | undefined {
  return value && (ARCHES as readonly string[]).includes(value) ? (value as IArch) : undefined;
}

function parseStatus(value: string | null): IVmStatus | undefined {
  return value && (VM_STATUSES as readonly string[]).includes(value) ? (value as IVmStatus) : undefined;
}

function applyParam(next: URLSearchParams, key: string, value: string | undefined) {
  if (value) next.set(key, value);
  else next.delete(key);
}

/** Counts Unicode code points (matching Go utf8.RuneCountInString), not UTF-16 units. */
function countCodePoints(value: string): number {
  return Array.from(value).length;
}

export function VmListPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const location = useLocation();
  const navigationType = useNavigationType();
  const [expandedKeys, setExpandedKeys] = useState<ReadonlySet<string>>(() => new Set());
  const isMobile = useMediaQuery("(max-width: 767px)");
  const global = useGlobalFilter();
  const providers = useProviders();
  const sites = useSiteOptions();
  const projects = useProjectOptions();

  const urlProviderId = searchParams.get("providerId") || undefined;
  const urlArch = parseArch(searchParams.get("arch"));
  const urlStatus = parseStatus(searchParams.get("status"));
  const urlQRaw = searchParams.get("q") ?? "";
  const urlQ = urlQRaw.trim();
  const urlSiteId = searchParams.get("siteId") || undefined;
  const urlProjectId = searchParams.get("projectId") || undefined;
  const urlHasScope = searchParams.has("siteId") || searchParams.has("projectId");
  const urlSearchTooLong = countCodePoints(urlQ) > MAX_SEARCH_LENGTH;

  const latestSearchRef = useRef<URLSearchParams>(searchParams);
  useEffect(() => {
    latestSearchRef.current = searchParams;
  }, [searchParams]);

  const initializedRef = useRef(false);
  const lastScopeRef = useRef<{ siteId?: string; projectId?: string } | null>(null);
  const pendingUrlScopeRef = useRef<{ siteId?: string; projectId?: string } | null>(null);
  const setGlobal = global.set;
  const resetGlobal = global.reset;

  const updateParams = useCallback(
    (patch: Record<string, string | undefined>, replace = false) => {
      const next = new URLSearchParams(latestSearchRef.current);
      for (const [k, v] of Object.entries(patch)) {
        applyParam(next, k, v);
      }
      latestSearchRef.current = next;
      setSearchParams(next, { replace });
    },
    [setSearchParams],
  );

  // Keep Site/Project synchronized across URL query params (Back/reload/deep links)
  // and GlobalFilterBar. On first mount without URL scope, inherit global scope.
  useEffect(() => {
    if (!initializedRef.current) {
      initializedRef.current = true;
      if (urlHasScope) {
        lastScopeRef.current = { siteId: urlSiteId, projectId: urlProjectId };
        if (global.siteId !== urlSiteId || global.projectId !== urlProjectId) {
          setGlobal({ siteId: urlSiteId, projectId: urlProjectId });
        }
      } else if (global.siteId || global.projectId) {
        const nextScope = { siteId: global.siteId, projectId: global.projectId };
        lastScopeRef.current = nextScope;
        pendingUrlScopeRef.current = nextScope;
        updateParams(nextScope, true);
      } else {
        lastScopeRef.current = {};
      }
      return;
    }

    // Ignore intermediate renders (including StrictMode replays) until our own URL update commits.
    if (pendingUrlScopeRef.current) {
      if (
        pendingUrlScopeRef.current.siteId !== urlSiteId ||
        pendingUrlScopeRef.current.projectId !== urlProjectId
      ) {
        return;
      }
      // Committed: fall through, since the global filter may have changed again meanwhile.
      pendingUrlScopeRef.current = null;
    }

    const prev = lastScopeRef.current;
    const urlChanged = prev !== null && (prev.siteId !== urlSiteId || prev.projectId !== urlProjectId);
    const globalChanged = prev !== null && (prev.siteId !== global.siteId || prev.projectId !== global.projectId);

    if (urlChanged && navigationType === "PUSH" && !urlHasScope && (global.siteId || global.projectId)) {
      // The Compute menu link has no scope; like a first visit, it keeps the global filter.
      const nextScope = { siteId: global.siteId, projectId: global.projectId };
      lastScopeRef.current = nextScope;
      pendingUrlScopeRef.current = nextScope;
      updateParams(nextScope, true);
    } else if (urlChanged) {
      lastScopeRef.current = { siteId: urlSiteId, projectId: urlProjectId };
      if (global.siteId !== urlSiteId || global.projectId !== urlProjectId) {
        setGlobal({ siteId: urlSiteId, projectId: urlProjectId });
      }
    } else if (globalChanged) {
      const nextScope = { siteId: global.siteId, projectId: global.projectId };
      lastScopeRef.current = nextScope;
      pendingUrlScopeRef.current = nextScope;
      updateParams(nextScope, false);
    }
  }, [global.siteId, global.projectId, navigationType, setGlobal, updateParams, urlHasScope, urlProjectId, urlSiteId]);

  const effectiveScope = pendingUrlScopeRef.current
    ? pendingUrlScopeRef.current
    : !initializedRef.current
      ? urlHasScope
        ? { siteId: urlSiteId, projectId: urlProjectId }
        : { siteId: global.siteId, projectId: global.projectId }
      : { siteId: urlSiteId, projectId: urlProjectId };
  const effectiveSiteId = effectiveScope.siteId;
  const effectiveProjectId = effectiveScope.projectId;

  const [searchInput, setSearchInput] = useState(urlQRaw);
  const searchTimerRef = useRef<number | undefined>(undefined);
  const lastUrlQRef = useRef(urlQRaw);
  const lastLocationKeyRef = useRef(location.key);
  const inputTooLong = countCodePoints(searchInput.trim()) > MAX_SEARCH_LENGTH;
  const searchTooLong = urlSearchTooLong || inputTooLong;

  const cancelSearchTimer = useCallback(() => {
    if (searchTimerRef.current !== undefined) {
      window.clearTimeout(searchTimerRef.current);
      searchTimerRef.current = undefined;
    }
  }, []);

  useEffect(() => {
    const popped = location.key !== lastLocationKeyRef.current && navigationType === "POP";
    lastLocationKeyRef.current = location.key;
    if (popped || urlQRaw !== lastUrlQRef.current) {
      lastUrlQRef.current = urlQRaw;
      cancelSearchTimer();
      setSearchInput(urlQRaw);
    }
  }, [cancelSearchTimer, location.key, navigationType, urlQRaw]);

  useEffect(() => cancelSearchTimer, [cancelSearchTimer]);

  const vms = useVmPages(
    {
      providerId: urlProviderId,
      arch: urlArch,
      status: urlStatus,
      q: urlQ || undefined,
      siteId: effectiveSiteId,
      projectId: effectiveProjectId,
    },
    !urlSearchTooLong,
  );
  const capacity = useCapacity({
    providerId: urlProviderId,
    siteId: effectiveSiteId,
    projectId: effectiveProjectId,
  });

  const inventoryIncomplete = !!capacity.data?.vms.incomplete;
  const inventoryUnknown = inventoryIncomplete && (capacity.data?.vms.total ?? 0) === 0;
  const capacityErrorStatus = capacity.error instanceof ApiError ? capacity.error.status : undefined;
  const capacityDenied = capacity.isError && capacityErrorStatus === 403;
  const capacityUnavailable = capacity.isError && capacityErrorStatus !== 403;

  const vmErrorStatus = vms.error instanceof ApiError ? vms.error.status : undefined;
  const isDenied = !searchTooLong && vms.isError && vmErrorStatus === 403;
  const isGenericError = !searchTooLong && vms.isError && vmErrorStatus !== 403;

  const lookups = useMemo(() => {
    const provider = new Map((providers.data ?? []).map((p) => [p.id, p]));
    const site = new Map((sites.data ?? []).map((s) => [s.id, s.name]));
    const project = new Map((projects.data ?? []).map((p) => [p.id, p.name]));
    return { provider, site, project };
  }, [providers.data, sites.data, projects.data]);

  function clearSiteFilter() {
    const nextScope = { siteId: undefined, projectId: effectiveProjectId };
    lastScopeRef.current = nextScope;
    pendingUrlScopeRef.current = nextScope;
    setGlobal({ siteId: undefined });
    updateParams({ siteId: undefined }, false);
  }

  function clearProjectFilter() {
    const nextScope = { siteId: effectiveSiteId, projectId: undefined };
    lastScopeRef.current = nextScope;
    pendingUrlScopeRef.current = nextScope;
    setGlobal({ projectId: undefined });
    updateParams({ projectId: undefined }, false);
  }

  function clearSearchFilter() {
    cancelSearchTimer();
    lastUrlQRef.current = "";
    setSearchInput("");
    updateParams({ q: undefined }, false);
  }

  function clearAllFilters() {
    cancelSearchTimer();
    lastUrlQRef.current = "";
    setSearchInput("");
    lastScopeRef.current = {};
    pendingUrlScopeRef.current = {};
    latestSearchRef.current = new URLSearchParams();
    resetGlobal();
    setSearchParams(new URLSearchParams(), { replace: false });
  }

  function handleSearchChange(e: ChangeEvent<HTMLInputElement>) {
    const next = e.target.value;
    setSearchInput(next);
    cancelSearchTimer();
    const trimmed = next.trim();
    if (countCodePoints(trimmed) > MAX_SEARCH_LENGTH) {
      return;
    }
    searchTimerRef.current = window.setTimeout(() => {
      searchTimerRef.current = undefined;
      const currentQ = (latestSearchRef.current.get("q") ?? "").trim();
      if (trimmed === currentQ) return;
      lastUrlQRef.current = trimmed;
      // Update only q against the latest URL so concurrent filter changes are preserved.
      updateParams({ q: trimmed || undefined }, true);
    }, SEARCH_DEBOUNCE_MS);
  }

  function handleSearchSubmit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    cancelSearchTimer();
    const trimmed = searchInput.trim();
    if (countCodePoints(trimmed) > MAX_SEARCH_LENGTH) {
      return;
    }
    lastUrlQRef.current = trimmed;
    setSearchInput(trimmed);
    updateParams({ q: trimmed || undefined }, false);
  }

  const chips: { key: string; label: string; clear: () => void }[] = [];
  if (effectiveSiteId) {
    chips.push({
      key: "site",
      label: `Site: ${lookups.site.get(effectiveSiteId) ?? effectiveSiteId}`,
      clear: clearSiteFilter,
    });
  }
  if (effectiveProjectId) {
    chips.push({
      key: "project",
      label: `Project: ${lookups.project.get(effectiveProjectId) ?? effectiveProjectId}`,
      clear: clearProjectFilter,
    });
  }
  if (urlProviderId) {
    chips.push({
      key: "provider",
      label: `Provider: ${lookups.provider.get(urlProviderId)?.name ?? urlProviderId}`,
      clear: () => updateParams({ providerId: undefined }, false),
    });
  }
  if (urlStatus) {
    chips.push({
      key: "status",
      label: `Status: ${urlStatus}`,
      clear: () => updateParams({ status: undefined }, false),
    });
  }
  if (urlArch) {
    chips.push({
      key: "arch",
      label: `Arch: ${urlArch}`,
      clear: () => updateParams({ arch: undefined }, false),
    });
  }
  if (urlQ) {
    chips.push({
      key: "search",
      label: `Search: ${urlQ}`,
      clear: clearSearchFilter,
    });
  }

  const rows: IResource[] = !searchTooLong && vms.isSuccess ? vms.data.pages.flatMap((p) => p.items) : [];

  // An empty page proves nothing until the capacity summary says whether the inventory is complete.
  const isPending = !searchTooLong && (vms.isPending || (vms.isSuccess && rows.length === 0 && capacity.isPending));

  function toggleDetails(rowKey: string) {
    setExpandedKeys((prev) => {
      const next = new Set(prev);
      if (next.has(rowKey)) next.delete(rowKey);
      else next.add(rowKey);
      return next;
    });
  }

  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <div className={styles.titleGroup}>
          <h1 className={styles.title}>Virtual machines</h1>
          <p className={styles.subtitle}>Status as of the last provider sync.</p>
        </div>
        <form className={styles.toolbar} role="search" aria-label="Filter virtual machines" onSubmit={handleSearchSubmit}>
          <div className={styles.searchField}>
            <label className={styles.filterLabel} htmlFor="vm-search">
              Search
            </label>
            <div className={styles.searchControl}>
              <Search className={styles.searchIcon} aria-hidden="true" />
              <input
                id="vm-search"
                type="search"
                className={styles.searchInput}
                value={searchInput}
                onChange={handleSearchChange}
                placeholder="Name, external ID, or full IP"
                autoComplete="off"
                spellCheck={false}
              />
              {searchInput.length > 0 && (
                <button
                  type="button"
                  className={styles.searchClear}
                  onClick={clearSearchFilter}
                  aria-label="Clear search"
                >
                  <X className={styles.searchClearIcon} aria-hidden="true" />
                </button>
              )}
            </div>
          </div>
          <div className={styles.filters}>
            <div className={styles.filterField}>
              <label className={styles.filterLabel} htmlFor="vm-status">
                Status
              </label>
              <select
                id="vm-status"
                className={styles.select}
                value={urlStatus ?? ""}
                onChange={(e) => updateParams({ status: e.target.value || undefined }, false)}
              >
                <option value="">All statuses</option>
                {VM_STATUSES.map((st) => (
                  <option key={st} value={st}>
                    {st}
                  </option>
                ))}
              </select>
            </div>
            <div className={styles.filterField}>
              <label className={styles.filterLabel} htmlFor="vm-provider">
                Provider
              </label>
              <select
                id="vm-provider"
                className={styles.select}
                value={urlProviderId ?? ""}
                onChange={(e) => updateParams({ providerId: e.target.value || undefined }, false)}
              >
                <option value="">All providers</option>
                {(providers.data ?? []).map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            </div>
            <div className={styles.filterField}>
              <label className={styles.filterLabel} htmlFor="vm-arch">
                Arch
              </label>
              <select
                id="vm-arch"
                className={styles.select}
                value={urlArch ?? ""}
                onChange={(e) => updateParams({ arch: e.target.value || undefined }, false)}
              >
                <option value="">All</option>
                {ARCHES.map((a) => (
                  <option key={a} value={a}>
                    {a}
                  </option>
                ))}
              </select>
            </div>
          </div>
        </form>
      </header>

      {chips.length > 0 && (
        <div className={styles.activeFiltersBar}>
          <ul className={styles.chips} aria-label="Active filters">
            {chips.map((c) => (
              <li key={c.key}>
                <button
                  type="button"
                  className={styles.chip}
                  onClick={c.clear}
                  aria-label={`Remove filter ${c.label}`}
                  title={c.label}
                >
                  <span className={styles.chipLabel}>{c.label}</span>
                  <X className={styles.chipIcon} aria-hidden="true" />
                </button>
              </li>
            ))}
          </ul>
          <button type="button" className={styles.clearAll} onClick={clearAllFilters}>
            Clear all
          </button>
        </div>
      )}

      {inventoryIncomplete && rows.length > 0 && (
        <div className={styles.partialBanner} role="status">
          <AlertTriangle className={styles.partialIcon} aria-hidden="true" />
          <p className={styles.partialText}>
            {inventoryUnknown
              ? "Inventory unknown: a provider refused access to its VM list, so search and filter results cannot confirm what exists."
              : "Partial inventory: a provider refused access to its VM list. Search and filter results may be incomplete."}
          </p>
        </div>
      )}

      {(capacityDenied || capacityUnavailable) && (
        <div className={styles.partialBanner} role="status">
          <AlertTriangle className={styles.partialIcon} aria-hidden="true" />
          <p className={styles.partialText}>
            {capacityDenied
              ? "Inventory completeness unknown: access to the capacity summary was denied."
              : "Inventory completeness unknown: could not load the capacity summary."}
          </p>
        </div>
      )}

      {searchTooLong ? (
        <p className={styles.error} role="alert">
          Search query must be at most {MAX_SEARCH_LENGTH} characters.
        </p>
      ) : isPending ? (
        isMobile ? (
          <ul className={styles.mobileList} role="status" aria-busy="true" aria-label="Loading virtual machines">
            {[0, 1, 2, 3, 4].map((rowIdx) => (
              <li key={rowIdx} className={styles.mobileCard}>
                <div className={styles.mobileCardHead}>
                  <div className={cn(styles.skeletonBar, "w-32")} />
                  <div className={cn(styles.skeletonBar, "w-16")} />
                </div>
                <div className={styles.mobileCardFoot}>
                  <div className={cn(styles.skeletonBar, "w-20")} />
                  <div className={cn(styles.skeletonBar, "w-12")} />
                </div>
              </li>
            ))}
          </ul>
        ) : (
          <div className={styles.tableWrap} role="status" aria-busy="true" aria-label="Loading virtual machines">
            <table className={styles.table}>
              <thead>
                <tr>
                  <th className={styles.th}>Name</th>
                  <th className={styles.th}>Status</th>
                  <th className={styles.th}>Provider</th>
                  <th className={styles.th}>Site</th>
                  <th className={styles.th}>Project</th>
                  <th className={styles.th}>Arch</th>
                  <th className={styles.th}>vCPU</th>
                  <th className={styles.th}>Memory</th>
                  <th className={styles.th}>IP addresses</th>
                  <th className={styles.th}>Updated</th>
                </tr>
              </thead>
              <tbody>
                {[0, 1, 2, 3, 4].map((rowIdx) => (
                  <tr key={rowIdx} className={styles.tbodyRow}>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-32")} />
                    </td>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-16")} />
                    </td>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-20")} />
                    </td>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-16")} />
                    </td>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-20")} />
                    </td>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-12")} />
                    </td>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-8")} />
                    </td>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-14")} />
                    </td>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-24")} />
                    </td>
                    <td className={styles.td}>
                      <div className={cn(styles.skeletonBar, "w-12")} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      ) : isDenied ? (
        <div className={styles.deniedBanner} role="alert">
          <ShieldAlert className={styles.deniedIcon} aria-hidden="true" />
          <p className={styles.partialText}>
            Access denied: you do not have permission to view virtual machines in this scope.
          </p>
        </div>
      ) : isGenericError ? (
        <p className={styles.error} role="alert">
          Could not load virtual machines.
        </p>
      ) : rows.length === 0 ? (
        inventoryUnknown ? (
          <div className={styles.partialBanner} role="status">
            <AlertTriangle className={styles.partialIcon} aria-hidden="true" />
            <p className={styles.partialText}>
              Inventory unknown: a provider refused access to its VM list, so search and filter results cannot confirm what exists.
            </p>
          </div>
        ) : inventoryIncomplete ? (
          <div className={styles.partialBanner} role="status">
            <AlertTriangle className={styles.partialIcon} aria-hidden="true" />
            <p className={styles.partialText}>
              Partial inventory: a provider refused access to its VM list. Matching virtual machines may exist outside the returned results.
            </p>
          </div>
        ) : capacityDenied || capacityUnavailable ? (
          <p className={styles.empty}>
            No virtual machines returned. Completeness could not be confirmed for this scope.
          </p>
        ) : chips.length > 0 ? (
          <p className={styles.empty}>No virtual machines match the active filters.</p>
        ) : (
          <p className={styles.empty}>
            No virtual machines yet. They appear after a provider is registered and its first sync completes.
          </p>
        )
      ) : isMobile ? (
        <ul className={styles.mobileList} aria-label="Virtual machines">
          {rows.map((vm) => {
            const rowKey = `${vm.providerId}/${vm.externalId}`;
            const detailsId = `vm-details-${encodeURIComponent(rowKey)}`;
            const isExpanded = expandedKeys.has(rowKey);
            const vcpus = num(vm.spec.vcpus);
            const mem = num(vm.spec.memoryMiB);
            const provider = lookups.provider.get(vm.providerId);
            const siteId = provider?.siteId;
            const displayName = vm.name || vm.externalId;
            const providerName = provider?.name ?? vm.providerId;
            const siteName = siteId ? (lookups.site.get(siteId) ?? siteId) : undefined;
            const projectName = vm.projectId ? (lookups.project.get(vm.projectId) ?? vm.projectId) : undefined;
            const ipList = ips(vm.spec.ipAddresses);
            const ageText = formatAge(vm.observedAt);
            return (
              <li key={rowKey} className={styles.mobileCard}>
                <div className={styles.mobileCardHead}>
                  <div className={styles.nameCell}>
                    <Link className={styles.mobileLink} to={vmPath(vm)} title={displayName}>
                      {displayName}
                    </Link>
                    {vm.orphanedAt && <span className={styles.orphanBadge}>orphaned</span>}
                  </div>
                  <span className={styles.status}>
                    <span className={cn(styles.dot, statusDot[vm.status] ?? styles.dotUnknown)} aria-hidden="true" />
                    {vm.status || "unknown"}
                  </span>
                </div>
                <div className={styles.mobileCardFoot}>
                  <button
                    type="button"
                    className={styles.detailsButton}
                    aria-expanded={isExpanded}
                    aria-controls={isExpanded ? detailsId : undefined}
                    aria-label={`${isExpanded ? "Hide" : "Show"} details for ${displayName}`}
                    onClick={() => toggleDetails(rowKey)}
                  >
                    Details
                    {isExpanded ? (
                      <ChevronUp className={styles.detailsIcon} aria-hidden="true" />
                    ) : (
                      <ChevronDown className={styles.detailsIcon} aria-hidden="true" />
                    )}
                  </button>
                  <span className={cn(styles.muted, styles.numeric)} title={vm.observedAt}>
                    {ageText}
                  </span>
                </div>
                {isExpanded && (
                  <dl id={detailsId} className={styles.mobileDetailsList}>
                    <div className={styles.mobileDetailsRow}>
                      <dt className={styles.mobileDetailsLabel}>Provider</dt>
                      <dd className={styles.mobileDetailsValue}>{providerName}</dd>
                    </div>
                    <div className={styles.mobileDetailsRow}>
                      <dt className={styles.mobileDetailsLabel}>Site</dt>
                      <dd className={styles.mobileDetailsValue}>{siteName ?? "—"}</dd>
                    </div>
                    <div className={styles.mobileDetailsRow}>
                      <dt className={styles.mobileDetailsLabel}>Project</dt>
                      <dd className={styles.mobileDetailsValue}>
                        {projectName ?? <span className={styles.badge}>unassigned</span>}
                      </dd>
                    </div>
                    <div className={styles.mobileDetailsRow}>
                      <dt className={styles.mobileDetailsLabel}>Arch</dt>
                      <dd className={cn(styles.mobileDetailsValue, styles.mono)}>{vm.arch}</dd>
                    </div>
                    <div className={styles.mobileDetailsRow}>
                      <dt className={styles.mobileDetailsLabel}>vCPU</dt>
                      <dd className={cn(styles.mobileDetailsValue, styles.numeric)}>{vcpus ?? "—"}</dd>
                    </div>
                    <div className={styles.mobileDetailsRow}>
                      <dt className={styles.mobileDetailsLabel}>Memory</dt>
                      <dd className={cn(styles.mobileDetailsValue, styles.numeric)}>
                        {mem !== undefined ? formatMemoryMiB(mem) : "—"}
                      </dd>
                    </div>
                    <div className={styles.mobileDetailsRow}>
                      <dt className={styles.mobileDetailsLabel}>IPs</dt>
                      <dd className={cn(styles.mobileDetailsValue, styles.mono)}>{ipList || "—"}</dd>
                    </div>
                  </dl>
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
                <th className={styles.th}>Name</th>
                <th className={styles.th}>Status</th>
                <th className={styles.th}>Provider</th>
                <th className={styles.th}>Site</th>
                <th className={styles.th}>Project</th>
                <th className={styles.th}>Arch</th>
                <th className={styles.th}>vCPU</th>
                <th className={styles.th}>Memory</th>
                <th className={styles.th}>IP addresses</th>
                <th className={styles.th}>Updated</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((vm) => {
                const vcpus = num(vm.spec.vcpus);
                const mem = num(vm.spec.memoryMiB);
                const provider = lookups.provider.get(vm.providerId);
                const siteId = provider?.siteId;
                const displayName = vm.name || vm.externalId;
                const providerName = provider?.name ?? vm.providerId;
                const siteName = siteId ? (lookups.site.get(siteId) ?? siteId) : undefined;
                const projectName = vm.projectId ? (lookups.project.get(vm.projectId) ?? vm.projectId) : undefined;
                const ipList = ips(vm.spec.ipAddresses);
                return (
                  <tr key={`${vm.providerId}/${vm.externalId}`} className={styles.tbodyRow}>
                    <td className={cn(styles.td, styles.name)}>
                      <div className={styles.nameCell}>
                        <Link className={styles.link} to={vmPath(vm)} title={displayName}>
                          {displayName}
                        </Link>
                        {vm.orphanedAt && <span className={styles.orphanBadge}>orphaned</span>}
                      </div>
                    </td>
                    <td className={styles.td}>
                      <span className={styles.status}>
                        <span className={cn(styles.dot, statusDot[vm.status] ?? styles.dotUnknown)} aria-hidden="true" />
                        {vm.status || "unknown"}
                      </span>
                    </td>
                    <td className={styles.td} title={providerName}>
                      {providerName}
                    </td>
                    <td className={styles.td} title={siteName}>
                      {siteName ?? "—"}
                    </td>
                    <td className={styles.td} title={projectName}>
                      {projectName ?? <span className={styles.badge}>unassigned</span>}
                    </td>
                    <td className={cn(styles.td, styles.mono)}>{vm.arch}</td>
                    <td className={cn(styles.td, styles.numeric)}>{vcpus ?? "—"}</td>
                    <td className={cn(styles.td, styles.numeric)}>{mem !== undefined ? formatMemoryMiB(mem) : "—"}</td>
                    <td className={cn(styles.td, styles.ipCell)} title={ipList || undefined}>
                      {ipList || "—"}
                    </td>
                    <td className={cn(styles.td, styles.muted, styles.numeric)} title={vm.observedAt}>
                      {formatAge(vm.observedAt)}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {rows.length > 0 && (
        <div className={styles.footer}>
          <span className={styles.footerMeta} aria-live="polite">
            {rows.length} shown{vms.isFetching && !vms.isFetchingNextPage ? " · Updating…" : ""}
          </span>
          {vms.hasNextPage && (
            <button
              type="button"
              className={styles.more}
              disabled={vms.isFetchingNextPage}
              onClick={() => void vms.fetchNextPage()}
            >
              {vms.isFetchingNextPage ? "Loading…" : "Load more"}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
