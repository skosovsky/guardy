# Validator telemetry and delivery

Run `go run .` for the streaming example and `go test -race -run TestUnsampledSink -v .` for the in-memory SDK control. The host owns both providers.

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
