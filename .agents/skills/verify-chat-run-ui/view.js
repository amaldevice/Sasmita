export const title = "Frontend ChatRun UI state machine";

export const state = (v) => {
  const flags = [];
  if (v.streaming) flags.push("streaming");
  if (v.cancelling) flags.push("cancelling");
  if (v.visualPending) flags.push("visualPending");
  if (v.hasApproval) flags.push("approval");
  return `${v.status}${flags.length ? " [" + flags.join(", ") + "]" : ""}`;
};

export const step = (action) => {
  switch (action) {
    case "HydratePendingApproval": return "app hydrates pending approval on mount";
    case "Begin": return "user starts or continues a run";
    case "SendCatchError": return "startRun rejects at send gate";
    case "EventQueued": return "run.queued arrives";
    case "EventPreparing": return "run.preparing arrives";
    case "EventStarted": return "run.started arrives";
    case "EventCancelling": return "run.cancelling arrives";
    case "EventApprovalRequired": return "tool.approval_required arrives";
    case "ResolveApprovalOptimistic": return "user clicks approval decision";
    case "EventVisualProposed": return "visual tool proposed";
    case "EventVisualExecuted": return "visual tool executed or rendered";
    case "EventVisualFailed": return "visual tool fails";
    case "EventVisualDenied": return "visual tool denied";
    case "EventTerminal": return "terminal run event arrives";
    case "EventInterrupted": return "run.interrupted arrives";
    case "RestoreActive": return "snapshot restores active run";
    case "Done": return "run settled";
    default: return action;
  }
};
