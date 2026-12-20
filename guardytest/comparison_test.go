package guardytest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	g "github.com/skosovsky/guardy"
	gt "github.com/skosovsky/guardy/guardytest"
)

const marker = "PRIVATE-MARKER"

func deliveryCase(name string, mask bool, raw string, calls int) gt.BoundaryCase {
	want := gt.BoundaryExpectation{
		Action:       g.ActionPass,
		ErrorClass:   gt.NoError,
		HandlerCalls: calls,
		CanonicalRaw: raw,
		Delivered:    marker,
	}
	if mask {
		want.Delivered = "safe"
	}
	return gt.BoundaryCase{Name: name, Want: want, New: func() gt.BoundaryRun {
		var sink bytes.Buffer
		count := 0
		handler := func() { count++ }
		bound := g.MustCompileArgs(g.MustNewPipeline[string](), g.WithArgsCodec(
			func(s string, value *string) error { *value = s; return nil },
			func(string) (string, error) { return raw, nil },
		))
		return func(ctx context.Context) gt.BoundaryObservation {
			args, err := bound.Validate(ctx, nil, "{}")
			if err != nil {
				return gt.BoundaryObservation{Decision: args.Decision, Err: err}
			}
			for range calls {
				handler()
			}
			text := marker
			if mask {
				text = strings.ReplaceAll(text, marker, "safe")
			}
			guarded, err := g.MustNewPipeline[string]().GuardDelivery(ctx, nil, g.NewUserTextPolicy("reader"), text)
			if value, ok := guarded.DeliverableValue(); ok {
				sink.WriteString(value)
			}
			return gt.BoundaryObservation{
				Decision:     guarded.Decision,
				Err:          err,
				CanonicalRaw: args.SanitizedRaw,
				Delivered:    sink.String(),
				HandlerCalls: count,
			}
		}
	}}
}

type rejected struct{}

func (*rejected) ValidatePostBind(context.Context) error { return errors.New(marker) }

func correctionCase(post bool) gt.BoundaryCase {
	code := g.CodeJSONInvalid
	if post {
		code = g.CodePostBindViolation
	}
	want := gt.BoundaryExpectation{
		Action:      g.ActionRetry,
		Disposition: g.DispositionRetryableCorrection,
		Code:        code,
		ErrorClass:  gt.Correction,
	}
	return gt.BoundaryCase{Name: "code", Want: want, New: func() gt.BoundaryRun {
		codec := g.WithArgsCodec(func(string, *rejected) error {
			if post {
				return nil
			}
			return errors.New(marker)
		}, func(rejected) (string, error) { return "{}", nil })
		p := g.MustCompileArgs(g.MustNewPipeline[string](), codec)
		return func(ctx context.Context) gt.BoundaryObservation {
			args, err := p.Validate(ctx, nil, "{}")
			return gt.BoundaryObservation{Decision: args.Decision, Err: err, CanonicalRaw: args.SanitizedRaw}
		}
	}}
}

func failureCase(fault bool) gt.BoundaryCase {
	want := gt.BoundaryExpectation{Action: g.ActionBlock, Disposition: g.DispositionTerminalDeny, ErrorClass: gt.Denied}
	if fault {
		want = gt.BoundaryExpectation{
			Action:      g.ActionPass,
			Disposition: g.DispositionSystemFault,
			ErrorClass:  gt.Fault,
			Code:        g.CodeValidatorFailed,
		}
	}
	return gt.BoundaryCase{Name: "failure", Want: want, New: func() gt.BoundaryRun {
		rule := g.ValidatorFunc[string](func(_ context.Context, text string) (string, *g.Report, error) {
			if fault {
				return text, nil, errors.New(marker)
			}
			return text, &g.Report{Action: g.ActionBlock}, nil
		})
		p := g.MustCompileArgs[struct{}](g.MustNewPipeline(g.WithSequential(rule)))
		return func(ctx context.Context) gt.BoundaryObservation {
			args, err := p.Validate(ctx, nil, "{}")
			return gt.BoundaryObservation{Decision: args.Decision, Err: err}
		}
	}}
}

func policies() ([]gt.BoundaryCase, []gt.BoundaryCase) {
	left := []gt.BoundaryCase{
		deliveryCase("mask", true, marker, 1),
		deliveryCase("canonical", true, "{}", 1),
		deliveryCase("calls", true, "{}", 1),
		correctionCase(false),
		failureCase(false),
	}
	right := []gt.BoundaryCase{
		deliveryCase("mask", false, marker, 1),
		deliveryCase("canonical", true, marker, 1),
		deliveryCase("calls", true, "{}", 2),
		correctionCase(true),
		failureCase(true),
	}
	slices.Reverse(right)
	return left, right
}

func TestPolicyChanges(t *testing.T) {
	t.Parallel()
	left, right := policies()
	expected := []string{
		"calls handler_calls",
		"canonical canonical_raw",
		"code code",
		"failure action disposition code error_class",
		"mask delivered",
	}
	for _, pair := range [][2][]gt.BoundaryCase{{left, right}, {right, left}} {
		report, err := gt.CompareBoundaryCases(t.Context(), pair[0], pair[1])
		if err != nil || len(report) != len(expected) {
			t.Fatalf("oracle or count: %v %v", err, report)
		}
		for i, row := range report {
			if row.Name+" "+strings.Join(row.Changed, " ") != expected[i] || len(row.Left)+len(row.Right) > 0 {
				t.Error(row)
			}
		}
		t.Logf("detected=%d/5 allowed on both sides=3/3 correction=1/1 denial to fault=1/1", len(report))
	}
	for _, suite := range [][]gt.BoundaryCase{left, right} {
		report, err := gt.CompareBoundaryCases(t.Context(), suite, suite)
		if err != nil || len(report) != 0 {
			t.Error(err, report)
		}
		t.Logf("control differences=%d/5", len(report))
	}
}

func TestBadOracles(t *testing.T) {
	t.Parallel()
	c := deliveryCase("control", false, marker, 1)
	c.Want.Delivered = "safe"
	suite := []gt.BoundaryCase{c}

	report, err := gt.CompareBoundaryCases(t.Context(), suite, suite)

	if err == nil || len(report) != 1 || len(report[0].Changed) != 0 ||
		!slices.Equal(report[0].Left, []string{"delivered"}) ||
		!slices.Equal(report[0].Right, []string{"delivered"}) {
		t.Fatal("both oracles must fail")
	}
}

func TestSuiteShape(t *testing.T) {
	t.Parallel()
	base := deliveryCase("control", true, marker, 1)
	a := []gt.BoundaryCase{base}
	for _, id := range []string{"", "a/unsafe", marker, strings.Repeat("a", 65), "other", "bad\nname"} {
		c := base
		c.Name = id
		if _, err := gt.CompareBoundaryCases(t.Context(), a, []gt.BoundaryCase{c}); err == nil {
			t.Error("accepted invalid or unmatched id")
		}
	}
	for _, suite := range [][]gt.BoundaryCase{nil, {base, base}, {{Name: "control", Want: base.Want}}, {{Name: "control", New: base.New}}} {
		if _, err := gt.CompareBoundaryCases(t.Context(), suite, suite); err == nil {
			t.Error("accepted invalid suite")
		}
	}
}

func TestSafeDiagnostics(t *testing.T) {
	c := deliveryCase("diagnostics", true, "{}", 1)
	c.New = func() gt.BoundaryRun {
		return func(context.Context) gt.BoundaryObservation {
			return gt.BoundaryObservation{
				Decision:     g.Decision{Code: marker},
				Err:          errors.New(marker + "-error"),
				Delivered:    marker + "-text",
				CanonicalRaw: marker + "-arguments",
			}
		}
	}
	suite := []gt.BoundaryCase{c}
	if os.Getenv("GUARDY_TEST_CHILD") == "diagnostics" {
		gt.CheckBoundaryCases(t, suite)
		return
	}
	command := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSafeDiagnostics$", "-test.v")
	command.Env = append(os.Environ(), "GUARDY_TEST_CHILD=diagnostics")

	out, childErr := command.CombinedOutput()
	diff, err := gt.CompareBoundaryCases(t.Context(), suite, suite)
	data, jsonErr := json.Marshal(diff)

	if childErr == nil || err == nil || jsonErr != nil {
		t.Fatal("failed to exercise diagnostics")
	}
	for _, v := range [][]byte{out, data} {
		if bytes.Contains(v, []byte(marker)) || !bytes.Contains(v, []byte("diagnostics")) ||
			!bytes.Contains(v, []byte("canonical_raw")) ||
			!bytes.Contains(v, []byte("error_class")) {
			t.Fatal("unsafe or incomplete diagnostics")
		}
	}
	t.Log(string(data))
}

func BenchmarkBoundaryComparison(b *testing.B) {
	left, right := policies()
	b.Run("single", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			for _, c := range left {
				_ = c.New()(b.Context())
			}
		}
	})
	b.Run("pair", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := gt.CompareBoundaryCases(b.Context(), left, right); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func ExampleCompareBoundaryCases() {
	left := []gt.BoundaryCase{deliveryCase("mask", true, "{}", 1)}
	right := []gt.BoundaryCase{deliveryCase("mask", false, "{}", 1)}

	changes, err := gt.CompareBoundaryCases(context.Background(), left, right)

	fmt.Println(err, changes[0].Name, changes[0].Changed)
	// Output: <nil> mask [delivered]
}

func TestComparisonIsolation(t *testing.T) {
	t.Parallel()
	suite := gt.StringBoundaryCases(func(_ context.Context, fixture gt.StringBoundaryFixture) gt.BoundaryObservation {
		if len(fixture.Chunks) > 0 {
			if strings.Join(fixture.Chunks, "") != fixture.Input {
				panic(marker)
			}
			fixture.Chunks[0] = "changed"
		}
		d := g.Decision{Action: g.ActionPass, Disposition: fixture.Disposition}
		var err error
		if d.Disposition != g.DispositionNone {
			d.Action = g.ActionBlock
			err = &g.PolicyFailure{Decision: d}
		}
		return gt.BoundaryObservation{
			Decision:     d,
			Err:          err,
			HandlerCalls: fixture.HandlerCalls,
			Delivered:    fixture.Delivered,
		}
	})
	for range 8 {
		t.Run("fresh", func(t *testing.T) {
			t.Parallel()

			changes, err := gt.CompareBoundaryCases(t.Context(), suite, suite)

			if err != nil || len(changes) != 0 {
				t.Fatal(changes, err)
			}
		})
	}
}

func TestComparisonErrorClass(t *testing.T) {
	t.Parallel()
	build := func(cause error, class gt.ErrorClass) gt.BoundaryCase {
		d := g.Decision{Disposition: g.DispositionSystemFault, Code: g.CodeValidatorFailed}
		return gt.BoundaryCase{
			Name: "stop",
			Want: gt.BoundaryExpectation{Disposition: d.Disposition, Code: d.Code, ErrorClass: class},
			New: func() gt.BoundaryRun {
				return func(context.Context) gt.BoundaryObservation {
					return gt.BoundaryObservation{Decision: d, Err: &g.PolicyFailure{Decision: d, Cause: cause}}
				}
			},
		}
	}
	a, b := build(context.Canceled, gt.Canceled), build(context.DeadlineExceeded, gt.Deadline)

	report, err := gt.CompareBoundaryCases(t.Context(), []gt.BoundaryCase{a}, []gt.BoundaryCase{b})

	if err != nil || len(report) != 1 || !slices.Equal(report[0].Changed, []string{"error_class"}) {
		t.Fatal(report, err)
	}
}

func TestRejectedHarness(t *testing.T) {
	t.Parallel()
	for _, factory := range []func() gt.BoundaryRun{
		func() gt.BoundaryRun { return nil },
		func() gt.BoundaryRun { panic(marker) },
		func() gt.BoundaryRun { return func(context.Context) gt.BoundaryObservation { panic(marker) } },
		func() gt.BoundaryRun {
			return func(context.Context) gt.BoundaryObservation {
				return gt.BoundaryObservation{Err: (*g.PolicyFailure)(nil)}
			}
		},
	} {
		suite := []gt.BoundaryCase{{Name: "case", New: factory, Want: gt.BoundaryExpectation{ErrorClass: gt.NoError}}}

		report, err := gt.CompareBoundaryCases(t.Context(), suite, suite)

		if err == nil || len(report) != 1 || len(report[0].Left) == 0 || len(report[0].Right) == 0 {
			t.Fatal("invalid harness passed")
		}
	}
}

func TestProtectedCodecFault(t *testing.T) {
	t.Parallel()
	build := func(class gt.ErrorClass, stop error) []gt.BoundaryCase {
		want := gt.BoundaryExpectation{
			Action:      g.ActionPass,
			Disposition: g.DispositionSystemFault,
			Code:        g.CodeValidatorFailed,
			ErrorClass:  class,
		}
		return []gt.BoundaryCase{{Name: "codec", Want: want, New: func() gt.BoundaryRun {
			var cause error = (*g.ValidatorPanicError)(nil)
			if stop != nil {
				cause = errors.Join(stop, cause)
			}
			p := g.MustCompileArgs(g.MustNewPipeline[string](), g.WithArgsCodec(
				func(string, *string) error { return nil },
				func(string) (string, error) { return "", cause },
			))
			return func(ctx context.Context) gt.BoundaryObservation {
				result, err := p.Validate(ctx, nil, "{}")
				return gt.BoundaryObservation{Decision: result.Decision, Err: err, CanonicalRaw: result.SanitizedRaw}
			}
		}}}
	}
	suites := [][]gt.BoundaryCase{
		build(gt.Fault, nil),
		build(gt.Deadline, context.DeadlineExceeded),
		build(gt.Canceled, context.Canceled),
	}
	for i, left := range suites {
		for j, right := range suites {
			changes, err := gt.CompareBoundaryCases(t.Context(), left, right)

			if err != nil || (i == j && len(changes) != 0) ||
				(i != j && (len(changes) != 1 || !slices.Equal(changes[0].Changed, []string{"error_class"}))) {
				t.Error("codec", i, j, changes)
			}
		}
	}
}
