---- MODULE ApprovalBinding ----
EXTENDS FiniteSets, Integers

\* A small model of the approval binding in internal/runtime/approvals.go.
\* Args, Policy and Chain are opaque tags: SHA-256 over this finite domain is
\* injective, so a tag stands for one exact argument set, snapshot or chain.
\* "shown" is the set of call pairs the user actually saw on a card;
\* "resolved" is the set of pairs with a persistent allow decision; "approved"
\* holds the chain-bound decisions that may create grants; "grants" is the set
\* of chain-bound project grants; "convAllow" is the process-local websearch
\* conversation allowance; "executed" is what the agent actually ran.

CONSTANTS Args, Policy, Chain, Tools, Decisions

VARIABLES curArgs, curPolicy, curChain, curTool, apStatus, apArgs, apPolicy, apChain,
          shown, resolved, approved, grants, executed,
          convAllow, convGrantPair, convExec, convExecHistory

vars == <<curArgs, curPolicy, curChain, curTool, apStatus, apArgs, apPolicy, apChain,
           shown, resolved, approved, grants, executed,
           convAllow, convGrantPair, convExec, convExecHistory>>

Pair(a, p) == <<a, p>>
Triple(a, p, c) == <<a, p, c>>
GrantPair(g) == <<g[1], g[2]>>

Init ==
  /\ curArgs = "a1"
  /\ curPolicy = "v1"
  /\ curChain = "h1"
  /\ curTool = "websearch"
  /\ apStatus = "none"
  /\ apArgs = "a1"
  /\ apPolicy = "v1"
  /\ apChain = "h1"
  /\ shown = {}
  /\ resolved = {}
  /\ approved = {}
  /\ grants = {}
  /\ executed = {}
  /\ convAllow = FALSE
  /\ convGrantPair = Pair("a1", "v1")
  /\ convExec = {}
  /\ convExecHistory = {}

\* Authorize: a card is opened for the exact current arguments, policy and
\* chain. Mirrors CreateApproval + OnPending.
OpenCard ==
  /\ apStatus \in {"none", "superseded"}
  /\ apStatus' = "pending"
  /\ apArgs' = curArgs
  /\ apPolicy' = curPolicy
  /\ apChain' = curChain
  /\ shown' = shown \union {Pair(curArgs, curPolicy)}
  /\ UNCHANGED <<curArgs, curPolicy, curChain, curTool,
                 resolved, approved, grants, executed,
                 convAllow, convGrantPair, convExec, convExecHistory>>

\* A stale pending card is superseded before a new one is opened.
Supersede ==
  /\ apStatus = "pending"
  /\ apStatus' = "superseded"
  /\ UNCHANGED <<curArgs, curPolicy, curChain, curTool, apArgs, apPolicy, apChain,
                 shown, resolved, approved, grants, executed,
                 convAllow, convGrantPair, convExec, convExecHistory>>

\* Resolve: exact echoed arguments and a still-current policy snapshot are
\* required. "always" creates a chain-bound grant; "allow_conversation" sets a
\* process-local websearch bypass without making the triggering call resolvable
\* (decisionResult denies allow_conversation).
ResolveCard(d, echoed) ==
  /\ apStatus = "pending"
  /\ echoed = apArgs
  /\ curPolicy = apPolicy
  /\ d \in Decisions
  /\ apStatus' = "resolved"
  /\ resolved' = IF d \in {"allow_once", "always"}
                 THEN resolved \union {Pair(apArgs, apPolicy)}
                 ELSE resolved
  /\ approved' = IF d = "always"
                 THEN approved \union {Triple(apArgs, apPolicy, apChain)}
                 ELSE approved
  /\ grants' = IF d = "always"
               THEN grants \union {Triple(apArgs, apPolicy, apChain)}
               ELSE grants
  /\ convAllow' = IF d = "allow_conversation" /\ curTool = "websearch"
                  THEN TRUE ELSE convAllow
  /\ convGrantPair' = IF d = "allow_conversation" /\ curTool = "websearch"
                      THEN Pair(apArgs, apPolicy) ELSE convGrantPair
  /\ UNCHANGED <<curArgs, curPolicy, curChain, curTool, apArgs, apPolicy, apChain,
                 shown, executed, convExec, convExecHistory>>

\* A resumed run reuses a resolved decision or a chain-fresh grant, then runs.
Execute ==
  /\ apStatus = "resolved"
  /\ \/ Pair(curArgs, curPolicy) \in resolved
     \/ Triple(curArgs, curPolicy, curChain) \in grants
  /\ executed' = executed \union {Pair(curArgs, curPolicy)}
  /\ apStatus' = "none"
  /\ UNCHANGED <<curArgs, curPolicy, curChain, curTool, apArgs, apPolicy, apChain,
                 shown, resolved, approved, grants,
                 convAllow, convGrantPair, convExec, convExecHistory>>

\* The pre-policy short circuit for "Allow for this conversation". It is keyed
\* by conversation, not by arguments or policy: later websearch calls in the
\* same process bypass approval even after the request or policy changes.
UseConversationAllow ==
  /\ convAllow
  /\ curTool = "websearch"
  /\ convExec' = convExec \union {Pair(curArgs, curPolicy)}
  /\ convExecHistory' = convExecHistory \union {Pair(curArgs, curPolicy)}
  /\ executed' = executed \union {Pair(curArgs, curPolicy)}
  /\ UNCHANGED <<curArgs, curPolicy, curChain, curTool, apStatus, apArgs, apPolicy,
                 apChain, shown, resolved, approved, grants,
                 convAllow, convGrantPair>>

\* The model or the user changes the request or tool after a card was shown.
SetArgs ==
  /\ \E a \in Args: curArgs' = a
  /\ UNCHANGED <<curPolicy, curChain, curTool, apStatus, apArgs, apPolicy, apChain,
                 shown, resolved, approved, grants, executed,
                 convAllow, convGrantPair, convExec, convExecHistory>>

SetTool ==
  /\ \E t \in Tools: curTool' = t
  /\ UNCHANGED <<curArgs, curPolicy, curChain, apStatus, apArgs, apPolicy, apChain,
                 shown, resolved, approved, grants, executed,
                 convAllow, convGrantPair, convExec, convExecHistory>>

\* A policy deployment changes the snapshot; it does not clear a conversation
\* allowance in the current code.
BumpPolicy ==
  /\ curPolicy' = "v2"
  /\ UNCHANGED <<curArgs, curChain, curTool, apStatus, apArgs, apPolicy, apChain,
                 shown, resolved, approved, grants, executed,
                 convAllow, convGrantPair, convExec, convExecHistory>>

\* A provider-chain change revokes websearch grants without a policy change.
BumpChain ==
  /\ curChain' = IF curChain = "h1" THEN "h2" ELSE "h1"
  /\ UNCHANGED <<curArgs, curPolicy, curTool, apStatus, apArgs, apPolicy, apChain,
                 shown, resolved, approved, grants, executed,
                 convAllow, convGrantPair, convExec, convExecHistory>>

\* A restart clears process-local waiters and conversation allowance only.
\* Approvals, grants and their bindings persist in SQLite.
Restart ==
  /\ convAllow' = FALSE
  /\ convExec' = {}
  /\ UNCHANGED <<curArgs, curPolicy, curChain, curTool, apStatus, apArgs, apPolicy,
                 apChain, shown, resolved, approved, grants, executed, convGrantPair, convExecHistory>>

Next == OpenCard
     \/ Supersede
     \/ (\E d \in Decisions, e \in Args: ResolveCard(d, e))
     \/ Execute
     \/ UseConversationAllow
     \/ SetArgs
     \/ SetTool
     \/ BumpPolicy
     \/ BumpChain
     \/ Restart

Spec == Init /\ [][Next]_vars

\* Only a call that was shown and decided or granted, or that ran under an
\* explicitly granted conversation allowance, may execute.
NoStaleAuthority ==
  executed \subseteq (resolved \union { GrantPair(g) : g \in grants } \union convExecHistory)

\* A persistent decision can only bind to a pair that was shown on a card.
ResolvedWasShown == resolved \subseteq shown

\* A chain-bound grant cannot be wider than the decision that created it.
GrantMatchesDecision == grants \subseteq approved

\* A conversation allowance can only come from a decision on a shown card.
ConversationAllowWasShown == convAllow => convGrantPair \in shown

\* A call cannot run under a conversation allowance after that allowance was
\* cleared by a restart.
ConversationExecNeedsAllow == convExec /= {} => convAllow = TRUE

\* TLC bound: at most one distinct pair in each history. Invariants are checked
\* past this bound.
StateBound ==
  /\ Cardinality(resolved) <= 1
  /\ Cardinality(grants) <= 1
  /\ Cardinality(executed) <= 1
  /\ Cardinality(shown) <= 1
  /\ Cardinality(convExec) <= 1
  /\ Cardinality(convExecHistory) <= 1

====
