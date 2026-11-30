export const title = "Approval binding: only the call the user saw may run";

export const state = (v) => {
  const card = v.apStatus === "none"
    ? "no card"
    : v.apStatus === "pending"
      ? "card pending"
      : v.apStatus === "superseded"
        ? "stale card"
        : "card resolved";
  const ran = v.executed.length > 0 ? " - approved call ran" : "";
  const conv = v.convAllow ? " - conversation allowance on" : "";
  return `${card}${conv}${ran}`;
};

export const step = (action) => {
  switch (action) {
    case "OpenCard": return "the tool asks for approval";
    case "Supersede": return "the stale card is set aside";
    case "ResolveCard": return "the user decides on the card";
    case "Execute": return "the approved call runs";
    case "UseConversationAllow": return "a later web search uses the conversation allowance";
    case "SetArgs": return "the request changes";
    case "SetTool": return "the tool changes";
    case "BumpPolicy": return "policy is redeployed";
    case "BumpChain": return "the search provider chain changes";
    case "Restart": return "the app restarts and the conversation allowance is dropped";
    default: return action;
  }
};
