export const title = "Backup and restore live database handle lifecycle";
export const state = (v) => {
  const tags = [];
  if (v.liveDB) tags.push("db");
  if (v.snapshotActive) tags.push("snapshot");
  if (v.restorePhase && v.restorePhase !== "idle") tags.push(`restore:${v.restorePhase}`);
  if (v.journal && v.journal !== "none") tags.push(`journal:${v.journal}`);
  if (v.crashesUsed) tags.push(`crashes:${v.crashesUsed}`);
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
    case "JournalWrite": return "write restore journal";
    case "Aside": return "move live path to .previous copy";
    case "Install": return "install staged path";
    case "CommitJournal": return "mark journal committed";
    case "Cleanup": return "remove .previous copy";
    case "ForwardJournalRemove": return "remove committed journal";
    case "SwapFail": return "swap step fails; rollback begins";
    case "RollbackRemove": return "rollback removes installed path";
    case "RollbackRestore": return "rollback restores .previous copy";
    case "RollbackJournalRemove": return "remove journal after rollback";
    case "RestoreSwapFailRolledBack": return "Restore swap fails, rollback succeeds, handle reopens";
    case "RestoreSwapFailRollbackFailed": return "Restore swap fails, rollback fails, handle closes";
    case "RestoreComplete": return "Restore finishes swap and reopens live handle";
    case "Crash": return "process crashes";
    case "RecRollbackRemove": return "recovery removes installed path";
    case "RecRollbackRestore": return "recovery restores .previous copy";
    case "RecRollbackRemoveAbsent": return "recovery removes path absent before swap";
    case "RecCleanup": return "recovery removes .previous copy";
    case "RecFinish": return "recovery removes journal";
    default: return action;
  }
};
