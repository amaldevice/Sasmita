export const title = "Long-form report generation and section lifecycle";

export const state = (v) => {
  const s1 = v.secState[1];
  const s2 = v.secState[2];
  return `${v.taskStatus} (approval:${v.outlineApproved}, S1:${s1}, S2:${s2}, run:${v.runState})`;
};

export const step = (action) => {
  switch (action) {
    case "ApproveOutline": return "user approves outline";
    case "BeginSection": return "drafter starts section";
    case "FinishSection": return "drafter commits section";
    case "CompleteTask": return "all sections finished";
    case "Pause": return "user pauses generation";
    case "Cancel": return "user cancels generation";
    case "Fail": return "provider or store fails";
    case "Resume": return "user resumes generation";
    case "CrashAndRecover": return "app restarts and recovers stale run";
    case "StaleTaskExit": return "abandoned goroutine sees settled task";
    case "StaleGoroutineExit": return "abandoned goroutine sees interrupted status";
    case "ApproveSection": return "writer approves section";
    case "ReviseSection": return "writer revises section";
    case "Done": return "settled task stays put";
    default: return action;
  }
};
