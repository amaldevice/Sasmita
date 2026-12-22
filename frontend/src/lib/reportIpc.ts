import { bind } from 'mygo-runtime';

// Long-form section edits cross the desktop boundary as one DTO argument each,
// mirroring RewriteSelectionRequestDTO and ContinueSectionRequestDTO in
// internal/desktop. MyGo unmarshals the payload into the struct the Go method
// takes, so positional strings fail before appsvc ever sees them.

export interface RewriteSelectionRequest {
  taskId: string;
  sectionId: string;
  old: string;
  new: string;
  /** The section revision the writer read; a stale revision is rejected (#276). */
  revision: number;
}

export interface ContinueSectionRequest {
  taskId: string;
  sectionId: string;
  instruction?: string;
  /** The section revision the writer read; a stale revision is rejected (#276). */
  revision: number;
}

const rewriteSelectionBinding = bind<[RewriteSelectionRequest], void>(
  'shellService.RewriteSelection',
  (req: RewriteSelectionRequest) => [req],
);
const continueSectionBinding = bind<[ContinueSectionRequest], void>(
  'shellService.ContinueSection',
  (req: ContinueSectionRequest) => [req],
);

export async function rewriteSelectionCommand(
  taskId: string,
  sectionId: string,
  old: string,
  next: string,
  revision: number,
): Promise<void> {
  await rewriteSelectionBinding({ taskId, sectionId, old, new: next, revision });
}

export async function continueSectionCommand(
  taskId: string,
  sectionId: string,
  instruction: string,
  revision: number,
): Promise<void> {
  await continueSectionBinding({ taskId, sectionId, instruction, revision });
}
