# S2 — adapters + prompt cache (ticket #17)

## Live result: Orvix, 2026-11-29

Measured with `tests/integration/s2_live_test.go` (build tag `live`): a 30-turn
conversation on neural-network training through the real application service
and OpenAI-compatible adapter, built-in tools enabled as in the shell, no
compaction budget. Provider `https://api.orvix.id/v1`, model
`orvix/deepseek-v4.1-flash`. Usage is the provider-reported sum per run.

**Turns 3–30: 1,611,887 of 1,723,385 input tokens served from cache = 93.5%.
Gate (≥80% from turn 3) passes for this provider and model.**

| Turn | Input | Cached | Hit |
|---:|---:|---:|---:|
| 1 | 7,586 | 6,656 | 87.7% |
| 2 | 8,269 | 4,203 | 50.8% |
| 3 | 10,576 | 6,431 | 60.8% |
| 4 | 13,630 | 10,748 | 78.9% |
| 5 | 11,253 | 9,174 | 81.5% |
| 6 | 19,889 | 17,710 | 89.0% |
| 7 | 23,495 | 17,988 | 76.6% |
| 8 | 27,282 | 23,649 | 86.7% |
| 9 | 31,528 | 25,673 | 81.4% |
| 10 | 35,925 | 32,117 | 89.4% |
| 11 | 39,601 | 35,819 | 90.4% |
| 12 | 43,412 | 39,483 | 90.9% |
| 13 | 47,768 | 44,916 | 94.0% |
| 14 | 51,707 | 46,797 | 90.5% |
| 15 | 55,805 | 49,123 | 88.0% |
| 16 | 59,824 | 57,145 | 95.5% |
| 17 | 63,565 | 60,919 | 95.8% |
| 18 | 67,679 | 64,903 | 95.9% |
| 19 | 72,047 | 64,355 | 89.3% |
| 20 | 76,676 | 71,980 | 93.9% |
| 21 | 81,614 | 77,340 | 94.8% |
| 22 | 86,026 | 83,760 | 97.4% |
| 23 | 90,448 | 84,554 | 93.5% |
| 24 | 95,060 | 91,080 | 95.8% |
| 25 | 99,280 | 94,791 | 95.5% |
| 26 | 103,800 | 99,951 | 96.3% |
| 27 | 107,887 | 103,610 | 96.0% |
| 28 | 111,962 | 108,480 | 96.9% |
| 29 | 116,082 | 111,895 | 96.4% |
| 30 | 79,564 | 77,496 | 97.4% |

Observations:

- Turns 2–7 hover around 50–90%: the provider's cache warms in steps, and each
  turn appends new content after the cached prefix. From turn 8 every turn is
  above 80%, and from turn 16 above 89%.
- Turn 30 reports fewer input tokens than turn 29. No compaction budget was
  set, so this is not compaction; the cause was not identified (the per-run sum
  hides per-step usage).
- An earlier run on the same day failed at turn 23 with a provider-side error,
  `400 pool timed out while waiting for an open connection`. Turns 3–22 of that
  run cached 87.6%. The OpenAI-compatible adapter does not retry, unlike the
  Anthropic-compatible one; a provider-side 400 is not retried by design.
- Still open: DeepSeek direct and OpenRouter, the providers named in the gate.

Reproduce (paid calls):

```sh
SASMITA_S2_BASE_URL=https://api.orvix.id/v1 SASMITA_S2_KEY_ENV=ORVIX_API_KEY \
SASMITA_S2_MODEL=orvix/deepseek-v4.1-flash \
go test -tags live -run TestS2LiveCacheHit -count=1 -v -timeout 40m ./tests/integration/
```

## Gate status — honest

The S2 gate (`docs/spike-plan.md:71`) needs a real 30+ turn session on DeepSeek,
OpenRouter and Claude with ≥80% cache hit from turn 3. This machine has no provider
credentials or live endpoints, so **the hit-rate gate was not measured**. No number
is claimed here. The pre-decided fallback from `docs/spike-plan.md:82` was applied
proactively: *fix the adapters, do not change the architecture*. Only fake
`httptest` providers were used; they verify request-byte invariants, not provider
behavior.

One unverified compatibility risk: the Anthropic Messages API has no official
top-level `session_id`. We emit the hashed key there for Anthropic-compatible
gateways that use it for sticky routing (e.g. OpenRouter), as required by the
ticket. Without live credentials we could not check whether a strict Anthropic
endpoint rejects unknown fields; if it does, move it to a gateway-specific
header/field in a follow-up. No architecture change is needed.

## The breakpoint / golden-prefix tension

A 5m breakpoint must sit on the **last content block**. On the next turn that
block is no longer last, so moving the marker rewrites bytes of a previously
sent request. A full-wire golden prefix and a moving last-block breakpoint are
therefore mutually exclusive unless we accumulate markers — which would exceed
Anthropic's four-breakpoint limit and still rewrite bytes on rotation.

**Decision:** the prefix invariant is defined over the *canonical request* —
the exact same request with `cache_control` decorations removed — and is
asserted over those bytes minus the trailing `]}` envelope, matching ticket #15.
Breakpoints are wire-only decorations applied at encode time; they are never
stored in canonical history and never replayed. Raw provider content blocks are
stored verbatim (thinking, signatures, tool_use, original key order) and replayed
byte-identically.

Consequences:

- OpenAI-compatible requests have no explicit breakpoints, so canonical bytes
  **are** the full wire bytes and the full wire golden prefix holds as well.
- Anthropic wire bytes legitimately differ across turns by breakpoint movement
  and appended messages; the canonical prefix never changes. A test asserts
  `strip(wire) == canonical` so the decorations cannot leak into stored history.
- Compaction remains the only allowed prefix reset (ADR-0001); no keepalive
  request is ever sent, so turn count equals request count.

Breakpoint rules implemented: 1h at the end of the static system block, 5m on
the last block, a third at the 20th-from-last block only when a turn adds more
than 20 blocks (Anthropic lookback limit), and nothing else.

System instruction is a constant with no date, cwd, git state or workspace
value; dynamic information is appended only as a tail context note on the new
user turn and becomes canonical history once sent.

## Evidence

- `go test ./... -count=1` — all packages pass.
- Seam 1: `tests/integration/layout_seam1_test.go` asserts canonical golden
  prefix for both adapters, hashed `prompt_cache_key`/`session_id`, breakpoints,
  raw block replay through SQLite, provider-specific usage fields and no
  keepalive requests.
- Adapter level: `internal/model/adapters/{openai,anthropic}/layout_test.go`
  assert exact wire bytes, breakpoint counts and usage field parsing.
