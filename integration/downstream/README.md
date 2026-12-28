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

Use the adapters above or `MapArgsError(err)` for custom pre-handler glue.
For joined errors a deadline takes priority, followed by cancellation,
unknown or system failure, then denial. Only a set of corrections permits
retry. Each policy decision classifies its own branch, including its
diagnostic cause. Context deadlines and cancellation apply across the tree.
A completed denial or fault attached to a scope factory error through
`WithCompletedObservations` overrides a nested correction. A successful
observation cannot make an unknown error retryable.
A recovered validator or default JSON codec panic is a fault even when
its panic value requests a correction. Decode and post-bind corrections
retain the original error for trusted inspection through `errors.Is` and `errors.As`.
Returning an unclassified error directly can lose its cause at the tool boundary.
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

### Resuming an approved update

For each call, load fresh host facts, check the raw input, decode it and run
post-bind hooks. Encode the resulting value, run the one read-only final
guard and check `req.Manifest.Parameters` on those exact bytes. Any later
change requires repeating that sequence. toolsy checks grants and executes
the handler. The host decides access independently, including for nil and
empty permission sets. prompty coordinates the batch.

The [host example](example_test.go) uses `WithArgsCodec` for an update with
`Recipients []string`. Ordinary `omitempty` would collapse two distinct actions.

| Input | Intended effect | Canonical approval bytes |
| --- | --- | --- |
| `{"amount":10}` | Leave recipients unchanged | `{"amount":10}` |
| `{"amount":10,"recipients":[]}` | Clear recipients | `{"amount":10,"recipients":[]}` |

The host supplies an immutable operation ID and an approved snapshot from
trusted state. Construct a fresh wrapper per invocation. Only the initial
request uses nil approval. Stop a resume if the snapshot, grant ID or stored grant is unavailable.
The in-memory example checks presence before entering the profile, since
a missing grant would otherwise trigger another approval request. Only
toolsy can claim the grant and check its binding and validity.
The wrapper compares the current operation ID, canonical argument bytes
and serialized schema after the last transforming middleware. It never
issues a grant. A mismatch stops before the execution profile. A matching
request still needs an unexpired grant for the current subject and scope.

Run `go test -race -tags=integration -run TestIntegrationApprovalAfterLastEdit .`
for the actual registry and operation store. The test uses one isolated host
per scenario and sequential attempts. Keep the snapshot and callback state
invocation-local when dispatching concurrently. The example uses synthetic
non-sensitive data for display. Keep diagnostics and raw secrets out of
approval prompts and operation identifiers.

## Checked text delivery

For one answer, follow [Example_checkedResponse](response_example_test.go).
Check Execute's error, a non-nil response and OutcomeCompleted **before**
Response.StrictText. Then pass the text to Guardy. In prompty v0.17.3,
GenerateText can return a refused or incomplete fragment. StrictText checks
content shape only. A classifier alone cannot rule out personal data. Use
destination-specific rules and keep the original response private.

Both single and streamed recipes require a trusted endpoint that emits only
final text. When commentary and final output must be distinguished, reject
the profile before extraction or stream handoff. The pinned API has no
phase discriminator. The host cannot infer phases from part position.

## Text streams

```go
cfg := guardy.StreamConfig{
    Identity: "answer", Profile: guardy.ReleaseWholeResponse,
    Pipeline: outputChecks, Delivery: guardy.NewUserTextPolicy("reader"),
    MaxInputBytes: 4096, MaxPendingBytes: 4096, MaxUnitBytes: 4096,
    MaxOutputBytes: 4096, ValidationTimeout: time.Second,
}
release, err := downstream.ConsumeTextStream(ctx, stream, sink, cfg)
```

Use the same invocation context for creation and consumption. Before handoff
the host closes an unused handle. After handoff only the synchronous consumer
reads Events and closes the handle. To stop, cancel the derived context and
wait outside the callback. With routery, keep the permit until the callback
returns, including iterator cleanup. Never call a waiting Lifetime.Close
from inside its consumer. Stream.Close alone requests cancellation without
waiting on v0.17.3. See the [isolated host tests](testdata/routed/lifetime_test.go).
Run `sh testdata/routed/check.sh` from this directory to create a separate
consumer with routery v0.7.3 and prompty v0.17.3.

Caller cancellation during validation yields TextCanceled. A transport error
remains TextDelivery even if the writer reports context.Canceled. Unsupported
parts return TextUnsupported with prompty.ErrNonTextResponse.

Use explicit `ReleaseWholeResponse` for whole-value approval. `Complete` is called
only after a completed lifecycle and provider outcome, including trailing errors
and final validation. `StreamFinish`, EOF, observer or finalizer copy do not grant
release or sanitize content. Only processor writes reach the sink. Handles are
single use; paused work requires a new producer invocation and fresh host checks.

In whole-response mode, count text bytes during admission. Both TextPart
and non-nil *TextPart are accepted. Only after successful completion does
Guardy submit the assembled Response.StrictText to policy, in prompty's
final part order. ReceivedBytes counts bytes submitted to the processor.
A rejected provisional response never reaches it. An admission limit
produces TextDelivery and StreamLimit in the outcome, error and final event. Progressive profiles
require an ordered append-only source. An explicit part finalization stops
progressive consumption with TextUnsupported. Earlier writes are irreversible.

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
never the result/chunk/guard wrapper as a whole. `recipes_e2e_test.go` exercises this
through real tool execution with effect counters and sink assertions.

The restore recipe in `recipes_e2e_test.go` uses host-owned recipient/session/expiry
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

### Guardy v0.16.0 compatibility fixtures

The release field of `conformance.json` selects the planned module version
and must agree with the release NOTICE. The ZIP consumer requires **all**
Guardy modules at that version in a fresh cache. It verifies the selected
versions, archive and manifest sums, imports and the absence of replacements.
With a direct v0.14.3 requirement, a transitive v0.0.999 cannot select the
new core. The negative MVS control reproduces that choice locally.

* The historical adapter uses Guardy v0.14.3, prompty v0.15.0 and toolsy
  v0.18.0. The current adapter uses prompty v0.18.0 and toolsy v0.22.1.
  Separate copied checkouts use the exact revisions in the manifest.
* A copied toolsy host example with toolsy v0.20.9, prompty v0.15.0 and
  flowy v0.13.0 checks continue, denial, correction and system fault on both
  Guardy versions. It exercises decision mapping only.
* The seven-package compatibility fixtures run 44 checks per profile.
  Some intentionally reproduce unsafe host choices. A naive binder loses
  cancellation identity. Reading generated text alone can deliver an
  incomplete or refused answer. Use the scoped binder and the strict
  producer recipe above. With routery v0.7.3 the host must wait for stream
  cleanup to retain the permit through producer unwind.

The controls use local fixtures, real Go library calls and simulated
providers. They do not establish interoperability with deployed services.

Toolsy v0.22.1 rejects malformed JSON before invoking the supplied binder.
Expect a non-retryable `SCHEMA_INVALID` without a Guardy policy failure.
Direct binder calls still preserve the syntax error. See
`TestIntegrationCorrectionCauses` for both paths.

## Compatibility contract

Run `make downstream-matrix` from the repository root. The supported floor is
[Prompty v0.18.0](https://github.com/skosovsky/prompty/tree/v0.18.0) with
[Toolsy v0.22.1](https://github.com/skosovsky/toolsy/tree/v0.22.1).
Test each independently against [Prompty v0.18.4](https://github.com/skosovsky/prompty/tree/v0.18.4)
and [Toolsy v0.22.4](https://github.com/skosovsky/toolsy/tree/v0.22.4) on Go 1.27.5.
These four points describe the tested range. Upstream maintenance of older
patches is unspecified. Recheck on new tags or changes to either contract.

Toolsy ArgsBinder must keep Raw and Value consistent after edits. Approval
covers the final arguments. Malformed input and denial must cause zero handler
calls and zero chunks. Public diagnostics must omit private values.
Prompty Events must reach successful completion before whole-response release.
Cancellation and producer errors must retain their cause, close the stream and
prevent replay. Progressive delivery may retain only the committed prefix.
The same integration and recipe tests apply to all pairs. Both current APIs
still use these interfaces, so changing the versions alone exercises the
candidate API. Keep the minimum if all four selections pass.
