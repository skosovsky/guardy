# Streaming release measurements

Local run on Apple M1 Max, darwin/arm64. Input: 69,632 bytes of benign UTF-8,
4,096 newline-delimited units. No network or semantic detector. Unit rules are
read-only pass; whole-response limit is input size; best-effort units are 1,024
bytes. Figures are a baseline, not acceptance thresholds or provider guarantees.

Reproduce:

```sh
go test -run '^$' -bench '^BenchmarkStreamRelease$' -benchmem -benchtime=100ms .
```

| Profile | Split bytes | Total µs/op | First byte µs/op | Validations/op | B/op | Allocs/op |
|---|---:|---:|---:|---:|---:|---:|
| Whole | 1 | 1,329 | 1,328 | 1 | 434,272 | 41 |
| Whole | 17 | 269 | 268 | 1 | 432,855 | 39 |
| Whole | 1,024 | 166 | 165 | 1 | 425,772 | 31 |
| Whole | 69,632 | 238 | 236 | 1 | 222,498 | 20 |
| Units | 1 | 6,495 | 9.16 | 4,096 | 3,637,811 | 65,542 |
| Units | 17 | 3,799 | 4.41 | 4,096 | 3,637,766 | 65,540 |
| Units | 1,024 | 3,981 | 4.55 | 4,096 | 3,640,330 | 65,541 |
| Units | 69,632 | 6,784 | 13.93 | 4,096 | 3,711,479 | 65,540 |
| Best effort | 1 | 1,684 | 30.91 | 69 | 201,112 | 1,116 |
| Best effort | 17 | 361 | 7.42 | 69 | 200,394 | 1,114 |
| Best effort | 1,024 | 274 | 4.85 | 69 | 200,352 | 1,109 |
| Best effort | 69,632 | 354 | 14.03 | 69 | 271,522 | 1,108 |

Validation count depends on release units, not transport split count. Tiny
transport writes still add processing overhead. Whole-response first-byte latency
includes all buffering and final checks by design. Unit mode pays per-unit scope,
timeout and policy overhead; this run uses deliberately small units. Best-effort
reduces first-byte latency but provides no global secret-safety guarantee.

Allocation figures include pipeline results, scope creation, timeouts and pending
growth. They are not peak retained memory: bounded pending state is measured by
`PeakPendingBytes` and tested separately. Timing is noisy under concurrent local
work; compare multiple runs before drawing performance conclusions.

## Task 22 adversarial matrix

Measured 2026-10-04 on Apple M1 Max, darwin/arm64, Go 1.27.1;
benchmark process default GOMAXPROCS=10. Baseline source: `8b524be`.
The matrix uses sizes 1,024 / 8,192 / 65,536 bytes and transport splits
1 / 17 / full input. Escaped nested JSON rounds its body down to whole
escape fragments, so actual input bytes can be a few bytes below the named size.
Cases cover a newline arriving only at the end, nested JSON with escaped quotes
and backslashes, an unfinished JSON string, a complete value followed by long
whitespace, and many two-byte newline units in one transport write.

Reproduce the bounded matrix (one measured operation per case):

```sh
go test -run '^$' -bench '^BenchmarkStream(Adversarial|Components)$' -benchmem -benchtime=1x .
```

`framing` measures framing **and pending accumulation**, including buffer growth
and construction, while bypassing scopes, policy validation and writer calls.
`processor` exercises the actual Write/Complete path, with an empty pipeline,
explicit internal delivery permissions for text and technical JSON, and
`io.Discard` as transport. Its JSON path still checks syntax before and after
validation. Component sub-benchmarks separately measure scope construction,
empty-pipeline GuardDelivery, and discard writing. Subtracting timings is not a
reliable way to price individual callbacks: construction, cancellation timeouts,
JSON syntax checks and result allocations remain in the full processor path.

Every successful processor case checks actual released bytes. Unfinished JSON
checks a terminal `StreamIncomplete` outcome with zero released bytes, rather
than benchmarking an incorrectly accepted truncated value. The matrix also
checks observed pending bytes against its configured budget. Scope, validator
and writer remain caller-owned cooperative work; these figures cannot bound
latency of a network, semantic detector, or callback that ignores cancellation.

The baseline and after runs are single samples under concurrent local work;
they establish an algorithmic regression example, not stable throughput or CI
wall-clock thresholds. The deterministic scanner/buffer operation tests are the
acceptance check for linear work. Allocation totals include all temporary
objects and are distinct from retained pending capacity. In baseline isolated
unfinished framing, the terminal failure cleared the pending slice before its
metric was recorded; use the full processor's peak metric for that case.

Selected processor results, 64 KiB nominal size (ms/op; B/op and allocations
include validation and delivery). Full input means one Write.

| Case | Split | Before ms | After ms | Before B/op | After B/op | Before allocs | After allocs |
|---|---:|---:|---:|---:|---:|---:|---:|
| long-newline | 1 | 722.533 | 1.514 | 352,304 | 198,000 | 40 | 35 |
| long-newline | full | 0.046 | 0.155 | 132,400 | 132,464 | 19 | 19 |
| nested-json | 1 | 2688.124 | 2.935 | 671,160 | 516,856 | 72 | 67 |
| nested-json | full | 0.678 | 0.751 | 451,256 | 451,320 | 51 | 51 |
| unfinished-json | 1 | 2667.463 | 1.906 | 286,240 | 131,936 | 26 | 21 |
| unfinished-json | full | 0.190 | 0.719 | 66,336 | 66,400 | 5 | 5 |
| trailing-whitespace | 1 | 1437.211 | 1.746 | 485,232 | 330,944 | 53 | 48 |
| trailing-whitespace | full | 0.252 | 0.332 | 265,344 | 265,408 | 32 | 32 |
| many-short-units | 1 | 28.061 | 47.931 | 27,853,536 | 28,051,600 | 491,526 | 491,542 |
| many-short-units | full | 41.949 | 70.262 | 27,919,088 | 28,116,816 | 491,525 | 491,535 |

The one-byte large-unit cases remove repeated prefix scanning. The many-short-unit
case still pays scope, timeout, pipeline and delivery costs for every two-byte unit;
this sample does not show an overall throughput improvement for every partition.
The after-run operation counters record one framing visit per input byte in these
single-unit cases, and 65,536 visits for the 32,768 short units. Ring accumulation,
growth and copying into validation strings stay below four input lengths in this
matrix; these counters exclude callback allocations and JSON syntax validation.

The full processor reports peak **retained ring allocation**, including unused
capacity, bounded by MaxPendingBytes. At nominal 64 KiB with a one-byte split, long
newline and trailing whitespace retain 65,536 bytes; nested JSON retains 65,533
bytes, and unfinished JSON 65,529 bytes. With split=17, newline/trailing whitespace
growth reserves 65,538 bytes, exactly their configured pending budget. Many-short-unit peaks depend on transport
split (tiny writes retain a tiny ring, a full Write can retain 65,536 bytes). Terminal
completion or failure clears the retained allocation. The isolated framing metric
also samples retained allocation before terminal failure; baseline metrics counted
logical slice bytes and do not establish an equivalent capacity bound.

Framing plus accumulation only, split=1 (ms/op):

| Case | Nominal bytes | Before ms | After ms |
|---|---:|---:|---:|
| long-newline | 1,024 | 0.249 | 0.070 |
| long-newline | 8,192 | 11.382 | 0.170 |
| long-newline | 65,536 | 714.411 | 0.989 |
| nested-json | 1,024 | 0.682 | 0.040 |
| nested-json | 8,192 | 41.420 | 0.246 |
| nested-json | 65,536 | 2675.530 | 1.207 |

Component after-run sample: scope 2.208 µs / 48 B / 1 allocation; empty-pipeline
validation 15.541 µs / 512 B / 8 allocations; discard writer 0.625 µs / 0 B /
0 allocations. One-operation measurements include cold effects and are illustrative.
The full raw before/after matrix is retained with the task acceptance logs.

## Task 27 T04 boundary checks

Measured 2026-10-06 on the same Apple M1 Max, darwin/arm64, default
GOMAXPROCS=10. Before source: `f221001`; after: T04 working diff.
The reproducible adversarial/component command above was run with `-benchtime=1x`
before and after; complete raw matrices are in `task27-evidence/t04-bench-*.txt`.
These are single-operation samples under concurrent local work; they do not
establish a throughput improvement or callback latency guarantee.

For the processor long-newline 1,024-byte / split-17 case, reserved pending
capacity was 1,026 bytes before and 1,025 after, matching its configured
MaxUnitBytes=1,025. Framing visits stayed 1,024 and copied bytes stayed 3,119.
The isolated framing benchmark bypasses processor admission and retains its
separate MaxPendingBytes budget; it does not measure the new newline admission
cap. Deterministic work/race tests remain the algorithmic acceptance evidence.

Newline tails exactly at the unit limit await trusted Complete; a following byte
or newline faults before buffering it. The unit budget includes delimiters.
Partition equivalence applies to admissible inputs. Atomic per-Write input-budget
admission can yield different irreversible prefixes for overbudget partitions.
All processor callbacks (scope, validation, writer, observer) execute under its
mutex, must return and must not reenter. Abort/Outcome wait for blocked callbacks;
cooperative cancellation supplies no forced termination or detached timeout worker.

## Task 27 T05 output framing

Before source: `f07f82b`; after: T05 working diff, measured 2026-10-06 on the same
Apple M1 Max/darwin-arm64, default GOMAXPROCS=10. Both adversarial/component
matrices used `-benchtime=1x` with the command above. Raw runs are retained in
`task27-evidence/t05-bench-before.txt` and `t05-bench-after.txt`. Both matrices
passed their actual-release/work/buffer checks. Timings are individual local
samples, not evidence of a throughput improvement or an acceptance threshold.

Approved output now receives the same profile-aware representation check as
source/fallback: JSON unit output must be one object/array, newline output one
unit. Unit/partial expanded output receives the unit byte budget before writer
calls; whole-response expansion uses the overall output budget. Framing state
and admission limits remain unchanged by T05. JSON validity and representation
checks are processing work separate from incremental scanner visit counters.

## 2026-12-21 paired runs against v0.14.3

Apple M1 Max, darwin/arm64, Go 1.27.5, GOMAXPROCS=4, GOWORK=off.
Tag dfe4b9d used x/sync v0.23.0 and candidate e45e2be used v0.25.0.
The three benchmark files and stream_work_test.go matched byte for byte.
We compiled test binaries once per revision and package. We alternated
old/new and new/old for ten pairs at 150 ms per case, with allocation
reporting. Compare each workload only with its counterpart. Benchstat
(golang.org/x/perf 331cfee220ce) compares the two sample distributions
without using pair identity. Local scheduling noise affects timings.

Reproduce each side with the following filters, alternating the order
across pairs. Append outputs by revision for `benchstat old.txt new.txt`.

```sh
export GOWORK=off GOMAXPROCS=4
go test -c -o "$out/root.test" .
go test -c -o "$out/bind.test" ./internal/jsondoc
"$out/root.test" -test.run='^$' -test.bench='^BenchmarkStreamAdversarial$/^processor$/^(long-newline|many-short-units)$/^size-(1024|65536)$/^split-(1|17|1024|65536)$' -test.benchmem -test.benchtime=150ms
"$out/root.test" -test.run='^$' -test.bench='^BenchmarkPipelineRunPolicies$' -test.benchmem -test.benchtime=150ms
"$out/bind.test" -test.run='^$' -test.bench='^BenchmarkBindNumbers$' -test.benchmem -test.benchtime=150ms
```

Medians below use tag / candidate, with one value when equal.
Stream labels give input bytes and chunk bytes. Copy counts bytes moved by
the pending buffer. Scan counts byte visits by the scanner. Peak is the
processor's pending high-water metric in bytes. Other labels give policy
or number counts. Dashes indicate metrics outside those benchmarks.

| Workload | ns/op | B/op | allocs/op | Copy B | Scan visits | Peak B |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| long-newline/1024/1 | 32581 / 30546 | 4416 | 28 | 3071 | 1024 | 1024 |
| long-newline/1024/17 | 9494 / 8786.5 | 4680 | 24 | 3119 | 1024 | 1025 |
| long-newline/1024/1024 | 6559 / 6073 | 3392 | 18 | 2048 | 1024 | 1024 |
| many-short-units/1024/1 | 764968.5 / 772126.5 | 397899 | 7173 | 2049 | 1024 | 2 |
| many-short-units/1024/17 | 637980.5 / 825304.5 | 397963.5 / 397964.5 | 7173 | 2049 | 1024 | 34 |
| many-short-units/1024/1024 | 603775.5 / 646468.5 | 398915.5 / 398916 | 7172 | 2048 | 1024 | 1024 |
| long-newline/65536/1 | 2136449 / 1894500.5 | 197953 / 197953.5 | 34 | 196607 | 65536 | 65536 |
| long-newline/65536/17 | 457294 / 390201.5 | 218954 | 30 | 200687 | 65536 | 65537 |
| long-newline/65536/65536 | 307366 / 251930.5 | 132416 / 132417 | 18 | 131072 | 65536 | 65536 |
| many-short-units/65536/1 | 57725512 / 54675560 | 25428889 / 25428833 | 458759 | 131073 | 65536 | 2 |
| many-short-units/65536/17 | 48906156 / 41972365 | 25428946 / 25428960 | 458759 | 131073 | 65536 | 34 |
| many-short-units/65536/65536 | 50119322 / 44475638 | 25494430 / 25494408 | 458758 | 131072 | 65536 | 65536 |
| PipelineRunPolicies/0 | 54.015 / 51.19 | 32 | 2 | — | — | — |
| PipelineRunPolicies/1 | 159.75 / 141.65 | 80 | 3 | — | — | — |
| PipelineRunPolicies/8 | 451 / 473.45 | 80 | 3 | — | — | — |
| PipelineRunPolicies/64 | 2989.5 / 3387.5 | 80 | 3 | — | — | — |
| BindNumbers/16 | 1921 / 1981 | 904 | 13 | — | — | — |
| BindNumbers/256 | 20116 / 20557 | 7193 | 21 | — | — | — |
| BindNumbers/4096 | 337760 / 342511.5 | 171003 / 171006 | 32 | — | — | — |

The first comparison flagged many-short-units/1024/17 at +29.36% time
(p=0.002) and BindNumbers/4096 at +3 B/op (p=0.008) with unchanged
allocation counts. These are individual comparisons across many metrics.
We repeated both flagged cases for 20 fresh pairs at 600 ms each, starting
with the candidate, reversing order each pair. Short units took 696.2 vs
703.3 µs (p=0.602). BindNumbers/4096 bytes no longer differed significantly
(p=0.772), with 32 allocations on each side. Neither signal reproduced.
The work-bound tests and the policy allocation check passed on both trees.
No stream optimization is justified by these results. At 64 KiB in one
write both trees used 18 allocations for one record and 458,758 for 32,768
records. A comparison across these different record counts measures the
cost of per-record work. It cannot establish a version regression.

### Bounded partition experiment

The old local generator occupied 14 lines including its declaration and
closing brace. In a consumer, replace it and the one-line loop header with a
callback invocation and an error check. Counting the closure terminator and
a three-line error check gives 5 lines instead of 15, saving 10 lines while
keeping assertions unchanged. An internal package shares the generator with
the root tests to avoid a circular import. Only small indexed fixtures collect
their cases. The public visitor retains no earlier or future variants.

A four-variant prefix used 112 B and four allocations at both 64 bytes and
64 KiB (three runs). On the latter input the previous generator constructed
65,541 variants. Cancellation after the first callback stopped at one.
Nine short stream fixtures passed all 157 visits. The one deliberately
incorrect transport filter missed seven of eleven cases, detecting the planted
defect. This supports exposing VisitPartitions for tests. No application
migration is required.

### 2026-12-21 rerun after transport accounting changes

After moving the two-write tests to the shared generator and updating
transport error handling, we repeated the entire ten-pair comparison above
on dbda4a1 against dfe4b9d. Same toolchain, hardware, settings, workload
files and units. This table supersedes the earlier candidate for release
assessment. The two-write fixtures keep both edge cuts and both Write calls.
The best-effort UTF-8 example checks only its own fixed input and policy.

| Workload | ns/op | B/op | allocs/op | Copy B | Scan visits | Peak B |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| long-newline/1024/1 | 32689 / 32452.5 | 4416 | 28 | 3071 | 1024 | 1024 |
| long-newline/1024/17 | 8325.5 / 8586 | 4680 | 24 | 3119 | 1024 | 1025 |
| long-newline/1024/1024 | 6657.5 / 5413 | 3392 | 18 | 2048 | 1024 | 1024 |
| many-short-units/1024/1 | 666447.5 / 835733 | 397900 / 397901 | 7173 | 2049 | 1024 | 2 |
| many-short-units/1024/17 | 698828 / 789660 | 397963.5 | 7173 | 2049 | 1024 | 34 |
| many-short-units/1024/1024 | 822893.5 / 697038 | 398916.5 / 398917 | 7172 | 2048 | 1024 | 1024 |
| long-newline/65536/1 | 2003907.5 / 2174178 | 197952.5 / 197953.5 | 34 | 196607 | 65536 | 65536 |
| long-newline/65536/17 | 467250 / 396988 | 218953 / 218954 | 30 | 200687 | 65536 | 65537 |
| long-newline/65536/65536 | 324756 / 221766 | 132417 / 132416.5 | 18 | 131072 | 65536 | 65536 |
| many-short-units/65536/1 | 43608520 / 44810666 | 25428806 / 25428782 | 458758 | 131073 | 65536 | 2 |
| many-short-units/65536/17 | 48201807 / 40294094 | 25428894 / 25428896 | 458759 / 458758.5 | 131073 | 65536 | 34 |
| many-short-units/65536/65536 | 44186032 / 46843312 | 25494378 / 25494328 | 458758 / 458757 | 131072 | 65536 | 65536 |
| PipelineRunPolicies/0 | 49.82 / 51.895 | 32 | 2 | — | — | — |
| PipelineRunPolicies/1 | 156.65 / 168.7 | 80 | 3 | — | — | — |
| PipelineRunPolicies/8 | 534.8 / 461.2 | 80 | 3 | — | — | — |
| PipelineRunPolicies/64 | 3509 / 3579 | 80 | 3 | — | — | — |
| BindNumbers/16 | 2031 / 2001 | 904 | 13 | — | — | — |
| BindNumbers/256 | 22945.5 / 21049.5 | 7193 | 21 | — | — | — |
| BindNumbers/4096 | 391583 / 368952 | 171007 / 171003.5 | 32 | — | — | — |

Benchstat flagged slower one-byte writes on many-short-units/1024
(+25.40%, p<0.001) and long-newline/65536 (+8.50%, p=0.029).
The former also used one additional byte per operation (p=0.032).
Three cases appeared faster (long-newline/1024/1024, long-newline/65536/65536
and many-short-units/65536/17). These exploratory comparisons are unadjusted
for multiple testing.

For the two slower cases we ran another 20 alternating pairs at 600 ms
per case, candidate first in odd pairs. Medians were 828.2 vs 896.5 µs
(p=0.429) and 2.453 vs 2.603 ms (p=0.253). The former's B/op difference
also lost significance (p=0.354). Both candidate medians remained higher.
Copy, scan, peak and allocation counts agreed in the repeated cases.
These results leave room for small effects. They do not establish a
reproducible regression or a general speedup. Keep the checks in place
and make no performance change on this evidence.
