package main

import (
	"bytes"
	"context"
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/ext/guardyotel"
)

func TestUnsampledSink(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		text, want  string
		disposition guardy.FailureDisposition
	}{
		{"allowed", "allowed", guardy.DispositionNone},
		{"blocked", "", guardy.DispositionTerminalDeny},
	} {
		t.Run(tc.text, func(t *testing.T) {
			t.Parallel()
			spans := tracetest.NewInMemoryExporter()
			tracer := sdktrace.NewTracerProvider(
				sdktrace.WithSampler(sdktrace.NeverSample()),
				sdktrace.WithSyncer(spans),
			)
			reader := sdkmetric.NewManualReader()
			meter := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			t.Cleanup(func() { _ = tracer.Shutdown(context.Background()); _ = meter.Shutdown(context.Background()) })
			rule := guardy.ValidatorFunc[string](func(_ context.Context, input string) (string, *guardy.Report, error) {
				action := guardy.ActionPass
				if input == "blocked" {
					action = guardy.ActionBlock
				}
				return input, &guardy.Report{Action: action}, nil
			})
			p := guardy.MustNewPipeline(guardy.WithParallel(rule)).MustUse(guardyotel.MustMiddleware[string](
				guardyotel.WithTracer(tracer.Tracer("sample")), guardyotel.WithMeter(meter.Meter("sample")),
			))
			var sink bytes.Buffer

			decision, err := deliver(t.Context(), p, &sink, tc.text)

			if (err != nil) != (tc.want == "") || decision.Disposition != tc.disposition || sink.String() != tc.want ||
				len(spans.GetSpans()) != 0 {
				t.Fatalf("decision=%+v sink=%q spans=%d err=%v", decision, sink.String(), len(spans.GetSpans()), err)
			}
			checkUnsampledMetrics(t, reader, tc.disposition)
		})
	}
}

func checkUnsampledMetrics(t *testing.T, reader *sdkmetric.ManualReader, want guardy.FailureDisposition) {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &data); err != nil {
		t.Fatal(err)
	}
	if len(data.ScopeMetrics) != 1 || len(data.ScopeMetrics[0].Metrics) != 2 {
		t.Fatalf("metrics=%+v", data)
	}
	for _, m := range data.ScopeMetrics[0].Metrics {
		switch d := m.Data.(type) {
		case metricdata.Sum[int64]:
			if m.Name != "guardy.validator.calls" || len(d.DataPoints) != 1 || d.DataPoints[0].Value != 1 {
				t.Fatal(m)
			}
			v, _ := d.DataPoints[0].Attributes.Value("guardy.disposition")
			if v.AsString() != want.String() {
				t.Fatal(v)
			}
		case metricdata.Histogram[float64]:
			if m.Name != "guardy.validator.latency_ms" || len(d.DataPoints) != 1 || d.DataPoints[0].Count != 1 {
				t.Fatal(m)
			}
			v, _ := d.DataPoints[0].Attributes.Value("guardy.disposition")
			if v.AsString() != want.String() {
				t.Fatal(v)
			}
		default:
			t.Fatal(m)
		}
	}
}
