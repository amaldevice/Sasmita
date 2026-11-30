export const title = "MCP server status and session lifecycle";

export const state = (v) => {
  const status = !v.enabled
    ? "disabled"
    : v.hasError
      ? "error"
      : v.hasSession
        ? "connected"
        : "enabled";
  const test = v.testInFlight > 0 ? " [test]" : "";
  const call = v.waitingCalls > 0 ? " [call waiting]" : "";
  const flight = v.inFlight > 0 ? " [in flight]" : "";
  const shut = v.closed ? " [closed]" : "";
  return `${status}(${v.state},g${v.gen})${test}${call}${flight}${shut}`;
};

export const step = (action) => {
  switch (action) {
    case "TestStart": return "test starts (captures generation)";
    case "TestOK": return "fresh test succeeds and clears error";
    case "TestFail": return "test fails; stale results are discarded";
    case "Enable": return "user enables server";
    case "Disable": return "user disables server and clears error";
    case "Remove": return "user removes server";
    case "StartCall": return "tool call connects and waits on semaphore";
    case "BeginCall": return "tool call rechecks session and runs";
    case "EndCall": return "tool call finishes";
    case "ReapIdle": return "idle reaper closes an unused session";
    case "CloseManager": return "app exits and closes MCP manager";
    case "Done": return "manager closed";
    default: return action;
  }
};
