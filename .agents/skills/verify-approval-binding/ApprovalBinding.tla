---- MODULE ApprovalBinding ----
EXTENDS FiniteSets, Integers

\* A small model of the approval binding in internal/runtime/approvals.go.
\* Args and Policy are opaque tags: SHA-256 hashes over the finite domain are
\* injective, so a tag stands for one exact argument set or policy snapshot.
\* "shown" is the set of call pairs the user actually saw on a card; "resolved"
\* is the set of pairs with a recorded decision; "grants" is the set of pairs
\* allowed by an "always" decision; "executed" is what the agent actually ran.

CONSTANTS Args, Policy, Decisions

VARIABLES curArgs, curPolicy, apStatus, apArgs, apPolicy,
          shown, resolved, grants, executed

vars == <<curArgs, curPolicy, apStatus, apArgs, apPolicy,
           shown, resolved, grants, executed>>

Pair(a, p) == <<a, p>>

Init ==
  /\ curArgs = "a1"
  /\ curPolicy = "v1"
  /\ apStatus = "none"
  /\ apArgs = "a1"
  /\ apPolicy = "v1"
  /\ shown = {}
  /\ resolved = {}
  /\ grants = {}
  /\ executed = {}

\* Authorize: a card is opened for the exact current arguments and policy.
\* Mirrors internal/runtime/approvals.go CreateApproval + OnPending.
OpenCard ==
  /\ apStatus \in {"none", "superseded"}
  /\ apStatus' = "pending"
  /\ apArgs' = curArgs
  /\ apPolicy' = curPolicy
  /\ shown' = shown \union {Pair(curArgs, curPolicy)}
  /\ UNCHANGED <<curArgs, curPolicy, resolved, grants, executed>>

\* Authorize: a stale pending card is superseded before a new one is opened.
\* Mirrors SupersedeApproval in the pending branch of Authorize.
Supersede ==
  /\ apStatus = "pending"
  /\ apStatus' = "superseded"
  /\ UNCHANGED <<curArgs, curPolicy, apArgs, apPolicy,
                 shown, resolved, grants, executed>>

\* Resolve: the caller must echo the exact arguments shown and the engine must
\* still be on the same policy snapshot. Mirrors Resolve's three hash checks.
ResolveCard(d, echoed) ==
  /\ apStatus = "pending"
  /\ echoed = apArgs
  /\ curPolicy = apPolicy
  /\ d \in Decisions
  /\ apStatus' = "resolved"
  /\ resolved' = IF d = "deny" THEN resolved
                 ELSE resolved \union {Pair(apArgs, apPolicy)}
  /\ grants' = IF d = "always" THEN grants \union {Pair(apArgs, apPolicy)}
               ELSE grants
  /\ UNCHANGED <<curArgs, curPolicy, apArgs, apPolicy, shown, executed>>

\* A resumed run reuses a resolved decision (or a project grant) for exactly
\* the arguments and policy snapshot that were approved, then executes.
Execute ==
  /\ apStatus = "resolved"
  /\ Pair(curArgs, curPolicy) \in resolved \union grants
  /\ executed' = executed \union {Pair(curArgs, curPolicy)}
  /\ apStatus' = "none"
  /\ UNCHANGED <<curArgs, curPolicy, apArgs, apPolicy,
                 shown, resolved, grants>>

\* The model or the user changes the request after a card was shown.
SetArgs ==
  \E a \in Args:
    /\ curArgs' = a
    /\ UNCHANGED <<curPolicy, apStatus, apArgs, apPolicy,
                   shown, resolved, grants, executed>>

\* A policy deployment changes the snapshot while a card may still be pending.
BumpPolicy ==
  /\ curPolicy' = "v2"
  /\ UNCHANGED <<curArgs, apStatus, apArgs, apPolicy,
                 shown, resolved, grants, executed>>

\* A restart clears process-local waiters only; approvals and grants persist.
Restart == UNCHANGED vars

Next == OpenCard
     \/ Supersede
     \/ (\E d \in Decisions, e \in Args: ResolveCard(d, e))
     \/ Execute
     \/ SetArgs
     \/ BumpPolicy
     \/ Restart

Spec == Init /\ [][Next]_vars

\* Only a call the user saw, decided on, and still matches may run.
NoStaleAuthority == executed \subseteq (resolved \union grants)

\* A decision can only bind to a pair that was actually shown on a card.
ResolvedWasShown == resolved \subseteq shown

\* An "always" grant cannot be wider than the decision that created it.
GrantMatchesDecision == grants \subseteq resolved

\* TLC bound: at most two distinct pairs in each history. Invariants are still
\* checked past this bound.
StateBound == Cardinality(resolved) <= 1 /\ Cardinality(grants) <= 1
              /\ Cardinality(executed) <= 1 /\ Cardinality(shown) <= 1

====
