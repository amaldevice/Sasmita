# S3 — model behaviour: meta-tools and visual-first (ticket #88)

## Gate definition

From [spike-plan.md](../spike-plan.md) (model target, "Perilaku model"):

- `find_tools` + `call_tool` success on 20 fixture tasks: **≥90%** and **≤5 points below native tools**.
- Visual-first compliance on 20 explanation prompts (call `render_ui`/`create_artifact` before the explanation): **≥90%**, with token and latency overhead recorded.
- Fallback when a model fails: mark it **limited support** and turn off the failing feature for that model. The `run_script` threshold (S4) waits on this gate.

## Harness (defined, not run)

`tests/integration/s3_live_test.go` carries `//go:build live`, so it is never part
of `go test ./...` or CI. It uses env-driven credentials:

```sh
SASMITA_S3_BASE_URL=https://api.example.test/v1 SASMITA_S3_KEY_ENV=MY_KEY \
SASMITA_S3_MODEL=some/model \
SASMITA_S3_KIND=openai-compatible \
go test -tags live -run TestS3LiveToolAndVisualFirst -count=1 -v -timeout 60m ./tests/integration/
```

`SASMITA_S3_KIND` also accepts `anthropic-compatible`; `SASMITA_S3_TASKS`
optionally shortens the 20-task tool set for a paid smoke run. The harness
drives the real application service:

- 20 fixed tasks (10 calculator, 10 `read_project_file` over fixture files)
  are run twice per model: once against the shell-shaped service with the
  meta-tools frozen into the tool list, once against a native-tool service
  whose prompt names the tool directly. A task passes when the expected real
  tool produced an executed tool event; the two rates give meta-tool success
  and the native comparison.
- 20 fixed explanation prompts are run against the meta-tool service. A prompt
  passes when the first executed tool is `render_ui` or `create_artifact` and
  it precedes the first text delta, matching "visual dulu, teks sesudahnya".
- The harness logs per-prompt outcomes and prints both rates against the
  thresholds above, then fails if any gate is below target.

## Honest status: NOT MEASURED

This machine has no live provider credentials for the S3 run, so **no model was
evaluated and no rate is claimed**. The harness is recorded as a benchmark
definition only. Only fake `httptest` providers were used locally; they verify
that the limited-support marking changes request bytes and blocks meta-tool
execution (`tests/integration/limited_support_seam1_test.go`), not how a real
model behaves.

## Marking policy

Until a live result exists, a model is marked from provider config (`.sasmita/config.json`):

```json
{
  "providers": {
    "p1": {
      "models": [{ "id": "some/model", "limitedSupport": true }]
    }
  }
}
```

`configfile.Model.LimitedSupport` → `model.ModelInfo.LimitedSupport` →
`desktop.ModelInfoDTO.limitedSupport` → `frontend/src/lib/connections.ts`.
The shell also feeds the configured IDs into `appsvc.Service`, which removes
`find_tools`/`call_tool` from that model's requests and replaces the visual-first
system instruction with the basic one. The Settings model list and the Mode chip
show "Dukungan terbatas" / "Limited support". Marking is data, never inferred
from a model name (TAD §9.1); change or clear it only on evidence from the live
harness or a provider's published metadata.

Still to do after a live run: record per-model rates, token and latency overhead,
and which models were marked; extend the same harness to OpenRouter/Claude/local
providers as for S2. See parent #63.
