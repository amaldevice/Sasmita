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
  return `${card}${ran}`;
};

export const step = (action) => {
  switch (action) {
    case "OpenCard": return "the tool asks for approval";
    case "Supersede": return "the stale card is set aside";
    case "ResolveCard": return "the user decides on the card";
    case "Execute": return "the approved call runs";
    case "SetArgs": return "the request changes";
    case "BumpPolicy": return "policy is redeployed";
    case "Restart": return null; // waiters clear; nothing the operator sees changes
    default: return action;
  }
};
