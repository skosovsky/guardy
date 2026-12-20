package guardytest

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/internal/errtree"
)

// BoundaryObservation records the actual handler and sink results. Keep it private.
type BoundaryObservation struct {
	Decision     guardy.Decision
	Err          error
	HandlerCalls int
	Delivered    string
	CanonicalRaw string
}

// BoundaryRun invokes one freshly constructed test harness.
type BoundaryRun func(context.Context) BoundaryObservation

// ErrorClass classifies a canonical policy error independently of its text.
type ErrorClass string

const (
	NoError    ErrorClass = "none"
	Denied     ErrorClass = "denied"
	Correction ErrorClass = "correction"
	Fault      ErrorClass = "fault"
	Canceled   ErrorClass = "canceled"
	Deadline   ErrorClass = "deadline"
)

// BoundaryExpectation pins every field. Empty strings are exact expectations.
type BoundaryExpectation struct {
	Action       guardy.Action
	Disposition  guardy.FailureDisposition
	Code         string
	ErrorClass   ErrorClass
	HandlerCalls int
	CanonicalRaw string
	Delivered    string
}

// BoundaryCase uses a public, non-sensitive Name. New must allocate its own
// adapter state, action substitutes, counters and sink each time it is called.
type BoundaryCase struct {
	Name string
	New  func() BoundaryRun
	Want BoundaryExpectation
}

// BoundaryDifference contains only a public ID and field names. Changed compares
// the runs. Left and Right list deviations from each side's own expectation.
type BoundaryDifference struct {
	Name    string   `json:"name"`
	Changed []string `json:"changed,omitempty"`
	Left    []string `json:"left,omitempty"`
	Right   []string `json:"right,omitempty"`
}

var (
	publicName  = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	errSuite    = errors.New("invalid boundary suite")
	errMismatch = errors.New("boundary expectation mismatch")
)

// CompareBoundaryCases runs matching cases in name order. Both suites must
// be nonempty and have identical unique IDs. Expected changes are reported
// without error. Any failed expectation returns a report and a non-nil error.
func CompareBoundaryCases(ctx context.Context, left, right []BoundaryCase) ([]BoundaryDifference, error) {
	a, b := ordered(left), ordered(right)
	if ctx == nil || len(a) == 0 || len(a) != len(b) {
		return nil, errSuite
	}
	for i := range a {
		if a[i].Name != b[i].Name {
			return nil, errSuite
		}
	}
	var report []BoundaryDifference
	var result error
	for i, c := range a {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		first := observe(ctx, c)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		second := observe(ctx, b[i])
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		diff := BoundaryDifference{
			Name:    c.Name,
			Changed: fields(first, second),
			Left:    fields(first, c.Want),
			Right:   fields(second, b[i].Want),
		}
		if len(diff.Left)+len(diff.Right) > 0 {
			result = errMismatch
		}
		if len(diff.Changed) > 0 || len(diff.Left)+len(diff.Right) > 0 {
			report = append(report, diff)
		}
	}
	return report, result
}

// CheckBoundaryCases checks a single suite using the same oracle as CompareBoundaryCases.
func CheckBoundaryCases(t *testing.T, cases []BoundaryCase) {
	t.Helper()
	orderedCases := ordered(cases)
	if len(orderedCases) == 0 {
		t.Fatal(errSuite)
	}
	for _, c := range orderedCases {
		t.Run(c.Name, func(t *testing.T) {
			got := observe(t.Context(), c)
			if changed := fields(got, c.Want); len(changed) > 0 {
				t.Errorf("%s %s", c.Name, strings.Join(changed, ","))
			}
		})
	}
}

func ordered(cases []BoundaryCase) []BoundaryCase {
	out := slices.Clone(cases)
	slices.SortFunc(out, func(a, b BoundaryCase) int { return strings.Compare(a.Name, b.Name) })
	for i, c := range out {
		if !publicName.MatchString(c.Name) || c.New == nil || !validExpectation(c.Want) ||
			(i > 0 && c.Name == out[i-1].Name) {
			return nil
		}
	}
	return out
}

func validExpectation(w BoundaryExpectation) bool {
	if w.HandlerCalls < 0 || w.Action < guardy.ActionPass || w.Action > guardy.ActionRetry {
		return false
	}
	switch w.Disposition {
	case guardy.DispositionNone:
		return w.ErrorClass == NoError && (w.Action == guardy.ActionPass || w.Action == guardy.ActionRedact)
	case guardy.DispositionTerminalDeny:
		return w.ErrorClass == Denied
	case guardy.DispositionRetryableCorrection:
		return w.Action == guardy.ActionRetry && w.ErrorClass == Correction
	case guardy.DispositionSystemFault:
		return w.ErrorClass == Fault || w.ErrorClass == Canceled || w.ErrorClass == Deadline
	default:
		return false
	}
}

// A panic or nil invocation cannot satisfy an oracle. Never format the panic.
//
//nolint:nonamedreturns // Recovery must replace the returned observation.
func observe(ctx context.Context, c BoundaryCase) (got BoundaryExpectation) {
	defer func() {
		if recover() != nil {
			got.ErrorClass = "panic"
		}
	}()
	run := c.New()
	if run == nil {
		got.ErrorClass = "missing-run"
		return got
	}
	actual := run(ctx)
	return BoundaryExpectation{
		Action:       actual.Decision.Action,
		Disposition:  actual.Decision.Disposition,
		Code:         actual.Decision.Code,
		ErrorClass:   classify(actual),
		HandlerCalls: actual.HandlerCalls,
		CanonicalRaw: actual.CanonicalRaw,
		Delivered:    actual.Delivered,
	}
}

func classify(o BoundaryObservation) ErrorClass {
	if o.Err == nil {
		return NoError
	}
	invalid, err := errtree.Protect(o.Err)
	pf, ok := errors.AsType[*guardy.PolicyFailure](err)
	if !ok || pf == nil {
		return "unclassified"
	}
	d := pf.Decision
	// A canonical system fault may already wrap a protected callback cause.
	// Inspect the safe tree for deadline and cancellation in that case.
	if invalid && !d.IsSystemFault() {
		return "invalid"
	}
	if d.Action != o.Decision.Action || d.Code != o.Decision.Code || d.Disposition != o.Decision.Disposition {
		return "inconsistent"
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return Deadline
	case errors.Is(err, context.Canceled):
		return Canceled
	case d.IsSystemFault():
		return Fault
	case d.IsTerminal():
		return Denied
	case d.IsRetryable():
		return Correction
	default:
		return "unclassified"
	}
}

func fields(a, b BoundaryExpectation) []string {
	var out []string
	if a.Action != b.Action {
		out = append(out, "action")
	}
	if a.Disposition != b.Disposition {
		out = append(out, "disposition")
	}
	if a.Code != b.Code {
		out = append(out, "code")
	}
	if a.ErrorClass != b.ErrorClass {
		out = append(out, "error_class")
	}
	if a.HandlerCalls != b.HandlerCalls {
		out = append(out, "handler_calls")
	}
	if a.CanonicalRaw != b.CanonicalRaw {
		out = append(out, "canonical_raw")
	}
	if a.Delivered != b.Delivered {
		out = append(out, "delivered")
	}
	return out
}
