import { ApiError, apiClient, isProblem, type components } from "@/shared/api-client";

export type IResource = components["schemas"]["Resource"];
export type IResourceList = components["schemas"]["ResourceList"];
export type IProvider = components["schemas"]["Provider"];
export type ICapacity = components["schemas"]["Capacity"];
export type ICountByKey = components["schemas"]["CountByKey"];

export interface ICapacityQuery {
  providerId?: string;
  siteId?: string;
  projectId?: string;
}

export type IResourceDetail = components["schemas"]["ResourceDetail"];
export type IResourceChange = components["schemas"]["ResourceChange"];
export type IArch = components["schemas"]["Resource"]["arch"];
export type IVmStatus = components["schemas"]["VMStatus"];
export type IConsoleKind = components["schemas"]["ConsoleKind"];
export type IConsoleSession = components["schemas"]["ConsoleSession"];
export type IPowerAction = components["schemas"]["PowerAction"];
export type IVmPowerResult = components["schemas"]["VMPowerResult"];

/** Narrowing applied to the VM list; the API applies RBAC on top. */
export interface IVmFilter {
  providerId?: string;
  siteId?: string;
  projectId?: string;
  arch?: IArch;
  status?: IVmStatus;
  q?: string;
}

export interface IVmQuery extends IVmFilter {
  cursor?: string;
}

export const VM_PAGE_SIZE = 50;

export async function fetchVms(
  { providerId, siteId, projectId, arch, status, q, cursor }: IVmQuery,
  signal?: AbortSignal,
): Promise<IResourceList> {
  const search = q?.trim() || undefined;
  const { data, error, response } = await apiClient.GET("/api/v1/resources", {
    params: { query: { kind: "vm", providerId, siteId, projectId, arch, status, q: search, cursor, limit: VM_PAGE_SIZE } },
    signal,
  });
  if (data) return data;
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}

export async function fetchProviders(signal?: AbortSignal): Promise<IProvider[]> {
  const { data, error, response } = await apiClient.GET("/api/v1/providers", { signal });
  if (data) return data.items;
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}

export async function fetchCapacity(
  { providerId, siteId, projectId }: ICapacityQuery,
  signal?: AbortSignal,
): Promise<ICapacity> {
  const { data, error, response } = await apiClient.GET("/api/v1/capacity", {
    params: { query: { providerId, siteId, projectId } },
    signal,
  });
  if (data) return data;
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}

/** One VM with its recent history, or null when it is missing or not visible. */
export async function fetchVm(
  providerId: string,
  externalId: string,
  signal?: AbortSignal,
): Promise<IResourceDetail | null> {
  const { data, error, response } = await apiClient.GET("/api/v1/resources/{providerId}/{kind}/{externalId}", {
    params: { path: { providerId, kind: "vm", externalId } },
    signal,
  });
  if (data) return data;
  if (response.status === 404) return null;
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}

/** Issues a single-use console token (valid for 30 seconds). */
export async function createConsoleSession(providerId: string, externalId: string, kind: IConsoleKind): Promise<IConsoleSession> {
  const { data, error, response } = await apiClient.POST("/api/v1/resources/{providerId}/vm/{externalId}/console", {
    params: { path: { providerId, externalId } },
    body: { kind },
  });
  if (data) return data;
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}

/** Executes a day-2 power lifecycle action (`start`, `stop`, `reboot`) on a VM. */
export async function powerVm(providerId: string, externalId: string, action: IPowerAction): Promise<IVmPowerResult> {
  const { data, error, response } = await apiClient.POST("/api/v1/vms/{id}/power", {
    params: { path: { id: `${providerId}:${externalId}` } },
    body: { action },
  });
  if (data) return data;
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}
