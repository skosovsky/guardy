package guardyotel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/skosovsky/guardy"
)

type capture struct {
	reader *sdkmetric.ManualReader
	spans  *tracetest.InMemoryExporter
	opts   []Option
}

func newCapture(t *testing.T) capture {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	spans := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(spans))
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()); _ = mp.Shutdown(context.Background()) })
	return capture{
		reader,
		spans,
		[]Option{WithTracer(tp.Tracer("test")), WithMeter(mp.Meter("test")), WithIncludePayloads(false)},
	}
}

func (c capture) attributes(t *testing.T, wantSpans, wantMetrics int, status codes.Code) []attribute.Set {
	t.Helper()
	spans := c.spans.GetSpans()
	var data metricdata.ResourceMetrics
	if err := c.reader.Collect(t.Context(), &data); err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{spans, data} {
		encoded, err := json.Marshal(v)
		if err != nil || strings.Contains(string(encoded), "PRIVATE-") {
			t.Fatalf("unexpected export %s err=%v", encoded, err)
		}
	}
	if len(spans) != wantSpans {
		t.Fatalf("spans=%d want %d", len(spans), wantSpans)
	}
	var sets []attribute.Set
	description := ""
	if status == codes.Error {
		description = "validator error"
	}
	for _, span := range spans {
		if span.Status.Description != description {
			t.Fatalf("unexpected description %q", span.Status.Description)
		}
		if span.Name != "guardy.validator.parallel" || span.Status.Code != status || len(span.Events) != 0 {
			t.Fatalf("unexpected span %+v", span)
		}
		sets = append(sets, attribute.NewSet(span.Attributes...))
	}
	points := metricAttrs(t, data)
	if len(points) != wantMetrics {
		t.Fatalf("points=%d want %d", len(points), wantMetrics)
	}
	return append(sets, points...)
}

func metricAttrs(t *testing.T, data metricdata.ResourceMetrics) []attribute.Set {
	t.Helper()
	var sets []attribute.Set
	seen := map[string]bool{}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if seen[m.Name] {
				t.Fatal("duplicate instrument", m.Name)
			}
			seen[m.Name] = true
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				if m.Name != "guardy.validator.calls" || len(d.DataPoints) != 1 || d.DataPoints[0].Value != 1 {
					t.Fatal(m)
				}
				sets = append(sets, d.DataPoints[0].Attributes)
			case metricdata.Histogram[float64]:
				if m.Name != "guardy.validator.latency_ms" || len(d.DataPoints) != 1 || d.DataPoints[0].Count != 1 ||
					d.DataPoints[0].Sum < 0 {
					t.Fatal(m)
				}
				sets = append(sets, d.DataPoints[0].Attributes)
			default:
				t.Fatal(m)
			}
		}
	}
	return sets
}

func TestInterruptedValidator(t *testing.T) {
	t.Parallel()
	for _, phase := range []string{"parallel", "sequential"} {
		for _, kind := range []string{"panic", "cancel"} {
			t.Run(phase+"/"+kind, func(t *testing.T) {
				t.Parallel()
				checkInterrupted(t, phase, kind)
			})
		}
	}
}

func checkInterrupted(t *testing.T, phase, kind string) {
	t.Helper()
	c := newCapture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cause := errors.New("PRIVATE-panic")
	rule := guardy.ValidatorFunc[string](
		func(ctx context.Context, _ string) (string, *guardy.Report, error) {
			if kind == "panic" {
				panic(cause)
			}
			cancel()
			return "", nil, ctx.Err()
		},
	)
	opt, spans := guardy.WithParallel(rule), 1
	if phase == "sequential" {
		opt, spans = guardy.WithSequential(rule), 0
	}
	p := guardy.MustNewPipeline(opt).MustUse(MustMiddleware[string](c.opts...))

	_, err := p.Run(ctx, guardy.MapScope{"subject": "PRIVATE-scope"}, "PRIVATE-input")

	if kind == "cancel" && !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel err=%v", err)
	}
	if kind == "panic" && !errors.Is(err, cause) {
		t.Fatalf("panic err=%v", err)
	}
	fault := guardy.Decision{Disposition: guardy.DispositionSystemFault}
	for _, attrs := range c.attributes(t, spans, 2, codes.Error) {
		checkDecisionAttrs(t, attrs, fault, fault, false)
		got, _ := attrs.Value("guardy.phase")
		if got.AsString() != phase {
			t.Fatal(got)
		}
	}
}

func TestChannelsAndLabels(t *testing.T) {
	t.Parallel()
	approved := strings.Repeat("é", 64)
	oversized := approved + "x"
	for _, tc := range []struct {
		name           string
		opts           []Option
		spans, metrics int
	}{
		{"both", nil, 1, 2},
		{"metrics", []Option{WithTracer(nil)}, 0, 2},
		{"traces", []Option{WithMeter(nil)}, 1, 0},
		{"neither", []Option{WithTracer(nil), WithMeter(nil)}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newCapture(t)
			labels := []string{approved, oversized}
			opts := c.opts
			opts = append(opts, WithAllowedMetadata(labels, labels))
			opts = append(opts, tc.opts...)
			rule := guardy.ValidatorFunc[string](func(context.Context, string) (string, *guardy.Report, error) {
				return "PRIVATE-output", &guardy.Report{
					Action:    guardy.ActionPass,
					Validator: approved,
					Code:      oversized,
					Reason:    "PRIVATE-reason",
					Feedback:  "PRIVATE-feedback",
				}, nil
			})
			p := guardy.MustNewPipeline(guardy.WithParallel(rule)).MustUse(MustMiddleware[string](opts...))

			result, err := p.Run(t.Context(), guardy.MapScope{"subject": "PRIVATE-scope"}, "PRIVATE-input")

			if err != nil || result.PolicyDecision().Disposition != guardy.DispositionNone {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			for _, attrs := range c.attributes(t, tc.spans, tc.metrics, codes.Ok) {
				name, ok := attrs.Value("guardy.validator")
				if !ok || name.AsString() != approved || attrs.HasValue("guardy.code") {
					t.Fatal(attrs.ToSlice())
				}
			}
		})
	}
}

func TestApprovedCodeAndOmittedValidator(t *testing.T) {
	t.Parallel()
	approved := strings.Repeat("x", 128)
	oversized := approved + "y"
	for _, name := range []string{"PRIVATE-unlisted", oversized} {
		c := newCapture(t)
		c.opts = append(c.opts, WithAllowedMetadata([]string{oversized}, []string{approved}))
		rule := guardy.ValidatorFunc[string](func(_ context.Context, s string) (string, *guardy.Report, error) {
			return s, &guardy.Report{Action: guardy.ActionPass, Validator: name, Code: approved}, nil
		})
		pipeline := guardy.MustNewPipeline(guardy.WithParallel(rule)).MustUse(MustMiddleware[string](c.opts...))

		_, err := pipeline.Run(t.Context(), nil, "text")

		if err != nil {
			t.Fatal(err)
		}
		for _, attrs := range c.attributes(t, 1, 2, codes.Ok) {
			code, ok := attrs.Value("guardy.code")
			if !ok || code.AsString() != approved || attrs.HasValue("guardy.validator") {
				t.Fatal(attrs.ToSlice())
			}
		}
	}
}

func TestPhaseEntryAndCancellation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		phase        string
		cancelled    bool
		calls, spans int
	}{
		{"sequential", true, 0, 0},
		{"policy", true, 0, 0},
		{"policy", false, 1, 0},
		{"parallel", true, 1, 1},
		{"parallel", false, 1, 1},
	} {
		t.Run(tc.phase, func(t *testing.T) {
			t.Parallel()
			c := newCapture(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			rule := guardy.ValidatorFunc[string](func(ctx context.Context, s string) (string, *guardy.Report, error) {
				calls++
				return s, &guardy.Report{Action: guardy.ActionPass}, ctx.Err()
			})
			p := phasePipeline(tc.phase, rule).MustUse(MustMiddleware[string](c.opts...))
			if tc.cancelled {
				cancel()
			}

			_, err := p.Run(ctx, guardy.MapScope{"subject": "PRIVATE-scope"}, "PRIVATE-input")

			if calls != tc.calls || errors.Is(err, context.Canceled) != tc.cancelled || (!tc.cancelled && err != nil) {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			status := codes.Ok
			if tc.cancelled {
				status = codes.Error
			}
			for _, attrs := range c.attributes(t, tc.spans, tc.calls*2, status) {
				phase, _ := attrs.Value("guardy.phase")
				fault, _ := attrs.Value("guardy.error")
				if phase.AsString() != tc.phase || fault.AsBool() != tc.cancelled {
					t.Fatal(attrs.ToSlice())
				}
			}
		})
	}
}

func phasePipeline(phase string, rule guardy.Validator[string]) *guardy.Pipeline[string] {
	switch phase {
	case "sequential":
		return guardy.MustNewPipeline(guardy.WithSequential(rule))
	case "policy":
		return guardy.MustNewPipeline(guardy.WithPolicyValidators(guardy.MustPolicyFuncWithScope(nil,
			func(ctx context.Context, s string, scope guardy.ExecutionScope) (string, *guardy.Report, error) {
				if subject, ok := scope.Lookup("subject"); !ok || subject != "PRIVATE-scope" {
					return "", nil, errors.New("missing test subject")
				}
				return rule.Validate(ctx, s)
			})))
	default:
		return guardy.MustNewPipeline(guardy.WithParallel(rule))
	}
}
