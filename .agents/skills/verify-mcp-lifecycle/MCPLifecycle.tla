---- MODULE MCPLifecycle ----
EXTENDS FiniteSets, Integers

\* Bounded model of one MCP server's lifecycle after ticket #124.
\* Mirrors internal/mcp/manager.go: explicit server state, a generation token,
\* a single semaphore-waiting call, a Test that commits only while current, and
\* an idle reaper that never closes a session with queued/in-flight calls.

VARIABLES enabled, state, gen, hasError, hasSession, closed,
          waitingCalls, inFlight, executedWhileDisabled, testInFlight, testGen

vars == <<enabled, state, gen, hasError, hasSession, closed,
          waitingCalls, inFlight, executedWhileDisabled, testInFlight, testGen>>

\* ListStatus derives the Settings status. A disabled server never shows error.
ListStatus ==
  IF ~enabled THEN "disabled"
  ELSE IF hasError THEN "error"
  ELSE IF hasSession THEN "connected"
  ELSE "enabled"

\* gen is monotonic but bounded so TLC explores a finite graph.
Bump(g) == IF g < 3 THEN g + 1 ELSE g

Init ==
  /\ enabled = FALSE
  /\ state = "disabled"
  /\ gen = 0
  /\ hasError = FALSE
  /\ hasSession = FALSE
  /\ closed = FALSE
  /\ waitingCalls = 0
  /\ inFlight = 0
  /\ executedWhileDisabled = FALSE
  /\ testInFlight = 0
  /\ testGen = 0

\* Test performs network I/O before it commits. Capture the generation now.
TestStart ==
  /\ ~closed
  /\ testInFlight = 0
  /\ testInFlight' = 1
  /\ testGen' = gen
  /\ UNCHANGED <<enabled, state, gen, hasError, hasSession, closed,
                 waitingCalls, inFlight, executedWhileDisabled>>

\* A fresh success clears the recorded error; a stale one is discarded.
TestOK ==
  /\ testInFlight = 1
  /\ ~closed
  /\ testGen = gen
  /\ state /= "removed"
  /\ testInFlight' = 0
  /\ hasError' = FALSE
  /\ state' = state
  /\ UNCHANGED <<enabled, gen, hasSession, closed, waitingCalls, inFlight,
                 executedWhileDisabled, testGen>>

\* A fresh failure on an enabled server records the error. If Disable/Enable/
\* Remove/Close bumped gen while the test ran, nothing is committed.
TestFail ==
  /\ testInFlight = 1
  /\ ~closed
  /\ testInFlight' = 0
  /\ IF testGen = gen /\ enabled /\ state /= "removed" /\ state /= "disabled"
     THEN /\ hasError' = TRUE
          /\ state' = state
     ELSE /\ hasError' = hasError
          /\ state' = state
  /\ UNCHANGED <<enabled, gen, hasSession, closed, waitingCalls, inFlight,
                 executedWhileDisabled, testGen>>

\* Enable persists the flag, clears the error and invalidates in-flight work.
Enable ==
  /\ ~closed
  /\ state \in {"disabled", "error", "enabled"}
  /\ enabled' = TRUE
  /\ state' = "enabled"
  /\ hasError' = FALSE
  /\ gen' = Bump(gen)
  /\ UNCHANGED <<hasSession, closed, waitingCalls, inFlight,
                 executedWhileDisabled, testInFlight, testGen>>

\* Disable persists the flag, clears the error, fails queued calls and closes
\* the session. A disabled server can never surface an error afterwards.
Disable ==
  /\ ~closed
  /\ state /= "removed"
  /\ enabled' = FALSE
  /\ state' = "disabled"
  /\ hasSession' = FALSE
  /\ hasError' = FALSE
  /\ waitingCalls' = 0
  /\ inFlight' = 0
  /\ gen' = Bump(gen)
  /\ UNCHANGED <<closed, executedWhileDisabled, testInFlight, testGen>>

\* Remove is terminal for the server and discards every in-flight outcome.
Remove ==
  /\ ~closed
  /\ enabled' = FALSE
  /\ state' = "removed"
  /\ hasSession' = FALSE
  /\ hasError' = FALSE
  /\ waitingCalls' = 0
  /\ inFlight' = 0
  /\ gen' = Bump(gen)
  /\ testInFlight' = 0
  /\ UNCHANGED <<closed, executedWhileDisabled, testGen>>

\* CallTool reserves a semaphore slot under the manager guard, connecting
\* lazily only from a state that permits execution.
StartCall ==
  /\ ~closed
  /\ enabled
  /\ state \in {"enabled", "connected", "error"}
  /\ waitingCalls = 0
  /\ hasSession' = TRUE
  /\ state' = "connected"
  /\ waitingCalls' = 1
  /\ UNCHANGED <<enabled, gen, hasError, closed, inFlight,
                 executedWhileDisabled, testInFlight, testGen>>

\* After acquiring conn.sem the call rechecks state/session. It executes only
\* if the session is still current; otherwise it fails closed.
BeginCall ==
  /\ waitingCalls = 1
  /\ waitingCalls' = 0
  /\ inFlight' = 1
  /\ IF hasSession /\ state = "connected" /\ ~closed
     THEN executedWhileDisabled' = (~enabled \/ executedWhileDisabled)
     ELSE executedWhileDisabled' = executedWhileDisabled
  /\ UNCHANGED <<enabled, state, gen, hasError, hasSession, closed,
                 testInFlight, testGen>>

EndCall ==
  /\ inFlight = 1
  /\ inFlight' = 0
  /\ UNCHANGED <<enabled, state, gen, hasError, hasSession, closed,
                 waitingCalls, executedWhileDisabled, testInFlight, testGen>>

\* reapIdle only touches a connected session with no queued or in-flight call.
ReapIdle ==
  /\ ~closed
  /\ hasSession
  /\ state = "connected"
  /\ waitingCalls = 0
  /\ inFlight = 0
  /\ hasSession' = FALSE
  /\ state' = "enabled"
  /\ gen' = Bump(gen)
  /\ UNCHANGED <<enabled, hasError, closed, waitingCalls, inFlight,
                 executedWhileDisabled, testInFlight, testGen>>

\* Close fails every late operation closed and drains all calls.
CloseManager ==
  /\ ~closed
  /\ closed' = TRUE
  /\ hasSession' = FALSE
  /\ hasError' = FALSE
  /\ waitingCalls' = 0
  /\ inFlight' = 0
  /\ testInFlight' = 0
  /\ gen' = Bump(gen)
  /\ UNCHANGED <<enabled, state, executedWhileDisabled, testGen>>

\* Self-loop keeps TLC's deadlock check satisfiable after shutdown.
Done ==
  /\ closed
  /\ ~hasSession
  /\ waitingCalls = 0
  /\ inFlight = 0
  /\ UNCHANGED vars

Next == TestStart
     \/ TestOK
     \/ TestFail
     \/ Enable
     \/ Disable
     \/ Remove
     \/ StartCall
     \/ BeginCall
     \/ EndCall
     \/ ReapIdle
     \/ CloseManager
     \/ Done

Spec == Init /\ [][Next]_vars

\* Named invariants kept unchanged from the buggy model.
DisabledNeverExecutes == ~executedWhileDisabled

ClosedHasNoSessions == closed => ~hasSession

DisabledNotShownAsError == (~enabled) => (ListStatus /= "error")

\* Strengthened invariants for ticket #124.
NoReapWhileWaiting == (waitingCalls > 0 \/ inFlight > 0) => hasSession

NoStaleErrorResurrection == (closed \/ ~enabled \/ state = "removed") => ~hasError

====
