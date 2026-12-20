# Upgrading from v0.14.3

[Guardy v0.14.3 → v0.15.0 migration notice](docs/releases/v0.15.0/NOTICE.md) covers installation, offline rehearsal and rollback. Suspend
dispatch while moving stored histories and pending operations. Reconcile
effects with their destination before resuming. A restored snapshot
cannot undo a delivery.

In v0.14.3, unwrapping a `*guardy.BlockError` or `*guardy.RetryError`
returned its sentinel. In v0.15.0 it returns `Failure.Cause` when present.
Replace direct comparisons of the unwrapped value with `errors.Is` checks
for `guardy.ErrBlocked` or `guardy.ErrRetryRequested`. You can also match
the cause. Before scheduling any correction, check cancellation and use
the boundary's final disposition.

# Schema and redaction types in v0.15.0

Replace `jsonschema.Option` with `ext.Option` from
`github.com/skosovsky/guardy/ext` in signatures, fields and slices.
Replace `jsonredact.LeafValidator` with `guardy.Validator[string]`.
For example, given a string validator `leaf` and a schema string `raw`,

```go
opts := []ext.Option{jsonschema.WithJSONSchemaName("arguments")}
schema, err := jsonschema.NewJSONSchemaValidator(raw, opts...)
var rule guardy.Validator[string] = leaf
redactor := jsonredact.NewJSONRedactValidator(rule, "payload")
```

Handle the construction error before using `schema`. The minimum engine
is v6.0.3. Check array feedback paths after tuple prefixes and test address
rules against your inputs. The default draft still treats `format` as an
annotation. See [the address example](examples/declarative_guard/README.md).

# Rebuild with Go 1.27.5 or later

Upgrade the compiler in local builds, CI and container images before updating
Guardy. Rebuild and redeploy each consuming application. Updating go.mod
alone leaves the old standard library inside previously built binaries.
Check the build with `GOTOOLCHAIN=local go version` and verify the resulting
binary with `go version -m ./your-binary`.

# JSON encoding in v0.15.0

Fix invalid UTF-8 at the source. The standard decoder and binder now reject
malformed bytes before parsing. A real U+FFFD and its JSON escape remain
valid. Invalid schemas and resources fail construction. Invalid input
documents request correction by default. Never deliver the returned
original after rejection. For MapJSONRawMessage, validate the input with
a JSON rule. An invalid replacement skips injection.

WithArgsCodec replaces the built-in decoder. Check bytes before calling
your decoder, including any fallback. For example, wrap a decoder for T
with this check and supply a faithful encoder.

```go
func checked[T any](decode func(string, *T) error) func(string, *T) error {
    return func(raw string, dst *T) error {
        if !utf8.ValidString(raw) {
            return errors.New("invalid UTF-8 in JSON document")
        }
        return decode(raw, dst)
    }
}
```

# Argument results in v0.15.0

Read Value, Object and SanitizedRaw only after a nil error and
DispositionNone. A validation failure leaves these fields empty, including
on retry and denial. A system fault may carry ActionPass. Keep Raw, reports,
and causes in trusted diagnostics. Send only the approved fields. If a
handler has already run, discard partial output on error and avoid replay.

# Final argument checks in v0.15.0

Replace repeated `WithArgsFinalGuard` or `WithJSONArgsFinalGuard` options
with one read-only pipeline. Previously the last option could silently
replace an earlier check. Repetition now fails compilation with
`ConfigurationError` on field `final`, code `duplicate`, even if either
value is nil. One nil gives `required`. The Must variants panic on both.
Core still supports omitting the option. A change to canonical bytes during
the final check is a system fault. Move edits to the raw guard. Each final
rule must preserve the input, even if a later rule would restore it. `ShapeProvider` and `JSONArgsMetadata`
only describe the shape.

```go
final, err := guardy.NewPipeline(guardy.WithSequential(schemaRule, policyRule))
if err != nil { return err }
binder, err := downstream.NewArgsBinder[Request](raw, final, facts)
if err != nil { return err }
spec.ArgsBinder = binder
```

Both downstream binders require the positional final pipeline. Remove any
additional final option from binder calls, including composed options.

# Optional downstream composition

Install `github.com/skosovsky/guardy/integration/downstream` separately.

## Final text delivery

Replace GenerateText on delivery paths with Execute. Return the call error
first. Require a non-nil response and OutcomeCompleted before StrictText,
then apply the destination policy. See [the executable example](integration/downstream/response_example_test.go).
Reject phase-dependent endpoints before any writes when prompty cannot
distinguish commentary from the final answer. A text classifier alone cannot
exclude personal information.

For a fresh final-text-only stream created with ctx, set explicit limits.
Size the byte budgets and validation timeout for the endpoint.

```go
cfg := guardy.StreamConfig{
    Identity: "answer", Profile: guardy.ReleaseWholeResponse,
    Pipeline: outputChecks, Delivery: guardy.NewUserTextPolicy("reader"),
    MaxInputBytes: 4096, MaxPendingBytes: 4096, MaxUnitBytes: 4096,
    MaxOutputBytes: 4096, ValidationTimeout: time.Second,
}
release, err := downstream.ConsumeTextStream(ctx, stream, sink, cfg)
```

Close an unclaimed stream in the host. Once handed off, the consumer owns
iteration and close. Cancel through the context, wait outside the callback
for cleanup and only then release the route slot. Resume with fresh checks
and a fresh stream. A short write can leave a prefix. Never replay it.

## Tool arguments

For v0.15.0 move toolsy v0.18.0 to v0.20.9 and prompty v0.15.0 to v0.17.3.
The module now selects mimetype v1.4.17, validator/v10 v10.30.6 and
google/jsonschema-go v0.4.4. Refresh the consumer graph and check the selected
versions with `go list -m all`.

Both mimetype v1.4.16 and v1.4.17 passed the downstream fixtures.
Keep the tested toolsy pin when relying on syntax corrections. In the
separate v0.21.0 control, toolsy parses malformed JSON before invoking
the custom binder. It returns nonretryable `SCHEMA_INVALID` without
a Guardy policy failure. No handler runs.

For resumed operations install the [host wrapper](integration/downstream/example_test.go)
at the final binder boundary. Reload permissions and fail closed if intent,
identity or schema changed. A missing recipients field and an explicit empty
array must retain distinct encodings when they mean keep and clear. Use
`WithArgsCodec` as shown, or reject the ambiguous form before binding.
Keep toolsy grant checks in place and let prompty manage the call batch.
Never schedule a second action to repair a result or delivery failure.

Update the integration as follows.

- Replace raw guardy error returns in a custom argument binder with
  `downstream.NewArgsBinder` / `NewJSONArgsBinder`, or explicit `MapArgsError` in
  custom pre-handler glue. Faults must not become argument corrections.
- Pass a required read-only final guard after bind/hooks. Schema metadata is not
  validation; the adapter also enforces the actual tool manifest schema.
- Dispatch `Value` together with canonical `SanitizedRaw` as downstream `Raw`.
  Do not forward guardy's original diagnostic raw input or mutate after approval.
- Replace observer/finalizer-based forwarding and EOF flush with
  `ConsumeTextStream(ctx, stream, sink, cfg)`. Use an explicit release profile;
  only a completed successful lifecycle permits whole-response delivery.
- Route refusal/incomplete/pause and failures separately. Resume with new
  invocation/facts; progressive prefixes and transport writes cannot be undone.
- Preserve noncorrectable result-contract errors after the handler. Guard an
  output projection, not an entire effect/control/audience envelope, and never
  retry an effect as argument repair.
- Authorize the recipient/session before token lookup, enforce vault expiry in
  the host, then run a fresh destination guard on the restored output.

[Adapter wiring, executable examples and limits](integration/downstream/README.md)
cover these changes. No automatic retries, IAM or provenance trust upgrades are
introduced. Source and published semantic conformance are independently exercised
by CI; fixtures do not certify live providers or production authorization.

# Migration guide

## Unreleased candidate: task27 remediation

These changes are not a published release or a Go `/v2` module transition.
The candidate keeps the existing module paths; release version selection belongs
to the host release workflow. Earlier transitions are recorded once below.

## Typed scope

- `NewPolicyFunc` is removed. Use `NewPolicyFuncWithScope` and requirements from
  `ScopeKey[T].Requirement()`. Rules without prerequisites pass nil requirements.
- `NewAttributePresent` is removed. Use `NewTypedAttributePresent` with a host-owned
  typed key. Low-level `ExecutionScope.Lookup` remains available for BYOT scopes.
- Prerequisite checks now match `ScopeKey.Lookup` type assertion semantics:
  concrete keys require the exact dynamic type, while interface keys accept
  implementing concrete types. Previously assignable named/unnamed map, slice,
  struct and function pairs can now fail before any callback with
  `ErrScopeIncompatible` and a canonical system-fault decision. Convert explicitly
  at the host boundary when conversion is intended.
- Typed nil pointers/maps/functions keep their dynamic type; an untyped nil or
  nil interface cannot satisfy a typed prerequisite, including `ScopeKey[any]`.

## Delivery

- GuardedOutput[T] is removed; GuardOutput and WrapGuardedOutput return the single
  GuardedDelivery[T], which provides DeliverableValue and Projection.
- NewDeliveryPolicy no longer supplies implicit safe-text eligibility or shape
  classification. Supply channel, WithDeliveryAllowedKinds and a caller classifier
  with WithDeliveryClassifier; zero policies fail before callbacks. Classifiers
  must represent actual destination serialization/canonicalization and never infer
  unknown content safe. Existing text/shape recipes use NewUserTextPolicy explicitly.
- GuardOutput uses NewUserTextPolicy("user"). UserText dereference is limited to
  64 steps; unsupported/nil-interface/custom-marshaler representations fault.
  Core does not invoke arbitrary MarshalJSON/MarshalText. Generic BYOT consumers
  can bind their own classifier instead of inheriting shape rules.
- Fallback type mismatch is a configuration error before Run. Untyped nil means
  no fallback, typed nil is present and must assert to T; it still receives the
  same content/classification checks. Classifier faults never activate fallback.
- Stream compilation validates its delivery policy and string fallback type.

## Built-ins and semantic construction

- NewLengthValidator, NewPIIValidator, NewTechnicalJSONClassifier and
  NewSemanticValidator now return `(validator, error)`. Handle configuration errors
  during setup; Must variants are available for known-valid static configuration.
  SemanticFixture.Validator also returns `(Validator[string], error)`.
- TagSanitizerValidator/NewTagSanitizerValidator/MustTagSanitizerValidator are
  replaced by TagPatternValidator/NewTagPatternValidator/MustTagPatternValidator.
  MLValidator/NewMLValidator are replaced by ClassifierValidator/NewClassifierValidator
  with MustClassifierValidator for static setup. Old names are removed.
- Built-ins reject nil options, unsupported option combinations and invalid actions
  instead of coercing or ignoring them. Length bounds are nonnegative, zero disables
  a side, and reversed enabled bounds fail. Nil detectors and nonfinite semantic
  thresholds fail at construction; finite caller scales remain valid.
- TokenVault.Store returns `(string, error)`; migrate host vaults and handle errors
  on direct Store calls. Configured-vault failures, panic and empty/identity tokens
  fault instead of falling back to irreversible text. Only an absent vault selects
  irreversible replacement. Host lifecycle/ACL responsibilities remain unchanged.
- Clean passes clear violation-only flags. Detected technical JSON still receives
  configured hit flags. Regex identity and zero-width matches remain detections.

## Completed observations

Compound validators returning an error must attach only earlier completed checks
with WithCompletedObservations(error, reports...). Pipeline ignores the report
returned beside an error, including late cancellation. Inspect attested history
with CompletedReportFromError or errors.As into *CompletedObservationsError.
Snapshots clear MutatedText and retain causes through errors.Is/errors.As. MapSlice
and JSONRedact now preserve prior classification on faults; Map/MapJSONRawMessage
error reports project only attested inner history. Fault delivery remains suppressed.


## Recursive JSON decisions

JSONRedact uses sorted object keys and array index order. It continues after
correction/deny to find stronger outcomes and stops on fault/error/cancellation.
Equal-priority diagnostics select the last visited report; source key order no
longer changes decisions. Any mandatory outcome returns the original document,
with MutatedText cleared; success remains re-encoded JSON. Leaf checks must be
independent and cooperative: later checks now run after earlier corrections/denies.

### Pipeline phases and panic handling

Replace `WithFastPath` with `WithSequential`, `WithSlowPath` with `WithParallel`,
`ValidationPhaseFast` with `ValidationPhaseSequential`, and `ValidationPhaseSlow`
with `ValidationPhaseParallel`. Execution order remains sequential → policy →
parallel. Serialized phase labels change from `fast`/`slow` to
`sequential`/`parallel`; update dashboard filters, telemetry queries and saved
fixtures. OTel parallel spans are now named `guardy.validator.parallel` instead of
`guardy.validator.slow`. Policy keeps its `policy` label. No compatibility aliases remain.

Validate panics now become system faults in every phase, including middleware
Validate wrappers. Public error text does not include the panic value. Inspect
`ValidatorPanicError` through errors.As and call PanicValue only in trusted
operator diagnostics. Error-valued panics retain their cause through errors.Is/As.
Construction and observer/host callbacks have separate contracts in CONTRACTS.md.

### Fallible core construction and host routing

`NewPipeline` and `Pipeline.Use` now return a pipeline and configuration error.
Use `MustNewPipeline`/`MustUse` only for static trusted configuration. Nil/typed-nil
rules, nil options/middleware/wrapper layers and fallback without user-channel
configuration are rejected before processing. `WithObserver(nil)` still disables
observation. Middleware factories for policy adapters are checked by Use and
reconstructed per invocation; deterministic construction and valid wrappers for
all scopes remain caller obligations. Construction callback panics still escape.

`NewPolicyFuncWithScope`, `NewTypedAttributeEquals`, `NewTypedAttributePresent`
and `NewLLMJudge` are fallible. Their static counterparts are
`MustPolicyFuncWithScope`, `MustTypedAttributeEquals`, `MustTypedAttributePresent`
and `MustLLMJudge`. Reject nil callbacks/options/Judge, zero scope keys and malformed
requirements during construction. Name-only scope declarations are presence checks;
typed declarations must use ScopeKey.Requirement rather than fabricated type names.

`RouteDecision` and `Decision.Route` return `(GuardRoute, error)` and reject negative
retry counters for every decision. A zero retry budget remains exhausted. The host
owns counter updates and scheduling. `GuardRouteFallbackDelivery` proposes a value;
check the proposed value for its destination with GuardDelivery before sending it.
System faults never use this fallback route.

### OpenTelemetry in v0.15.0

| Dependency | Guardy v0.14.3 | Guardy v0.15.0 extension and example |
| --- | --- | --- |
| `otel`, `otel/metric`, `otel/trace`, `otel/log`, `otel/sdk`, `otel/sdk/metric` | v1.47.0 | v1.48.0 |
| `auto/sdk` | v1.2.1 | v1.2.2 |
| `otel/metric/x` | v0.69.0 in extension | v0.70.0 |
| `go.yaml.in/yaml/v3` | v3.0.5 | v3.0.6 |
| `golang.org/x/sys` | v0.48.0 | v0.51.0 |
| `github.com/rogpeppe/go-internal` | v1.14.1 | Absent after tidy in both modules, v1.16.0 in the workspace |

The OTel paths above start with `go.opentelemetry.io/`. The host can use
metry v0.11.0 or an aligned SDK with resource schema 1.45.0. Do not combine
metry v0.10.2 with SDK v1.48.0. Resource creation fails on schema 1.43.0.

The instrument names and filters stay the same. Compare equal time windows
before and after the upgrade. These expressions use SDK names before exporter
translation. For cumulative data take differences over the window per series.

| Question | Before | After |
| --- | --- | --- |
| Validator executions by phase | `sum(guardy.validator.calls) by guardy.phase` | Same query, now includes interrupted calls on panic |
| Execution faults | `sum(guardy.validator.calls) where guardy.error = true` | Same query, includes panics and returned cancellation errors. Denials and retries stay separate. |
| Mean duration per phase in ms | `sum(guardy.validator.latency_ms.sum) / sum(guardy.validator.latency_ms.count)` grouped by `guardy.phase` | Same calculation, now includes time to panic |

The parallel timer now stops when the validator returns, before adding span
attributes. Account for that change when comparing short calls.

Count a delivery only at the destination. In `TestUnsampledSink`, NeverSample
exports zero spans for both calls. The allowed text reaches the buffer, the
blocked text does not, and each call still produces a counter and histogram
point carrying its disposition.

### OTel setup errors

`guardyotel.NewMiddleware` now returns `(ValidatorMiddleware[T], error)`. Handle
counter/histogram creation failures before installing it; use `MustMiddleware` for
static configuration. Provider causes remain in the ConfigurationError chain, not
its public text. Nil options, typed-nil providers and absent/typed-nil instruments are rejected;
plain `WithMeter(nil)` and `WithTracer(nil)` intentionally disable their channels.
Setup no longer silently degrades telemetry. Runtime delegated decisions/errors
and metadata/payload privacy stay unchanged. Provider lifecycle remains host-owned.

### HTTP middleware and output adapters

`Guard` now returns `(func(http.Handler) http.Handler, error)`; handle setup errors,
or use `MustGuard` for static configuration. Nil dependencies/options and
nonpositive `WithGuardMaxBodyBytes` are rejected. The consumed-input cap defaults
to 1 MiB; oversized input now returns 413 instead of 400. Pass restores original
bytes; redaction sends the authoritative returned `T` to the injector.

Guard closes the original consumed wrapper before replacement. Extractors and
injectors borrow replay bodies; their current replacement transfers ownership to
Guard. Next borrows its handed-off body, which Guard closes on return. Callbacks
own any intermediate replacements they remove; handlers own their own replacements.
Independent GetBody readers are caller-owned. Close errors before next suppress
execution with 500; post-handler close errors cannot rewrite a committed response.
See CONTRACTS.md for the full ownership/status matrix and cooperative cancellation.

Prefer `WrapGuardedOutput` and deliver only its approved `Projection`. It suppresses
partial handler results, validation faults and cancellation. `WrapOutput` remains
a low-level API that returns the unvalidated partial result alongside a handler
error. Neither wrapper retries execution or undoes completed host side effects.

### Stream error evidence

Timeout projection now retains completed payload classification and both context
and independent validator causes. Normal and checked-fallback timeouts remain
StreamTimeout with canonical SystemFault, including cancellation racing with an
already completed policy decision. Post-validation output-limit faults also retain
checked classification. These corrections do not permit delivery or attest failed
callback output/reports.

## Earlier API transitions

These notes consolidate transitions previously repeated in README. Examples of
retained APIs use current candidate signatures; where changes overlap, the
unreleased candidate section above gives the final replacement.
The previous “v2” label described an internal redesign; no `/v2` module was published
by these changes.

## Text line editors in v0.15.0

On transport failure, treat ReleasedBytes as a sum of confirmed counts.
An invalid count adds zero even when the writer sent bytes. Do not replay
the write or switch to fallback after a transport failure.

For `ReleaseValidatedUnits` with `JSONValues=false`, replace a blind
`strings.TrimSpace(line)` with an edit that preserves the delimiter.
For example, `strings.ReplaceAll(line, "secret", "[hidden]")` leaves LF and
CRLF intact. A nonempty edit that strips the final LF or inserts an interior
LF now returns `StreamFault` wrapping `ErrInvalidStreamUnit` before writing.
An approved empty result drops the record without advancing `Sequence`.
A lone LF writes one byte. A tail without LF waits for `Complete`, while
`Close` aborts. A separately checked fallback can be a single tail, but a
terminated fallback must keep its LF too. Previously delivered bytes remain
visible. Use `ReleaseWholeResponse` and size all budgets for the whole
document for cross-line checks or when partial delivery is unacceptable.
See [the streaming example](examples/streaming_filter/main.go).

## Migration: streaming release and canonical boundaries

- Removed `NewGuardWriter`, `GuardWriterOption`, chunk/timeout/scope options and
  `StreamError`. Use `CompileStream`, an explicit profile, bounds and
  `ReleaseError`. Replace successful `Close` flushes with `Complete(ctx)`;
  disconnects use `Abort`. Whole-response PII guarding no longer exposes a prefix.
- `WrapInput`, `WrapOutput`, `WrapArgs`, `WrapGuardedArgs`,
  `WrapGuardedJSONArgs`, `WrapGuardedOutput` take `ScopeFactory`, called on every invocation/resume. Use
  `func(ctx context.Context) (guardy.ExecutionScope, error)` to project current
  policy facts. Low-level `Run` still accepts an explicit scope.
- Typed args are canonically encoded after post-bind hooks, including pointer
  types. Add `WithArgsFinalGuard[T](schemaAndPolicyPipeline)` to require final
  schema/policy checking after mutations; `ShapeProvider` is metadata only.
  Final checks are read-only. `WithArgsCodec` accepts caller-owned bind/encode.
- Dynamic schema callbacks get deeply isolated JSON. They check the sanitized
  decoded object, not the original payload. Use `WithJSONArgsFinalGuard` for
  mandatory policy checks on canonical JSON after all transformations.
  `JSONArgsValidator` and `JSONArgsValidatorFunc` supply checks; `JSONArgsMetadata`
  supplies only ID/shape. Nil built-in checker functions and explicitly nil final
  guards fail compilation with `ErrConfiguration`. A custom checker’s rules remain
  caller-owned. Ordinary flows can omit schema and final options.
- Dispatch only guarded sanitized arguments. For every consumer use a separate
  destination policy and serialize `GuardedDelivery.Projection()`, never the
  wrapper with original raw values or reports. Replacement/fallback content is
  checked by its destination pipeline; a forbidden fallback is suppressed.
- Decision aggregation prioritizes effective disposition. Fatal pass/redact can
  no longer disappear behind an earlier mutation. Report-only system faults block
  stream release. Map errors using `errors.As`, not text.
- `MaxRetries == 0` means no retries. Caller owns retry counters and external
  approval binding; resume must rebuild current scope and revalidate arguments.
- Fault/retry `Error()` text no longer includes diagnostic causes/correction
  feedback. Read these explicitly through `PolicyFailure`; do not expose them
  as external response text. Semantic scores and thresholds must be finite;
  NaN/infinity is a system fault, not a benign detector result.
- `CompileBoundaryProfile` declares caller-reported supported/mandatory coverage; it does
  not intercept remote backends automatically. Use reusable
  `guardytest.CheckBoundaryCases` in optional integrations.

Caller-owned facts examples in `policy_facts_example_test.go` show source linkage,
separate confirmed/claimed trust, missing destination rejection and redaction.
The executable recipe in `policy_recipe_test.go` connects untrusted source,
transformation, typed arguments and destination. Its caller-owned facts preserve
all references and confirmed trust; returned evidence is at most two opaque
references, each at most 64 bytes. Unknown/missing sources fail closed. Host
declassification and the restricted no-provenance profile require explicit choices.
Guardy creates no permission grant, trust registry, provenance store or workflow.

`guardytest.ReferenceBoundaryFixtures` and `StringBoundaryCases` provide fresh
benign/adversarial cases for real handler/consumer wiring; configure their stated
synthetic test policy. `ReferenceSemanticFixtures` exercises real threshold/shadow
behavior with deterministic mock scores, detector identity, errors and cooperative
timeouts. Keep deterministic and semantic suites separate: mock conformance does
not measure detector false positives/negatives or live-provider safety.

## Boundary comparison in v0.15.0

Replace `BoundaryCase.Invoke` with `New func() BoundaryRun`. Construct fresh
adapter state, counters, mock actions and a sink inside each factory. Move the
flat expectations into `Want` and pin Action, Code and ErrorClass as well.
Set `NoError` explicitly on success. Use a public unique ID for Name.
Empty suites and duplicate IDs now fail. Diagnostics omit actual and expected
values, raw errors and reports. Investigate a failing category locally using
synthetic data. Never log observations in CI.

`StringBoundaryCases` still takes an invocation function. Allocate state
inside that function and return the real decision and error. Defaults expect
pass or block with empty Code and CanonicalRaw. Set the specific Want fields
before running if your adapter returns different codes or bytes.
See the [CI example](README.md#compare-policies-in-ci).

## Migration: typed scope, boundary contracts and delivery routing

- **Breaking:** `Run(ctx, scope, input)` — remove `WithAttributes` / `AttributesFromContext`; declare `ScopeKey[T]` requirements and pass a host `ExecutionScope`.
- **Fail-closed policy:** `RequiredScope()` compiled at pipeline construction; missing keys → `ErrScopeIncomplete` + `ScopeIncompleteError` before sequential phase.
- **Decision:** route with `RunResult.PolicyDecision()` and `PolicyFailure.Decision`, not local parsing or local disposition derivation from `Report`.
- **Output contract:** use `GuardDelivery` / `GuardOutput` / `GuardedDelivery[T]` for delivery boundaries, not plain strings plus `OutputKind` flags or post-guard JSON sniffing.
- **Typed arguments:** use `CompileArgs[T]` / `ArgsPipeline[T]` / `GuardedArgs[T]`; raw validation plus local decode was removed from the public path.
- **Dynamic JSON arguments:** use `CompileJSONArgs` / `JSONArgsPipeline` / `GuardedJSONArgs` when the handler cannot bind to a static Go type.
- **Observer telemetry:** `WithObserver` receives `GuardEvent` for non-fatal shadow blocks, with scope, phase, decision, pipeline identity, payload kind, report, and safe telemetry metadata. It is not an all-events audit ledger.
- **Decision routing:** `Decision.Route(RemediationPolicy)` and `RouteDecision` return `(GuardRoute, error)`; negative host counters are configuration errors. A fallback route is only a proposal: check its value with `GuardDelivery` before sending.
- **HTTP report context:** `ReportFromContext` was removed; report context side channels are replaced by explicit decisions, policy failures, guard events, and boundary values.
- **WrapInput/WrapOutput:** take `ScopeFactory` (pass `nil` when unused); raw-args and output-boundary wrappers are `WrapArgs`, `WrapGuardedArgs`, `WrapGuardedJSONArgs`, and `WrapGuardedOutput`.
- **Validators:** use `FinishReport` or `ext.FinalizeRuleReport` for `ActionRetry` so `Retryable` defaults are applied; raw `ActionRetry` without defaults is treated as terminal deny.
- **Declarative guards:** `github.com/skosovsky/guardy/build` — JSON Schema via `build.WithJSONSchema`, not in core.

## Migration: policy and safety decisions

Use `ArgsPipeline`, `Map` and `MapJSONRawMessage` for type-safe argument validation and redaction.

- **Decision control flow:** use `Decision` / `PolicyFailure`; `Report` remains validator telemetry.
- **Policy phase:** `WithPolicyValidators` + typed `ScopeKey[T]` requirements + explicit `ExecutionScope` in `Run`.
- **Typed arguments:** `ArgsPipeline` + `GuardedArgs[T]` replaces raw pipeline plus local decode.
- **Streaming:** `errors.As(err, &failure)` where `failure` is `*PolicyFailure`.
- **JSON redact:** `guardy/ext/jsonredact` (separate module; optional).
- **ext options:** `WithCode` required for production; `WithRetryable`, `WithFatal`, `WithSafeUserMessage` as needed.

## Migration: streaming, policy shadow and post-bind validation

- **Stream migration:** use explicit `CompileStream` profiles and trusted `Complete`; `Close` aborts.
- **Policy shadow:** shadow policy blocks no longer stop the pipeline; register `WithObserver` for telemetry.
- **PostBindValidator:** business rules after bind with `CodePostBindViolation` + `RetryError`;
  cancellation/deadline errors are system faults with their cause preserved through `errors.Is`.
- **jsonschema codes:** default schema violations use `CodeJSONSchemaInvalid` (`JSON_SCHEMA_INVALID`).

## Migration: `MapJSONRawMessage`

- **Broken JSON after redact:** branch on `CodeJSONRedactCorrupted`, not `CodeJSONInvalid` (parse/bind errors).
- **Struct tool args:** validate the source object with `CompileJSONArgs`
  before `MapJSONRawMessage`. Only pass approved `SanitizedRaw` to the
  mapper. A successful PII check alone cannot establish valid JSON or UTF-8.
  See [agent_tool_args](examples/agent_tool_args/main.go).

### Earlier redesign highlights

- `Pipeline.Use(...)` returns a new pipeline and a configuration error; `MustUse` is the explicit panic wrapper.
- `Report` includes `Code` and typed `Severity`.
- Legacy streaming constructors/options are removed; use `StreamConfig`.
- `PIIMasking` APIs were renamed to `PIIValidator` / `NewPIIValidator`.
- `ext/jsonschema.NewValidatorFromStruct` was renamed to `NewJSONSchemaValidatorFromStruct`.
- Built-in `ext` validators use options for common rule metadata (`WithAction`, `WithCode`, `WithSeverity`, `WithReason`, ...).


## Migration: report composition

Decision routing now uses Disposition alone: use IsTerminal, IsRetryable and
IsSystemFault instead of the removed Terminal, Retryable, SystemFault and
UserCorrectable fields. Report flags remain construction inputs and telemetry.
FinishReport initializes new reports; adapters must preserve completed reports,
including explicit non-retryability. JSONArgsValidator callbacks follow the same
contract as Validator; raw ActionRetry is terminal unless retryability is explicit.
ComposeReports preserves the strongest enforcement and aggregated PayloadKind.
Unknown enums and non-finite report scores are faults; fatal escalation wins over
correction. Shadow observes only non-fatal policy blocks. The shadow observer's
Decision describes the violation without suppression; its Report retains ShadowMode.
ShouldStop/ShouldRetry, ApplyControlDefaults and ext.ValidatorOption were removed;
use disposition methods, FinishReport and ext.Option.

### Moving rules off JSON strings

In [agent_tool_args](examples/agent_tool_args/choice_test.go), remove the
repeated string rule from the input and final stages. Keep the raw checks
for obsolete `start` (including null), exact names and explicit zero values
before `omitempty`. Move the exclusive choice into `ValidatePostBind`.
Keep the independent wire budget. Run `go test -v ./...` in that module.

| Input | Extra parses before / after | Method calls after | Handler calls before / after |
|---|---|---|---|
| `{"slot_ref":"a"}` | 2 / 0 | 1 | 1 / 1 |
| `{"more":true}` | 2 / 0 | 1 | 1 / 1 |
| `{}` | 1 / 0 | 1 | 0 / 0 |
| `{"more":true,"slot_ref":"a"}` | 1 / 0 | 1 | 0 / 0 |

Both invalid choices stay retryable. The method sets `POST_BIND_VIOLATION`
where the string rule left the code empty. A valid choice still requires
fresh host authorization and a current offer, even for `more=true`.

In [struct_validation](examples/struct_validation/domain_test.go), replace
both string domain checks with one typed policy after successful
`args.Validate`. Run `go test -v ./...` there. The accepted query takes
zero extra domain parses instead of two. The host passes the current scope
to both steps. The typed pipeline checks its own requirements at Run time,
after binding and final validation. An absent profile or cancellation is
a system fault. A disallowed normalized key is a terminal denial.
When converting a returned policy decision to an error, preserve its
code and match the cause to the disposition. A correction must carry
`ErrRetryRequested` so a nested binder can still request correction.
Do not retain or mutate the policy input. Copy pointers, maps and slices
before inspection and reject any change to the value or its encoded bytes.

We found one independent rule needing both a typed argument and scope.
Sharing that rule between two tools counts once. The offer invariant uses
only the argument. Keep the separate pipeline. There is no
`WithArgsBoundCheck` option. Counts exclude shared shape checks, binding
and serialization and say nothing about elapsed time.

### Verify the selected consumer graph

Upgrade the Guardy modules together. In the external consumer run
`GOWORK=off go list -m all` and check for stale versions and replacements.
After updating sums, rebuild the binary. The [profile notes](integration/downstream/README.md#guardy-v0150-compatibility-fixtures)
distinguish historical tests, copied peer sources and candidate ZIPs.

The synthetic report ran twelve scenarios in each of four audit graphs
before and after substituting the Guardy archives. With flowy v0.14.3
and prompty v0.17.3, nine, kosmify and runtime use toolsy v0.20.6.
The fixed audit snapshot named latest uses toolsy v0.20.9. The runtime
graph also selects the Guardy JSON extensions. All four select x/sync
v0.25.0 with the candidate. The successful case reads one row, takes two
simulated model turns and returns one report. The active path uses flowy,
prompty, toolsy and Guardy. Imports of other libraries establish build
compatibility only. No production model, database or restaurant was used.

On flowy v0.14.3 without a checkpointer, cancellation can surface as a
save failure. Check the canceled run status and join the context error
with the save error before returning. Suppress the result in either case.
A passing historical diagnostic that reproduces this loss or a naive
adapter's behavior is insufficient evidence for an application boundary.

The audit's runtime application still selects x/net v0.59.0 after the
Guardy upgrade. Its package and test binary scans reported the same
findings on both graphs. In a separate copy, selecting x/net v0.65.0,
x/crypto v0.62.0 and mimetype v1.4.16 cleared both scans and preserved
the twelve fixture results. Check your application's selected versions
and rescan its rebuilt binaries.
