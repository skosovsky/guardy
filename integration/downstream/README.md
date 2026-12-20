# Optional downstream adapters

This module composes guardy with the real tool execution and producer stream APIs.
Install it separately:

```sh
go get github.com/skosovsky/guardy/integration/downstream
```

Core has no dependency on this module or its external runtimes. Sources and
published dependencies are selected in `conformance.json` and `go.mod`.

## Arguments

```go
binder, err := downstream.NewArgsBinder[Request](rawGuard, finalGuard, scopeFactory)
if err != nil { return err }
spec.ArgsBinder = binder
```

Use `NewJSONArgsBinder(rawGuard, finalGuard, scopeFactory, checker)` for dynamic
objects. Pass finalGuard only as a positional argument. Combine multiple checks
in one `guardy.WithSequential` pipeline. An extra `WithArgsFinalGuard` fails
construction with a wrapped `ConfigurationError` (code `duplicate`).
Final guard is required and must not transform bytes. It runs after all
binding hooks and canonical encoding. The adapter additionally checks the actual
`req.Manifest.Parameters`, because custom binding bypasses default schema checks.
Schema resources must be embedded; fetching remote references is unsupported.
Compilation of the manifest schema is currently per invocation, with no shared
mutable cache. Custom codecs must encode the bound value faithfully.

Before, a raw return from a custom binder:

```go
args, err := pipeline.Validate(ctx, scope, string(req.Input.ArgsJSON))
if err != nil { return toolsy.ValidatedArgs[Request]{}, err }
```

could turn execution faults into argument validation failures and discard their
cause. Use the binder above, or `MapArgsError(err)` in custom pre-handler glue.
Deny maps to `POLICY_DENIED`, correction to retryable `VALIDATION_FAILED`, fault
and cancellation to `INTERNAL`, deadline to `TIMEOUT`. Cancellation remains
identifiable with `errors.Is`; original `PolicyFailure` remains available with
`errors.As`. Public copy is static, bounded to 128 bytes, and omits diagnostic
payload, feedback and causes. Host controls correction budgets and scheduling.

Downstream `ValidatedArgs.Value` and `Raw` are canonical sanitized data.
Guardy's original `Raw` is diagnostic input; manual glue must copy `SanitizedRaw`.
Do not mutate args through a later `ArgValidator`/policy callback. On resume invoke
again with current facts and exact args; the adapter issues no approval grants.
The [executable example](example_test.go) builds a real tool and emits `"safe"`.

## Text streams

```go
// stream was created by the producer with the invocation context.
release, err := downstream.ConsumeTextStream(ctx, stream, sink, streamConfig)
// Route distinguishes incomplete/refusal/paused/tool_calls from producer,
// cancellation and delivery failures. Outcome counts actual released bytes.
```

Use explicit `ReleaseWholeResponse` for whole-value approval. `Complete` is called
only after a completed lifecycle and provider outcome, including trailing errors
and final validation. `StreamFinish`, EOF, observer or finalizer copy do not grant
release or sanitize content. Only processor writes reach the sink. Handles are
single use; paused work requires a new producer invocation and fresh host checks.

Progressive profiles are explicit. They can leave an irreversible prefix on a
later refusal/error. Sink short writes/errors preserve released-byte counters and
never replay. Only text content is supported; reasoning, media and tool-call
content fail closed. The tool-call terminal route is for host handling, not tool
execution. No automatic fallback, multimodal projection or provider invocation is
installed. Sources/callbacks must cooperate with cancellation; use the same
invocation context when constructing and consuming the producer handle.

## Results, restore and host facts

`ResultValidator` is reject-only and runs after the effect. Preserve its
noncorrectable `ResultContractError`; never remap it as an argument correction or
rerun the handler. To transform an output, guard its value before returning a tool
result and deliver the approved destination projection. Carry effect/control
metadata separately for the host; serialize only the approved wire payload,
never the result/chunk/guard wrapper as a whole. `recipes_test.go` exercises this
through real tool execution with effect counters and sink assertions.

The restore recipe in `recipes_test.go` uses host-owned recipient/session/expiry
checks before vault lookup, then fresh facts and destination policy after restore.
Tokens are keys, not permissions. Vault lifecycle/isolation, authorization and
atomic action binding belong to the host. Claims in model input, summaries and
nested outputs never populate trusted scope facts. The fixture is deterministic,
in-memory host wiring, not a production IAM/storage implementation.

## Conformance

Run `make test-integration` for real argument/producer boundary contracts and
`make test-e2e` for complete host recipes. Go tooling integration tests also execute
both suites against the exact peer source revisions and published versions in
`conformance.json`, using isolated consumers with GOWORK=off. Missing dependencies
fail the selected tests. The Make runner requires Python 3.9+. It needs no sibling checkout.

The local and source profiles use an isolated copy of the current Guardy tree.
The local profile checks resolved published peer versions. The source profile
checks pinned peer revisions. The historical profile runs the original
downstream v0.14.3 archive with its own tests and dependencies, without
replacements. A separate candidate artifact
fixture runs the same semantic suites against unpublished guardy module ZIPs.
Neither check publishes production tags or invokes live providers.
