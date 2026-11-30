export const title = "ChatRun reducer UI state machine";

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
    case "HydratePendingApproval": return "hydrateApproval: card + awaiting status on mount";
    case "Begin": return "begin: start or continue a run";
    case "SendCatchError": return "sendFailed: startRun rejected at the gate";
    case "EventQueued": return "run.queued arrives";
    case "EventPreparing": return "run.preparing arrives";
    case "EventStarted": return "run.started arrives";
    case "EventCancelling": return "run.cancelling arrives";
    case "EventApprovalRequired": return "tool.approval_required arrives";
    case "ResolveApprovalOptimistic": return "approvalResolved: user answers the card";
    case "ApprovalResolveFailed": return "approvalResolveFailed: card comes back";
    case "EventVisualProposed": return "visual tool proposed";
    case "EventVisualExecuted": return "visual tool executed or rendered";
    case "EventVisualFailed": return "visual tool fails (skeleton clears)";
    case "EventVisualDenied": return "visual tool denied (skeleton + card clear)";
    case "EventTerminal": return "terminal run event arrives";
    case "EventInterrupted": return "run.interrupted arrives";
    case "RestoreActive": return "restore: active snapshot stays live";
    case "RestoreSettled": return "restore: settled snapshot clears artifacts";
    case "Done": return "run settled";
    default: return action;
  }
};
