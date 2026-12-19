export const title = "Artifact slot allocation, watchdog freeze, and backend status";

export const state = (v) => {
  const blocks = [1, 2, 3].map((id) => {
    const tags = [];
    if (v.frozen?.[id]) tags.push("frozen");
    if (v.inWindow?.[id]) tags.push("win");
    if (!v.visible?.[id]) tags.push("hidden");
    if (v.userRun?.[id]) tags.push("run");
    const kind = id >= 2 ? "gl" : "2d";
    return `b${id}(${kind}:${v.backendStatus?.[id] || "ok"}${tags.length ? "," + tags.join(",") : ""})`;
  });
  const wd = v.lastReloaded ? ` [wd->b${v.markedOffender}]` : "";
  return `${blocks.join(" ")}${wd}`;
};

export const step = (action) => {
  switch (action) {
    case "ScrollAway": return "user scrolls artifact offscreen";
    case "ScrollIntoView": return "user scrolls artifact into view";
    case "UserRun": return "user clicks Run to recover frozen artifact";
    case "ModelEdit": return "model edits artifact (version bumped, freeze kept)";
    case "OpenWindow": return "user opens artifact in Untrusted window";
    case "CloseWindow": return "user closes artifact window";
    case "WatchdogFreeze": return "watchdog marks live artifact froze_view and reloads";
    case "WatchdogNoLive": return "watchdog sees no live artifact and skips reload";
    case "ReloadConversation": return "conversation reloads (transient UI cleared, freeze kept)";
    default: return action;
  }
};
