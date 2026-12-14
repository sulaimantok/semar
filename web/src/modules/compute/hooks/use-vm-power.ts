import { useMutation, useQueryClient } from "@tanstack/react-query";

import { ApiError } from "@/shared/api-client";

import { powerVm, type IPowerAction, type IResourceDetail } from "../services/compute-service";

import { computeKeys } from "./compute-keys";

export interface IVmPowerVariables {
  providerId: string;
  externalId: string;
  action: IPowerAction;
}

/**
 * Runs a VM power mutation (`start`, `stop`, `reboot`), updates the submitted
 * VM's detail cache immediately on success, and refreshes stale lists or
 * conflict state without closing over route-level VM parameters.
 */
export function useVmPower() {
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: ({ providerId, externalId, action }: IVmPowerVariables) =>
      powerVm(providerId, externalId, action),
    onSuccess: (result, vars) => {
      queryClient.setQueryData<IResourceDetail | null>(
        computeKeys.vm(vars.providerId, vars.externalId),
        (prev) => (prev ? { ...prev, resource: { ...prev.resource, status: result.status } } : prev),
      );
      // Skip detail keys so the freshly updated VM detail cache is not overwritten by a stale refetch.
      void queryClient.invalidateQueries({
        queryKey: computeKeys.vms(),
        predicate: (q) => q.queryKey[2] !== "detail",
      });
      void queryClient.invalidateQueries({
        queryKey: [...computeKeys.all, "capacity"],
      });
    },
    onError: (err, vars) => {
      if (err instanceof ApiError && err.status === 409) {
        void queryClient.invalidateQueries({
          queryKey: computeKeys.vm(vars.providerId, vars.externalId),
        });
      }
    },
  });
}
