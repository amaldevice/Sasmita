export const title = "ACP approval broker and run cancellation";

export const state = (v) => {
  const tags = [];
  if (v.runCtxCancelled) tags.push("cancelled");
  if (v.savedACP) tags.push("saved");
  if (v.emittedRequired) tags.push("req");
  if (v.emittedResolved) tags.push("res");
  if (v.verdict && v.verdict !== "none") tags.push(v.verdict);
  if (!v.runRegistered) tags.push("finished");
  return `${v.reqState}(${v.argsKind}->${v.normalizedArgs})${tags.length ? "[" + tags.join(",") + "]" : ""}`;
};

export const step = (action) => {
  switch (action) {
    case "Normalize": return "normalizeACPArguments maps empty/null to {}";
    case "EnterPending": return "saveACP persists checkpoint then emits AgentApprovalRequired";
    case "SaveACPFailed": return "saveACP fails; broker aborts before emitting and returns deny";
    case "CancelRun": return "runtime.Manager.Cancel cancels runCtx";
    case "FinishRun": return "runtime.Manager.Finish removes active run";
    case "UserResolve": return "user answers approval card";
    case "CancelUnblocks": return "cancelled runCtx unblocks Authorize and returns deny";
    case "ReturnVerdict": return "broker returns verdict to ACP transport";
    case "Done": return "request settled and run finished";
    default: return action;
  }
};
