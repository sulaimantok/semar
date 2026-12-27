import { ApiError, apiClient, isProblem } from "@/shared/api-client";

export interface IFilterOption {
  id: string;
  name: string;
}

export async function fetchSiteOptions(signal?: AbortSignal): Promise<IFilterOption[]> {
  const { data, error, response } = await apiClient.GET("/api/v1/sites", { signal });
  if (data) return data.items.map(({ id, name }) => ({ id, name }));
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}

export async function fetchProjectOptions(signal?: AbortSignal): Promise<IFilterOption[]> {
  const { data, error, response } = await apiClient.GET("/api/v1/projects", { signal });
  if (data) return data.items.map(({ id, name }) => ({ id, name }));
  throw new ApiError(response.status, isProblem(error) ? error : undefined);
}
