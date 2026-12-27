import type { ICredentialPurpose, IProviderType } from "../services/settings-service";

/**
 * Server-side EntityId pattern, mirrored for early form feedback. Browsers compile the pattern
 * attribute with the v flag, which rejects an unescaped dash there and then skips the check.
 */
export const ENTITY_ID_PATTERN = "^[a-z0-9][a-z0-9\\-]{0,62}$";
export const ENTITY_ID_HINT = "Lowercase letters, digits and dashes; starts with a letter or digit.";

export const PROVIDER_TYPES: readonly { value: IProviderType; label: string }[] = [
  { value: "openstack", label: "OpenStack" },
  { value: "proxmox", label: "Proxmox VE" },
  { value: "fake", label: "Fake (testing)" },
];

/**
 * What external scope means for each provider type (project mappings).
 * Any provider also accepts VM rules: tag:<tag> and name:<pattern>.
 */
export const SCOPE_HINT: Record<IProviderType, string> = {
  openstack: "OpenStack project ID, or tag:<tag> / name:<pattern> for VMs",
  proxmox: "pool:<name>, or tag:<tag> / name:<pattern> for VMs",
  fake: "e.g. proj-a, or tag:<tag> / name:<pattern> for VMs",
};

/** Purposes and the scopes the API accepts for each (ADR-0005). */
export const CREDENTIAL_PURPOSES: readonly { value: ICredentialPurpose; label: string; scopeHint: string; fixedScope?: string }[] = [
  { value: "discovery", label: "Discovery (read-only inventory)", scopeHint: "provider", fixedScope: "provider" },
  { value: "mutate", label: "Mutate (VM lifecycle)", scopeHint: "project:<id> or pool:<name>" },
  { value: "capi", label: "Cluster API", scopeHint: "project:<id>" },
  { value: "cluster", label: "Cluster", scopeHint: "cluster:<id>" },
];

export const TLS_HINT =
  "SHA-256 certificate fingerprint to pin for a self-signed endpoint (Proxmox: pvenode cert info). Leave empty to use trusted CAs.";

/** Secret field names expected by each provider type's driver. */
export const SECRET_FIELDS: Record<IProviderType, readonly string[]> = {
  // An application credential; a project-scoped password credential
  // (username/password/project_name[, all_projects]) can be stored through the API instead.
  openstack: ["application_credential_id", "application_credential_secret"],
  proxmox: ["token_id", "token_secret"],
  fake: ["token"],
};
