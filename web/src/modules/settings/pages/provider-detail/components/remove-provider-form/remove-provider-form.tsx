import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent } from "react";

import { ApiErrorAlert } from "../../../../components/api-error-alert";
import {
  formatProviderNameForDisplay,
  hasLineBreak,
  matchesProviderConfirmation,
} from "../../../../utils/provider-name";

import { removeProviderFormStyles as styles } from "./remove-provider-form.styles";

interface IRemoveProviderFormProps {
  id: string;
  name: string;
  isPending: boolean;
  error: unknown;
  onRemove: () => void;
  onCancel: () => void;
}

/** Removing a provider deletes its history for good, so its name must be typed first. */
export function RemoveProviderForm({ id, name, isPending, error, onRemove, onCancel }: IRemoveProviderFormProps) {
  const [typed, setTyped] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const titleId = useId();
  const warningId = useId();
  const hintId = useId();
  const inputId = useId();
  const containsLineBreaks = hasLineBreak(name);
  const confirmText = formatProviderNameForDisplay(name);
  const isEscaped = confirmText !== name;
  const matches = matchesProviderConfirmation(name, typed);
  const describedBy = isEscaped ? `${warningId} ${hintId}` : warningId;
  const escapeHint = containsLineBreaks
    ? "This legacy provider name contains line breaks, shown as \\r and \\n (literal backslashes as \\\\). Type it exactly as shown above."
    : "Backslashes in this provider name are doubled (\\\\) so confirmation stays unambiguous. Type it exactly as shown above.";

  // Also after a failed attempt, when the button that had focus was disabled.
  useEffect(() => inputRef.current?.focus(), [error]);

  function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (matches && !isPending) onRemove();
  }

  function onKeyDown(e: KeyboardEvent) {
    if (e.key !== "Escape") return;
    e.preventDefault();
    onCancel();
  }

  return (
    <form
      id={id}
      className={styles.form}
      aria-labelledby={titleId}
      aria-busy={isPending}
      onSubmit={onSubmit}
      onKeyDown={onKeyDown}
    >
      <h3 id={titleId} className={styles.title}>
        This removes {confirmText} from SEMAR for good
      </h3>
      <p id={warningId}>
        Its credentials, mappings, roles, resources, and history are deleted and cannot be restored without a database
        backup. The cloud itself is not changed.
      </p>
      <div className={styles.field}>
        <label htmlFor={inputId} className={styles.label}>
          Type <span className={styles.name}>{confirmText}</span> to continue
        </label>
        {isEscaped && (
          <p id={hintId} className={styles.hint}>
            {escapeHint}
          </p>
        )}
        <input
          ref={inputRef}
          id={inputId}
          className={styles.input}
          value={typed}
          onChange={(e) => setTyped(e.target.value)}
          aria-describedby={describedBy}
          autoComplete="off"
          autoCapitalize="none"
          autoCorrect="off"
          spellCheck={false}
        />
      </div>
      <ApiErrorAlert error={error} />
      <div className={styles.actions}>
        <button type="submit" className={styles.submit} disabled={!matches || isPending}>
          {isPending ? "Removing…" : `Remove ${confirmText}`}
        </button>
        <button type="button" className={styles.cancel} onClick={onCancel}>
          Cancel
        </button>
      </div>
    </form>
  );
}
