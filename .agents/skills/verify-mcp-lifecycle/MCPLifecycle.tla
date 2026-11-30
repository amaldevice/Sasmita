---- MODULE MCPLifecycle ----
EXTENDS FiniteSets, Integers

\* Faithful bounded model of one MCP server's lifecycle in internal/mcp/manager.go
\* and internal/domain/mcp.go.

VARIABLES enabled, hasSession, hasError, closed, waitingCalls, executedWhileDisabled

vars == <<enabled, hasSession, hasError, closed, waitingCalls, executedWhileDisabled>>

ListStatus ==
  IF hasError THEN "error"
  ELSE IF hasSession THEN "connected"
  ELSE IF enabled THEN "enabled"
  ELSE "disabled"

Init ==
  /\ enabled = FALSE
  /\ hasSession = FALSE
  /\ hasError = FALSE
  /\ closed = FALSE
  /\ waitingCalls = 0
  /\ executedWhileDisabled = FALSE

\* Manager.Test on success: works even when disabled, disconnects before returning,
\* and deletes any prior error from m.errors.
TestSuccess ==
  /\ ~closed
  /\ hasError' = FALSE
  /\ UNCHANGED <<enabled, hasSession, closed, waitingCalls, executedWhileDisabled>>

\* Manager.Test on failure: sets m.errors[id] even when server is disabled.
TestFail ==
  /\ ~closed
  /\ hasError' = TRUE
  /\ UNCHANGED <<enabled, hasSession, closed, waitingCalls, executedWhileDisabled>>

\* Manager.Enable: sets Enabled = true and deletes m.errors[id].
Enable ==
  /\ ~closed
  /\ ~enabled
  /\ enabled' = TRUE
  /\ hasError' = FALSE
  /\ UNCHANGED <<hasSession, closed, waitingCalls, executedWhileDisabled>>

\* Manager.Disable: closes any live session and sets Enabled = false.
\* True to current code: it does NOT delete m.errors[id].
Disable ==
  /\ ~closed
  /\ enabled
  /\ enabled' = FALSE
  /\ hasSession' = FALSE
  /\ UNCHANGED <<hasError, closed, waitingCalls, executedWhileDisabled>>

\* Manager.CallTool (first half): checks server.Enabled and Manager.closed,
\* connects lazily if needed, and queues on conn.sem.
StartCall ==
  /\ ~closed
  /\ enabled
  /\ waitingCalls = 0
  /\ hasSession' = TRUE
  /\ waitingCalls' = 1
  /\ UNCHANGED <<enabled, hasError, closed, executedWhileDisabled>>

\* Manager.CallTool (second half): rechecks current == conn (m.sessions[id])
\* after acquiring conn.sem.
FinishCall ==
  /\ waitingCalls = 1
  /\ waitingCalls' = 0
  /\ IF hasSession
     THEN executedWhileDisabled' = (~enabled \/ executedWhileDisabled)
     ELSE executedWhileDisabled' = executedWhileDisabled
  /\ UNCHANGED <<enabled, hasSession, hasError, closed>>

\* Manager.reapIdle closes idle sessions from m.sessions.
ReapIdle ==
  /\ ~closed
  /\ hasSession
  /\ hasSession' = FALSE
  /\ UNCHANGED <<enabled, hasError, closed, waitingCalls, executedWhileDisabled>>

\* Manager.Close shuts down all sessions on app exit.
CloseManager ==
  /\ ~closed
  /\ closed' = TRUE
  /\ hasSession' = FALSE
  /\ UNCHANGED <<enabled, hasError, waitingCalls, executedWhileDisabled>>

Done ==
  /\ closed
  /\ ~hasSession
  /\ waitingCalls = 0
  /\ UNCHANGED vars

Next == TestSuccess
     \/ TestFail
     \/ Enable
     \/ Disable
     \/ StartCall
     \/ FinishCall
     \/ ReapIdle
     \/ CloseManager
     \/ Done

Spec == Init /\ [][Next]_vars

DisabledNeverExecutes == ~executedWhileDisabled

ClosedHasNoSessions == closed => ~hasSession

DisabledNotShownAsError == (~enabled) => (ListStatus /= "error")

====
