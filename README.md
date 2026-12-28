# Guardy

[Development guide](docs/README.md) · [v0.16.0 migration](docs/releases/v0.16.0/NOTICE.md)

[Guardy v0.14.3 → v0.15.0 migration notice](docs/releases/v0.15.0/NOTICE.md)

[Go reference](https://pkg.go.dev/github.com/skosovsky/guardy)

Guardy validates, transforms and controls delivery of caller-owned values through
`Pipeline[T]`. It runs sequential transformations, caller policies and parallel
read-only checks. Bring your own Go types, facts and detectors. Core supplies no
agent runtime, trained model, permissions store or retry scheduler.

Requires Go 1.27.5+. Install core alone:

```sh
go get github.com/skosovsky/guardy
```

## Quick Start

This root-only example redacts a value and writes only its approved projection.
Static configuration uses `MustNewPipeline`; dynamic configuration should handle
`NewPipeline`'s error during setup.

```go
package main

import (
    "context"
    "fmt"
    "strings"

    "github.com/skosovsky/guardy"
)

func main() {
    redact := guardy.ValidatorFunc[string](func(_ context.Context, value string) (string, *guardy.Report, error) {
        clean := strings.ReplaceAll(value, "user@example.com", "[email]")
        return clean, &guardy.Report{Action: guardy.ActionRedact}, nil
    })
    pipeline := guardy.MustNewPipeline(guardy.WithSequential(redact))
    delivery, err := pipeline.GuardOutput(context.Background(), nil, "Contact user@example.com")
    if err != nil {
        fmt.Println("delivery rejected")
        return
    }
    projection, ok := delivery.Projection()
    if !ok {
        return
    }
    fmt.Println(projection.Value)
}
```

Output: `Contact [email]`. This literal replacement is an example transformation,
not a general email detector. The executable counterpart and outcome matrix are
in [consumer_docs_example_test.go](consumer_docs_example_test.go).

`GuardOutput` uses the explicit `NewUserTextPolicy("user")` recipe. Its bounded
shape classifier supports known text representations; it does not certify custom
serialization or content provenance. For another destination use `GuardDelivery`
with `NewDeliveryPolicy(channel, WithDeliveryAllowedKinds(...),
WithDeliveryClassifier(...))`. Bind the classifier to the actual host wire format.
Unknown kinds and unsupported/cyclic representations fault. Core never invokes
arbitrary `MarshalJSON`/`MarshalText` to infer approval.

Deliver only `DeliveryProjection`, not the entire `GuardedDelivery`, original
payload, raw reports or correction feedback. Fallback is a separate checked
value, allowed after policy rejection only by an explicit contract; faults cannot
activate it. A routing proposal is not delivery approval.

## Values, decisions and faults

A validator implements `Validate(context.Context, T) (T, *Report, error)`.
Returned `T` and `RunResult.Output` are authoritative; `MutatedText` is only an
optional diagnostic mirror. Use `Map` for a struct field and `MapJSONRawMessage`
for a raw JSON field. Setters must copy reachable aliases before mutation: guardy
cannot undo external mutations, tool execution or other host effects.

`Report` is a validator DTO, retained for third-party integration and telemetry.
`Decision` is canonical control flow. Fault outranks deny, which outranks correction.
Fatal escalation cannot be hidden by redaction or nonfatal shadow observation.
Route with `PolicyDecision`/`PolicyFailure.Decision`, not `Reason`, `Code` text or
locally re-derived report flags. `FinishReport` applies construction defaults;
a raw `ActionRetry` without explicit retryability is a terminal deny.

Low-level callers must handle both fault channels before using output:

```go
result, err := pipeline.Run(ctx, scope, input)
if err != nil {
    return err // Validate error/panic, cancellation or prerequisite failure
}
decision := result.PolicyDecision()
switch {
case decision.IsSystemFault():
    return errors.New("validation fault") // a report-only fault can have nil err
case decision.IsTerminal():
    return errors.New("blocked")
case decision.IsRetryable():
    return errors.New("correction required")
default:
    consume(result.Output) // host owns destination approval for this low-level use
}
```

High-level argument, delivery and stream boundaries suppress fault output and
expose `PolicyFailure` through `errors.As`. Inspect `ValidatorFaultError`,
`ValidatorPanicError`, `CompletedObservationsError` and their causes only in trusted
operator diagnostics. Default public errors omit raw causes and retry feedback.
`WithCompletedObservations` attests only earlier finished checks; arbitrary reports
beside errors are discarded. See [CONTRACTS.md](CONTRACTS.md).

## Pipeline, typed facts and ownership

Phases run sequential → policy → parallel. `WithSequential` callbacks transform
values in order; `WithPolicyValidators` use typed host facts; `WithParallel` checks
must be read-only. Equal-priority parallel diagnostics may vary; canonical outcome
priority remains fixed. `Validate` panics become safe faults in every phase.
Construction, observers and host callbacks outside Validate must not panic.

`NewPipeline` and `Pipeline.Use` return `(pipeline, error)` and reject invalid
configuration before processing. `MustNewPipeline`/`MustUse` are static wrappers.
Nil rules/options/middleware/wrapper layers are errors; `WithObserver(nil)` explicitly
disables observation. Use copies registration slices and shares rule/provider objects.

Declare requirements with `ScopeKey[T].Requirement()` and supply an `ExecutionScope`
through `NewScope(ScopeValue(key, value))` or your own Lookup implementation.
Concrete prerequisites require exact dynamic types; interface keys accept implementing
types. A nil interface cannot satisfy a typed key. Name-only declarations check presence.
Missing/incompatible prerequisites fail before sequential callbacks.

`ScopeFactory` resolves fresh caller facts at each adapter invocation; output
adapters resolve them after a successful handler. Facts are transient borrowed
values. Build policy operands, nested scope values and callback/provider objects
must stay immutable or have caller synchronization. Publish a fresh pipeline and
matching facts as one version for reload; do not mutate retained aliases. The
executable atomic reload recipe is in [build/ownership_test.go](build/ownership_test.go).
Fact lookup does not atomically authorize execution or bind an approval.

Identity, source references, confirmed trust, confidentiality, destination and
policy identity are separate host facts. Untrusted claims do not upgrade trust;
summaries and subagent outputs retain source restrictions. After a pause, refresh
facts and revalidate exact canonical arguments. Approval, scheduling, retry counters,
rollback, declassification, persistence and vault lifetime remain host-owned.
See [integration/context_policy_reference_test.go](integration/context_policy_reference_test.go)
for actual argument/handler/context/persistence/export/delivery fixtures.

## Adapters and declared configuration

- `WrapInput` checks before execution; `WrapGuardedOutput` checks the result and
  supplies a guarded projection. Handler errors suppress partial results. Neither
  wrapper retries or undoes side effects. `WrapOutput` is low-level: it returns an
  unvalidated partial result alongside a handler error; never deliver that value.
- `CompileArgs[T]` and `CompileJSONArgs` produce typed/dynamic canonical argument
  boundaries. Dispatch approved sanitized arguments, not a local re-decode of raw
  input. Final guards check canonical output after mutation; `ShapeProvider` and
  `JSONArgsMetadata` describe shapes only. In core, omit the final option or
  install it once. Combine checks in one read-only
  `guardy.WithSequential(schemaRule, policyRule)` pipeline. Each rule must return unchanged bytes. Pass that pipeline
  positionally to `downstream.NewArgsBinder` or `NewJSONArgsBinder` without
  another final option. See [examples/agent_tool_args](examples/agent_tool_args/main.go).
  Consume only the approved Value, Object or SanitizedRaw after a nil error
  and DispositionNone. ActionPass can accompany a system fault. Keep Raw,
  reports and causes private. Never serialize the whole boundary. A handler
  error after approval does not authorize a second call.
- Optional `build.CompileStringGuard` compiles a `GuardSpec`. JSON-schema injection
  uses `build.WithJSONSchema`; it does not put an engine in core.
- `CompileBoundaryProfile` records declared coverage only. It cannot inspect or
  install host wiring. Real handler/sink fixtures prove enforcement.
- `Decision.Route(RemediationPolicy)` returns `(GuardRoute, error)`; negative
  counters reject configuration, zero retries means exhausted. The host schedules
  retries and separately checks proposed fallback delivery.

## Optional downstream composition

The separate [integration/downstream](integration/downstream/README.md) module
provides real execution binders and a producer text stream consumer. It preserves
fault causes and canonical sanitized arguments, checks final tool schema before
execution, and gates whole-response delivery on successful producer completion.
Core remains independent. See the executable example and semantic fixtures there
for outcome mapping, post-handler failures and host-owned token restore.

## HTTP

`Guard(pipeline, extractor, injector, options...)` returns `(middleware, error)`;
`MustGuard` is the static alternative. `WithGuardScopeFactory` refreshes facts after
extraction. `WithGuardMaxBodyBytes` requires a positive consumed-input cap, default
1 MiB; declared ContentLength cannot bypass it. Exact cap is allowed, excess is 413.
Read/extraction and missing scope are 400; deny/correction 422; validation faults,
cancellation, pre-handoff body-close and injection errors 500 with safe public text.

Pass restores original bytes, length/header and independent GetBody replay.
Redaction sends returned `T` to the format-aware injector, never `MutatedText`.
`PlainTextInjector` supports string bodies. Guard closes the consumed original
wrapper before replacement; extractors/injectors borrow their replay body and
transfer current replacements to Guard. Next borrows the captured handed-off body,
closed on return. Callbacks own intermediate replacements they remove; handlers own
their replacements. GetBody readers are caller-owned. A late close cannot rewrite
an already committed response; this is not a universal socket lifecycle promise.
The full ownership table is in [CONTRACTS.md](CONTRACTS.md#http-request-limits-and-body-ownership-t10).
See [ExampleGuard](example_test.go) and [http_guard_ownership_test.go](http_guard_ownership_test.go).

## Streaming

Use `CompileStream(writer, StreamConfig)` with explicit profile, framing and positive
byte budgets. `Complete(ctx)` is a trusted final boundary; `Close` aborts. Whole-response
buffers and validates the complete value; unit mode requires declared unit-local rules;
best-effort releases bounded UTF-8 chunks and makes no whole-value guarantee.
No profile silently downgrades. `DeliverFallback` performs separate checked delivery,
never recursive fallback or masking a fault.

Input/output/pending/unit limits count bytes, including UTF-8 and delimiters.
Newline exact-limit tails wait for Complete; an extra byte/newline faults before
buffering. Unit JSON requires object/array for original, transformed and fallback
values; whole-response JSON accepts one valid value, including scalars. Expanded
unit output is bounded by MaxUnitBytes and whole output by MaxOutputBytes. JSON
framing whitespace counts toward the preceding unit; pending must exceed unit cap
by a byte.

For `ReleaseValidatedUnits` with `JSONValues=false`, keep exactly one trailing
LF on each nonempty edited line that originally ended in LF. Removing the
entire approved line skips the write. Removing just its LF faults before
writing. Only `Complete` may release an unterminated tail. A separate fallback
may be one such tail. Line checks cannot approve the combined response.
Use `ReleaseWholeResponse` with budgets for the full document when a rule
spans lines or a rejected response must leave no visible prefix.

Pending allocation capacity stays within MaxPendingBytes; PeakPendingBytes measures
reserved pending capacity, not all process/validator allocations. Incremental framing
avoids repeated prefix scans/tail shifts, excluding caller callbacks, JSON syntax
checks and transport work. Partition guarantees apply to admissible inputs. Each
Write's input-budget admission is atomic; rejected partitions can have different
already delivered prefixes. ReleasedBytes sums confirmed writer counts.
A negative count or one exceeding the write length adds zero, even if the
sink received bytes. Short writes and invalid counts terminate without
replay. Never infer that retrying is safe from a zero counter.

Callbacks run under the processor mutex and must return without reentry. Abort,
Outcome and subsequent calls can wait for them; context cannot interrupt mutex
acquisition or forcibly stop a non-cooperative callback. No detached timeout workers.
Use ReleaseError categories and errors.Is for malformed/incomplete/limit/transport
faults, not diagnostic strings. See [CONTRACTS.md](CONTRACTS.md#stream-release),
[STREAM_MEASUREMENTS.md](STREAM_MEASUREMENTS.md), [examples/streaming_filter](examples/streaming_filter/main.go)
and [examples/json_streaming](examples/json_streaming/main.go).

## Compare policies in CI

Put this test in a consumer module. Replace either factory's pipeline with the
version under review. Keep inputs identical and specify each expected outcome
independently. The test rejects even expected changes for manual review.

```go
package consumer_test

import (
    "bytes"
    "context"
    "testing"

    g "github.com/skosovsky/guardy"
    gt "github.com/skosovsky/guardy/guardytest"
)

func TestDelivery(t *testing.T) {
    suite := func(build func() *g.Pipeline[string]) []gt.BoundaryCase {
        return []gt.BoundaryCase{{
            Name: "hello",
            Want: gt.BoundaryExpectation{
                Action: g.ActionPass, ErrorClass: gt.NoError,
                HandlerCalls: 1, Delivered: "hello",
            },
            New: func() gt.BoundaryRun {
                p := build()
                var sink bytes.Buffer
                calls := 0
                send := func(s string) { calls++; sink.WriteString(s) }
                return func(ctx context.Context) gt.BoundaryObservation {
                    r, err := p.GuardDelivery(ctx, nil, g.NewUserTextPolicy("reader"), "hello")
                    if s, ok := r.DeliverableValue(); ok { send(s) }
                    return gt.BoundaryObservation{
                        Decision: r.Decision, Err: err,
                        HandlerCalls: calls, Delivered: sink.String(),
                    }
                }
            },
        }}
    }
    baseline := suite(func() *g.Pipeline[string] { return g.MustNewPipeline[string]() })
    candidate := suite(func() *g.Pipeline[string] { return g.MustNewPipeline[string]() })
    changes, err := gt.CompareBoundaryCases(t.Context(), baseline, candidate)
    if err != nil || len(changes) != 0 {
        t.Errorf("policy comparison failed %v", changes)
    }
}
```

Run `go test -race ./...`. Use public case names only. See the
[comparison contract](CONTRACTS.md#boundary-comparisons) and
[mutation tests](guardytest/comparison_test.go) for code changes, execution
counts and byte comparisons. Keep attempt-level evaluation in evaly.

## Observe writes across turns

Define the checks, count and exact allowed bytes for each answer, history
record, next request and export. Record each rule **inside** the validator.
Separately intercept the bytes at the writer or the store's commit point.
Capture the checks already made at each write. Treat a disconnected tap as
`no_data` and retain it in the summary as a note for an optional route or a failure
for a required one. A configured boundary or quiet observer
cannot prove a check ran. Keep test data synthetic, log only route and category,
and leave real transports disconnected.

The [four writers](integration/context_policy_reference_test.go) store JSON
projections and read history on turn two. The [journal](guardytest/journal_test.go)
checks a sequence of events and newline-framed records. Both caught 4/4 changes
with zero findings on their clean runs. Each found a skipped rule on clean
input, original history bytes, a duplicate answer and an export envelope.
Both stopped writes on unconfirmed trust and serialization errors.

| Two-turn fixture | One run | Two independent runs | Allocations for two |
| --- | ---: | ---: | ---: |
| Writers | 13.99 µs | 26.68 µs | 226 |
| Journal | 23.39 µs | 79.92 µs | 244 |

Medians of three runs on an Apple M1 Max with Go 1.27.5 and GOMAXPROCS=4.
Wall time varied with host load, especially for the journal (66.87–108.39 µs
for two runs). Run `go test -run '^$' -bench BenchmarkTurnChannels -benchmem -count=3 .`
in integration and use BenchmarkChannelJournal in guardytest. Each verifier
has 12 nonblank body lines excluding closing braces. Only the final success
return matches verbatim. Sharing it would save zero lines after the call.
Keep both as test recipes. A shared API would also need adapters for writer
snapshots and journal ordering.

Run `sh integration/testdata/turns/check.sh` from the root for an isolated
contexty v0.13.4 and prompty v0.17.3 consumer. WithPromptSafe alone leaves
the original in the serialized second request. CurrentTurnPersistPromptSafe
stores the clean representation. The host chooses retention and must clean
each read if it retains originals. Before restoring a token, verify recipient,
session and expiry using host facts. Fetch fresh authorization for the
destination after lookup as in the [restore test](integration/downstream/recipes_e2e_test.go).
Possession of a token grants no permission.

The [external detector example](examples/custom_validator/detector.go) wraps a
synthetic matcher with ValidatorFunc. Run `go test -v .` in examples/custom_validator.
New and known findings export only a category code. A detector error stops
export. Keep diagnostic errors private. The application owns the catalog,
updates and accuracy. The built-in PII matcher covers specific formats only.

## Check release across transport partitions

Call `guardytest.VisitPartitions(ctx, input, budget, visit)` with a fresh
processor, policy state and writer inside each callback. Compare the terminal
category, error class, sequence, released byte count and exact writer prefix
against an explicit expectation. Check the returned error even if all visited
cases passed. See the [consumer test and example](guardytest/partitions_test.go).

| Input | Coverage |
| --- | --- |
| Empty | One invocation with one empty chunk |
| 1–4,091 bytes | Whole, every byte cut including both edges, then widths 1, 3, 7. Full coverage costs n+5 visits including duplicates |
| 4,092–65,536 bytes | Prefix only. Even the largest budget returns ErrIncompleteCoverage |
| Over 65,536 bytes, nil callback or context, budget outside 1–4,096 | Error before any visit |

A smaller budget stops at the specified count with ErrIncompleteCoverage.
Each callback owns its slice and must cooperate with cancellation.
A callback error stops traversal and takes precedence over cancellation.
The count includes the failing invocation. A nil error covers this matrix
only. Other partitions, including arbitrary multi-cut combinations, may differ.

| Fixture | Expected outcome |
| --- | --- |
| UTF-8, CRLF, final tail and JSON escapes | Exact bytes and unit count |
| Denied marker within a record | Units keep the approved prefix. Whole response releases nothing |
| Lost delimiter, including after a prefix | Unit fault before writing the damaged record |
| Deliberately wrong per-chunk matcher | Seven missed matches across eleven variants of a six-byte marker |

Use sufficient input budgets. Received and peak pending bytes can differ on
early termination. Rules on individual records cannot guarantee detection
across records. Exclude ReleaseBestEffort from invariance claims.
[Measurements](STREAM_MEASUREMENTS.md) compare equivalent workloads.

## Packages and optional installation

| Import | Purpose |
| --- | --- |
| `github.com/skosovsky/guardy` | Core BYOT pipeline, typed facts, argument/delivery/HTTP/stream boundaries |
| `github.com/skosovsky/guardy/ext` | Built-in matchers, classifier/semantic adapter, vault, MapSlice (root module) |
| `github.com/skosovsky/guardy/guardytest` | Synthetic outcome, boundary and semantic fixtures (root module) |
| `github.com/skosovsky/guardy/build` | Declarative compiler, separate module |
| `github.com/skosovsky/guardy/ext/jsonredact` | Recursive JSON leaf redaction, separate module |
| `github.com/skosovsky/guardy/ext/jsonschema` | Raw/struct-derived JSON Schema validation, separate module |
| `github.com/skosovsky/guardy/ext/guardyotel` | OTel middleware, separate module |

Install and import only the optional module you use:

```sh
go get github.com/skosovsky/guardy/build
go get github.com/skosovsky/guardy/ext/jsonredact
go get github.com/skosovsky/guardy/ext/jsonschema
go get github.com/skosovsky/guardy/ext/guardyotel
```

For example, a host using optional JSON redaction and schema validation imports:

```go
import (
    "github.com/skosovsky/guardy/ext/jsonredact"
    "github.com/skosovsky/guardy/ext/jsonschema"
)
```

OTel and declarative hosts import `"github.com/skosovsky/guardy/ext/guardyotel"`
and `"github.com/skosovsky/guardy/build"` respectively.

The corresponding Go imports are exactly the paths in the table. Core imports none
of the optional engines. See [ext/jsonschema/UPGRADE.md](ext/jsonschema/UPGRADE.md)
for pinned exact-number, overflow, dialect and reference upgrade probes.

## Detector, vault and telemetry limits

Built-in detector and semantic rule constructors return configuration errors;
Must variants serve static setup.
Regex/wordlist compile at construction. Set bounded stable WithCode identifiers.
PII recognizes a finite set of ASCII email, NANP/+7 phone and Visa/MasterCard shapes;
it does not certify mailbox/phone issuance, Luhn validity or global PII coverage.
Unsupported formats can contain a supported substring and be only partly redacted.
Word boundaries, overlaps and generated replacements follow the explicit
[matcher contract](CONTRACTS.md#standard-matcher-and-classifier-limits).
TagPattern matches configured text patterns, not arbitrary instruction attacks;
TechnicalJSONClassifier is a heuristic with false positives/negatives, not trust evidence.

Caller-supplied synchronous TextClassifier/SemanticDetector callbacks are cooperative.
Scores/thresholds must be finite; NaN/infinity/error/cancellation faults even for an
alleged pass. MapSlice checks independent items, not relationships across messages;
its copy is outer-slice only, so setters must use copy-on-write for reachable aliases.
JSONRedact visits sorted object keys and array indices, continues after deny/correction
to find stronger outcomes, and stops at fault/cancellation. Mandatory outcomes retain
the original document and clear MutatedText.

TokenVault.Store returns `(token, error)`; storage error/panic/empty/identity token
faults without degrading to irreversible replacement. A token is a lookup key, not
a permission grant. Host owns isolation, lifetime, recipient authorization and a
final delivery check after restoration; see [examples/reversible_redaction](examples/reversible_redaction/main.go).

Optional guardyotel.NewMiddleware returns `(middleware, error)` on instrument setup
failure, with safe ConfigurationError and inspectable original cause. MustMiddleware
is static setup; plain nil Meter/Tracer explicitly disables that channel. Runtime
metadata allowlists are opt-in, bounded to 128-byte static identifiers. Raw payload
capture is opt-in; raw errors/report text are never exported. Canonical disposition,
outcome and execution-fault status do not constitute delivery approval or a full
audit ledger. Provider lifecycle is host-owned. See [the sink test](examples/otel_integration/delivery_test.go).

### OpenTelemetry profile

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


Deterministic fixtures measure conformance, not detector accuracy. Evaluate fixed
model/config/dataset identities, benign/adversarial splits, false positives/negatives,
task success, latency and faults separately. There is no live-provider safety claim.

## Development, measurements and release

Use golangci-lint 2.16.0 and govulncheck v1.11.0. Local CI pins Go 1.27.5. Run `make act` for Linux and the native macOS sequence in [verification](docs/verification.md).
Make discovers every module and sets `GOWORK=off` and `GOTOOLCHAIN=local`. Run `make setup`, `make check`, `make test-integration` and
`make test-e2e` sequentially. Unit tests include release protocol fixtures; tagged
profiles cover actual boundary composition and isolated artifact consumers.
See [verification](docs/verification.md) for prerequisites and test selection.
A root `go test ./...` alone excludes nested modules. `make bench` measures local
workloads. Historical wordlist comparison names `baseline_a16279e_runtime_compile`
and `v2_precompiled` are benchmark identifiers, not a module major version:

```sh
go test -bench '^BenchmarkWordlist_Blocklist_Redact_BaselineComparison$' -benchmem ./ext -run '^$'
```

Results depend on machine/workload and do not measure arbitrary callback latency,
semantic accuracy or production throughput. Streaming before/after boundaries and
partition/work limitations are recorded in [STREAM_MEASUREMENTS.md](STREAM_MEASUREMENTS.md).

Release uses Bash, Git, Make, Python 3.9+ and Go. `make release-patch` / `make release`
validate the selected source in an isolated checkout, prepare internal manifests,
and ask before one atomic push: source to main, candidate to exact module tags.
Development replacements remain in main. Recovery uses `make release-inspect`,
`make release-resume` and `make release-finish`; no production release is needed
to run the fixture tests. See the [release runbook](docs/release/runbook.md).

All API changes and earlier transitions are in [MIGRATION.md](MIGRATION.md).
This guide describes the current candidate, without claiming it has been published.

[License](LICENSE).

### Check arguments once per business rule

Run `go test -v ./...` inside each example module.

* [Offer selection](examples/agent_tool_args/choice.go) checks field presence
  and spelling on raw JSON, then uses `ValidatePostBind` to require exactly
  one of `more=true` and a nonblank `slot_ref`. The final guard checks the
  encoded size. Recheck authorization and the live offer at execution.
* [Catalog lookup](examples/struct_validation/domain.go) validates the wire
  schema, binds an external type, and checks the final schema and size.
  Before calling the handler, run a read-only `Pipeline[catalog.Query]`
  with `NewPolicyFuncWithScope` and the current host profile. Compare a
  normalized catalog key, preserve the original checked bytes and dispatch
  only that immutable string. This synthetic key never selects a network host.

Both examples remove two extra JSON parses per accepted fixture from the
business rule. Shape checks, binding and encoding still run. See the
[migration measurements](MIGRATION.md#moving-rules-off-json-strings).

### Reconcile a report and verify a citation

Run `go test -v -run 'ExamplePipeline_(requiredMetrics|exactCitation)|Test(RequiredMetrics|ExactCitation|CitationLimits)' .`
from the root. The [examples](policy_facts_example_test.go) share a
[test-only caller](testdata/facts/facts.go). These examples start with
typed inputs. Enforce the wire schema, including required offsets, before
binding. Keep the inputs frozen until serialization finishes.

1. For a report, authorize and load the source, choose the mandatory metrics
   and compute the expected integer amounts in application code. Supply the
   ledger with `ScopeValue`. The typed rule compares both the payroll impact
   (−2,000 kopecks) and profit delta (+3,000) against the appropriate ID,
   row, data and formula revisions, period, department, unit and currency.
   A missing amount (`METRIC_MISSING`) differs from measured zero. Any
   mismatch (`METRIC_MISMATCH`) blocks the entire report. An unavailable
   checker or missing reference is a system fault.
2. For the answer, also supply the authorized document in scope. Require
   its ID and revision and compare a nonblank quote byte for byte with
   the specified UTF-8 range [start, end). A bad citation blocks delivery
   even when both amounts match. Call `GuardDelivery` on the complete
   answer and serialize only its allowed `Projection()` to the internal
   JSON consumer. Discard on error.

The [integration fixture](integration/report_integration_test.go) uses
local retrieval and audit functions. Run `go test -tags=integration -v
-run TestIntegrationVerifiedReport .` inside integration. One serialized
request publishes once after clarification and a complete revision.
Deduplication lasts only for that in-memory request. Production hosts own
authorization, durable delivery, source preparation, formulas and rounding.

On the [fixed synthetic cases](policy_facts_contract_test.go) the report
missed 0/15 mutations and refused 0/2 valid controls. The answer missed
0/11 citation mutations and refused 0/2 controls. It also rejected a wrong
total with a valid quote. Four separate operational failures prevented
delivery. The recipes share 39 physical lines of function definitions,
including braces, across LedgerKey, complete, Identity.valid, deny,
reconcile and Destination. The answer reuses the same report policy.
There is only one independent use of each rule. Keep citation matching
and mandatory-metric checks as examples. Neither warrants a new API yet.

Exact text proves what was quoted. It cannot establish a conclusion.
With the same exact quote “ФОТ 22000 коп.”, separate host labels mark
“ФОТ снизился с 20000 до 22000 коп.” as false and “ФОТ составил 22000.”
as missing the unit. Neither sentence is part of the checked projection.
Automatic number extraction and inference scoring remain deferred pending
representative labels, measured accuracy and repeated demand.
