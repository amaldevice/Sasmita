export const title = "MCP server status and session lifecycle";

export const state = (v) => {
  const status = v.hasError
    ? "error"
    : v.hasSession
      ? "connected"
      : v.enabled
        ? "enabled"
        : "disabled";
  const call = v.waitingCalls > 0 ? " [call waiting]" : "";
  const shut = v.closed ? " [closed]" : "";
  return `${status}${call}${shut}`;
};

export const step = (action) => {
  switch (action) {
    case "TestSuccess": return "test succeeds";
    case "TestFail": return "test fails and records error";
    case "Enable": return "user enables server";
    case "Disable": return "user disables server";
    case "StartCall": return "tool call connects and waits on semaphore";
    case "FinishCall": return "tool call checks session and runs";
    case "ReapIdle": return "idle reaper closes session";
    case "CloseManager": return "app exits and closes MCP manager";
    case "Done": return "manager closed";
    default: return action;
  }
};
