export const title = "WebSearch provider chain health state machine";

export const state = (v) => {
  const cfg = `${v.enabled ? "on" : "off"}/${v.hasKey ? "key" : "nokey"}`;
  const cd = v.cooldownActive ? "[cd]" : "";
  const call = v.callInFlight ? "[call]" : "";
  return `${v.state}(${cfg})${cd}${call}`;
};

export const step = (action) => {
  switch (action) {
    case "StartCall": return "Search starts call on ready provider";
    case "CallSuccess": return "call succeeds; provider stays ready";
    case "CallAuthOrConfigError": return "auth/config error disables provider for session (if still ready)";
    case "CallCooldownError": return "quota/transient/network error starts cooldown (if still ready)";
    case "CooldownExpire": return "cooldown expires; returns to config-derived base state";
    case "RefreshPreserveSameIdentity": return "refresh preserves failure health (unchanged identity)";
    case "RefreshToggleEnabled": return "refresh toggles enabled flag and drops stale health";
    case "RefreshRotateKey": return "refresh rotates resolved key and resets health";
    case "ResetHealth": return "ResetProviderHealth / ResetSessionHealth clears failure state";
    default: return action;
  }
};
