package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	g "github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/ext"
	gt "github.com/skosovsky/guardy/guardytest"
)

func Example_externalRule() {
	for _, s := range []string{sample, "known:" + sample, "hello"} {
		wire, _, err := checkedExport(context.Background(), syntheticDetector, s)
		if err != nil && len(wire) == 0 {
			continue
		}
		fmt.Println(string(wire))
	}
	// Output:
	// {"code":"synthetic_match"}
	// {"code":"synthetic_match"}
	// {"value":"hello","channel":"export","fallback":false}
}

func TestDetectorExport(t *testing.T) {
	t.Parallel()
	failure := func(context.Context, string) (finding, error) { return finding{}, errors.New(sample) }
	for _, tc := range []struct {
		name, input string
		scan        detector
		disposition g.FailureDisposition
		code, wire  string
	}{
		{"new", sample, syntheticDetector, g.DispositionTerminalDeny, category, `{"code":"synthetic_match"}`},
		{"known", "known:" + sample, syntheticDetector, g.DispositionTerminalDeny, category, `{"code":"synthetic_match"}`},
		{"fault", sample, failure, g.DispositionSystemFault, g.CodeValidatorFailed, ""},
		{"clean", "hello", syntheticDetector, g.DispositionNone, "", `{"value":"hello","channel":"export","fallback":false}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pii, err := ext.NewPIIValidator()
			if err != nil {
				t.Fatal("PII setup")
			}
			control := g.MustNewPipeline(g.WithSequential(pii))

			baseline, controlErr := control.GuardDelivery(t.Context(), nil, g.NewUserTextPolicy("export"), tc.input)
			wire, d, err := checkedExport(t.Context(), tc.scan, tc.input)

			if controlErr != nil || !baseline.Deliverable || baseline.Value != tc.input {
				t.Fatal("invalid PII control")
			}
			if d.Disposition != tc.disposition || d.Code != tc.code ||
				(err == nil) != (tc.disposition == g.DispositionNone) ||
				string(wire) != tc.wire ||
				bytes.Contains(wire, []byte(sample)) {
				t.Fatal("unexpected export")
			}
		})
	}
}

func TestDetectorComparison(t *testing.T) {
	t.Parallel()
	makeSuite := func(scan detector, want gt.BoundaryExpectation) []gt.BoundaryCase {
		return []gt.BoundaryCase{{Name: "detector", Want: want, New: func() gt.BoundaryRun {
			return func(ctx context.Context) gt.BoundaryObservation {
				wire, d, err := checkedExport(ctx, scan, sample)
				return gt.BoundaryObservation{Decision: d, Err: err, Delivered: string(wire)}
			}
		}}}
	}
	blocked := makeSuite(syntheticDetector, gt.BoundaryExpectation{
		Action:      g.ActionBlock,
		Disposition: g.DispositionTerminalDeny,
		Code:        category,
		ErrorClass:  gt.Denied,
		Delivered:   `{"code":"synthetic_match"}`,
	})
	broken := makeSuite(
		func(context.Context, string) (finding, error) { return finding{}, errors.New(sample) },
		gt.BoundaryExpectation{
			Action:      g.ActionPass,
			Disposition: g.DispositionSystemFault,
			Code:        g.CodeValidatorFailed,
			ErrorClass:  gt.Fault,
		},
	)

	report, err := gt.CompareBoundaryCases(t.Context(), blocked, broken)
	data, encodeErr := json.Marshal(report)

	if err != nil || encodeErr != nil || len(report) != 1 || !bytes.Contains(data, []byte("detector")) ||
		!bytes.Contains(data, []byte("delivered")) || bytes.Contains(data, []byte(sample)) {
		t.Fatal("invalid diagnostics")
	}
}
