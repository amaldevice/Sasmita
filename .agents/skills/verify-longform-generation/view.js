export const title = "Long-form report generation and section lifecycle";

export const state = (v) => {
  const s1 = v.secState[1];
  const s2 = v.secState[2];
  const flags = [];
  if (v.foreignReset) flags.push("FOREIGN-RESET");
  if (v.foreignFail) flags.push("FOREIGN-FAIL");
  const suffix = flags.length ? ` [${flags.join(", ")}]` : "";
  return `${v.taskStatus} (approval:${v.outlineApproved}, S1:${s1}, S2:${s2}, owner:${v.curRun})${suffix}`;
};

export const step = (action) => {
  switch (action) {
    case "ApproveOutline": return "user approves outline";
    case "BeginSection": return "drafter starts section";
    case "ProviderDone": return "provider finishes turn";
    case "CommitSection": return "drafter commits section";
    case "ResetSection": return "drafter returns in-flight section to queued";
    case "FailTask": return "drafter fails the task";
    case "CompleteTask": return "all sections finished";
    case "PauseRecord": return "user pauses generation (settle recorded)";
    case "CancelRecord": return "user cancels generation (settle recorded)";
    case "CancelContext": return "pause/cancel delivers the context cancellation";
    case "ResumeDrafting": return "user resumes generation";
    case "ResumeCompleted": return "resume completes an already-finished report";
    case "CrashAndRecover": return "app restarts and recovers stale run";
    case "LoopExit": return "drafter sees settled task and stops";
    case "StopWhenSettled": return "drafter stops without writing";
    case "AbandonRun": return "superseded drafter abandons its turn";
    case "ApproveSection": return "writer approves section";
    case "ReviseSection": return "writer revises section";
    case "Done": return "settled task stays put";
    default: return action;
  }
};
