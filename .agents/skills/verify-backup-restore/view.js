export const title = "Backup and restore live database handle lifecycle";

export const state = (v) => {
  const tags = [];
  if (v.liveDB) tags.push("db");
  if (v.snapshotActive) tags.push("snapshot");
  if (v.restorePhase && v.restorePhase !== "idle") tags.push(`restore:${v.restorePhase}`);
  return `${v.handleState}${tags.length ? "[" + tags.join(",") + "]" : ""}`;
};

export const step = (action) => {
  switch (action) {
    case "OpenLive": return "open live database handle";
    case "CloseExternal": return "external Close releases live handle";
    case "SnapshotStart": return "Snapshot begins VACUUM INTO";
    case "SnapshotEnd": return "Snapshot finishes archive";
    case "RestoreStartValidate": return "Restore begins validating archive";
    case "RestoreValidateFail": return "Restore validation fails; handle stays as before";
    case "RestoreBeginSwap": return "Restore closes live handle and begins file swap";
    case "RestoreSwapFail": return "Restore swap fails; handle transitions to closed";
    case "RestoreComplete": return "Restore finishes swap and reopens live handle";
    default: return action;
  }
};
