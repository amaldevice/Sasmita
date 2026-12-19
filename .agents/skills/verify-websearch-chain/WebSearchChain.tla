---- MODULE WebSearchChain ----
\* Formal model of Sasmita's websearch provider health state machine and
\* chain refresh policy.
\*
\* Covers:
\*   - internal/websearch/chain_state.go (ProviderState, legalProviderTransitions,
\*     stateLocked, transitionLocked, applyError, NewWithHealth, ResetProviderHealth)
\*   - internal/appsvc/websearch.go (RefreshWithPolicy identity & key rotation reset)
EXTENDS TLC

VARIABLES
  enabled,         \* BOOLEAN: persisted enabled flag
  hasKey,          \* BOOLEAN: resolved credential present
  state,           \* "disabled" | "no_key" | "ready" | "cooling_down" | "disabled_for_session"
  cooldownActive,  \* BOOLEAN: now < cooldownUntil
  callInFlight,    \* BOOLEAN: a search call captured "ready" and is running
  startedState,    \* "none" | ProviderState: state observed when call started
  illegalEvent     \* BOOLEAN: set TRUE if an illegal transition fires

vars == <<enabled, hasKey, state, cooldownActive, callInFlight, startedState, illegalEvent>>

BaseState(e, k) ==
  IF ~e THEN "disabled"
  ELSE IF ~k THEN "no_key"
  ELSE "ready"

CanTransitionOn(s, ev) ==
  CASE s = "ready" -> ev \in {"auth", "config", "quota", "transient", "network", "success", "reset"}
    [] OTHER       -> ev = "reset"

Init ==
  /\ enabled \in {TRUE, FALSE}
  /\ hasKey \in {TRUE, FALSE}
  /\ state = BaseState(enabled, hasKey)
  /\ cooldownActive = FALSE
  /\ callInFlight = FALSE
  /\ startedState = "none"
  /\ illegalEvent = FALSE

\* Mirrors Chain.Search starting an attempt only when stateLocked returns "ready".
StartCall ==
  /\ ~callInFlight
  /\ state = "ready"
  /\ callInFlight' = TRUE
  /\ startedState' = state
  /\ UNCHANGED <<enabled, hasKey, state, cooldownActive, illegalEvent>>

\* Mirrors successful attempt: keeps provider ready.
CallSuccess ==
  /\ callInFlight
  /\ callInFlight' = FALSE
  /\ startedState' = "none"
  /\ UNCHANGED <<enabled, hasKey, state, cooldownActive, illegalEvent>>

\* Mirrors applyError(auth/config): moves ready -> disabled_for_session.
\* If another concurrent refresh/error already changed state, transitionLocked
\* returns ErrIllegalProviderTransition and applyError ignores it.
CallAuthOrConfigError ==
  /\ callInFlight
  /\ IF CanTransitionOn(state, "auth")
     THEN /\ state' = "disabled_for_session"
          /\ cooldownActive' = FALSE
     ELSE /\ UNCHANGED <<state, cooldownActive>>
  /\ callInFlight' = FALSE
  /\ startedState' = "none"
  /\ UNCHANGED <<enabled, hasKey, illegalEvent>>

\* Mirrors applyError(quota/transient/network): moves ready -> cooling_down.
CallCooldownError ==
  /\ callInFlight
  /\ IF CanTransitionOn(state, "quota")
     THEN /\ state' = "cooling_down"
          /\ cooldownActive' = TRUE
     ELSE /\ UNCHANGED <<state, cooldownActive>>
  /\ callInFlight' = FALSE
  /\ startedState' = "none"
  /\ UNCHANGED <<enabled, hasKey, illegalEvent>>

\* Mirrors lazy cooldown expiry inside stateLocked(id, now).
CooldownExpire ==
  /\ state = "cooling_down"
  /\ cooldownActive
  /\ cooldownActive' = FALSE
  /\ state' = BaseState(enabled, hasKey)
  /\ UNCHANGED <<enabled, hasKey, callInFlight, startedState, illegalEvent>>

\* Mirrors RefreshWithPolicy(..., HealthPolicyPreserve) when persisted identity
\* (enabled/secretRef/baseURL) is unchanged: cooldown and sticky disable survive.
RefreshPreserveSameIdentity ==
  /\ state \in {"cooling_down", "disabled_for_session"}
  /\ UNCHANGED vars

\* Mirrors RefreshWithPolicy(..., HealthPolicyPreserve) when enabled flips or
\* key rotates (appsvc drops prior[id] on identity change or calls ResetProviderHealth
\* on key digest rotation).
RefreshToggleEnabled ==
  /\ enabled' = ~enabled
  /\ state' = BaseState(enabled', hasKey)
  /\ cooldownActive' = FALSE
  /\ UNCHANGED <<hasKey, callInFlight, startedState, illegalEvent>>

RefreshRotateKey ==
  /\ hasKey' = ~hasKey
  /\ state' = BaseState(enabled, hasKey')
  /\ cooldownActive' = FALSE
  /\ UNCHANGED <<enabled, callInFlight, startedState, illegalEvent>>

\* Mirrors ResetSessionHealth / ResetProviderHealth / HealthPolicyReset.
ResetHealth ==
  /\ state \in {"cooling_down", "disabled_for_session"}
  /\ state' = BaseState(enabled, hasKey)
  /\ cooldownActive' = FALSE
  /\ UNCHANGED <<enabled, hasKey, callInFlight, startedState, illegalEvent>>

Next ==
  \/ StartCall
  \/ CallSuccess
  \/ CallAuthOrConfigError
  \/ CallCooldownError
  \/ CooldownExpire
  \/ RefreshPreserveSameIdentity
  \/ RefreshToggleEnabled
  \/ RefreshRotateKey
  \/ ResetHealth

Spec == Init /\ [][Next]_vars

\* ---- Invariants ----

CallOnlyStartedWhenReady ==
  callInFlight => startedState = "ready"

CooldownFlagMatchesState ==
  cooldownActive <=> (state = "cooling_down")

DisabledNeverReadyOrCooling ==
  ~enabled => state = "disabled"

NoKeyNeverReadyOrCooling ==
  (enabled /\ ~hasKey) => state = "no_key"

NoIllegalEvent ==
  ~illegalEvent

====
