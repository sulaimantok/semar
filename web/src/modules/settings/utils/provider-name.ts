// Exact union of Go unicode.IsSpace and ECMAScript whitespace (adds U+0085 and U+FEFF).
const PROVIDER_NAME_TRIM_RE =
  /^[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000\ufeff]+|[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000\ufeff]+$/g;

/** Reports whether a string contains CR or LF line breaks. */
export function hasLineBreak(value: string): boolean {
  return /[\r\n]/.test(value);
}

/** Trims leading and trailing provider-name whitespace consistently with Go and OpenAPI. */
export function trimProviderName(name: string): string {
  return name.replace(PROVIDER_NAME_TRIM_RE, "");
}

/** Validates a provider name consistently with the API rules. */
export function validateProviderName(name: string): string | null {
  if (hasLineBreak(name)) {
    return "Provider name must not contain newline characters.";
  }
  if (trimProviderName(name) === "") {
    return "Provider name is required.";
  }
  return null;
}

/**
 * Leaves names without `\`, `\r`, or `\n` unchanged; otherwise escapes all
 * three so display and confirmation stay single-line and injective.
 */
export function formatProviderNameForDisplay(name: string): string {
  return name.replaceAll("\\", "\\\\").replaceAll("\r", "\\r").replaceAll("\n", "\\n");
}

/** Checks confirmation input against the safe displayed provider name. */
export function matchesProviderConfirmation(name: string, typed: string): boolean {
  return typed === formatProviderNameForDisplay(name);
}
