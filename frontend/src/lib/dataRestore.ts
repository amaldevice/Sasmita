// Restore failure copy mapping (ticket #269). The Go backup service marks a
// failed file swap ("restore swap failed") and a restore refused while a run
// is active ("cannot restore while a run is active") or while an earlier restore
// is unsettled ("restart the app before restoring again") in its error text; all
// differ from a damaged archive, which never reached the swap. This maps the
// error to the matching localized copy so the UI never shows a raw Go dump.

export interface RestoreErrorCopy {
  invalid: string;
  swapFailed: string;
  runActive: string;
  needsRestart: string;
}

/** Pick the localized message for a failed restore from its error text. */
export function restoreErrorMessage(cause: unknown, copy: RestoreErrorCopy): string {
  const message = cause instanceof Error ? cause.message : String(cause);
  if (message.includes('restore swap failed')) return copy.swapFailed;
  if (message.includes('cannot restore while a run is active')) return copy.runActive;
  if (message.includes('restart the app before restoring again')) return copy.needsRestart;
  return copy.invalid;
}
