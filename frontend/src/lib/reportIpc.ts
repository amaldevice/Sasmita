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
}

export interface ContinueSectionRequest {
  taskId: string;
  sectionId: string;
  instruction?: string;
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
): Promise<void> {
  await rewriteSelectionBinding({ taskId, sectionId, old, new: next });
}

export async function continueSectionCommand(
  taskId: string,
  sectionId: string,
  instruction: string,
): Promise<void> {
  await continueSectionBinding({ taskId, sectionId, instruction });
}
