/**
 * Bounded inline sizing for sandboxed artifacts (#211). The bridge reports a
 * measured content, and the host clamps it to a readable band before applying
 * it as the iframe height: below the minimum interactive controls get
 * clipped, above the maximum the chat thread becomes one artifact. Height
 * state lives with the frame, never with the offscreen-parking lifecycle.
 */
export const INLINE_ARTIFACT_MIN_HEIGHT = 240;
export const INLINE_ARTIFACT_MAX_HEIGHT = 720;
export const INLINE_ARTIFACT_DEFAULT_HEIGHT = 320;

/** Clamped CSS pixel height for a reported content height (or the default). */
export function clampInlineHeight(reported: number | null | undefined): number {
  if (reported == null || !Number.isFinite(reported)) return INLINE_ARTIFACT_DEFAULT_HEIGHT;
  return Math.min(
    INLINE_ARTIFACT_MAX_HEIGHT,
    Math.max(INLINE_ARTIFACT_MIN_HEIGHT, Math.round(reported)),
  );
}
