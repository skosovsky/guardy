package guardy

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

func TestIndependentParallelCancellation(t *testing.T) {
	for _, final := range []bool{false, true} {
		for _, action := range []Action{ActionBlock, ActionRetry} {
			t.Run(fmt.Sprintf("final=%t/%s", final, action), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) { testParallelCancellation(t, final, action, "direct") })
			})
		}
		for _, projection := range []string{"fault", "policy"} {
			t.Run(fmt.Sprintf("final=%t/prior-cancel/%s", final, projection), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) { testParallelCancellation(t, final, ActionBlock, projection) })
			})
		}
	}
}

func testParallelCancellation(t *testing.T, final bool, action Action, projection string) {
	t.Helper()
	// Arrange.
	ready := make(chan struct{})
	cause := context.Canceled
	if action == ActionBlock && projection == "direct" {
		cause = context.DeadlineExceeded
	}
	slow := ValidatorFunc[string](func(ctx context.Context, s string) (string, *Report, error) {
		failure := fmt.Errorf("child: %w", cause)
		if projection != "direct" {
			child := MustNewPipeline(
				WithSequential(ValidatorFunc[string](func(context.Context, string) (string, *Report, error) {
					return "", nil, cause
				})),
			)
			_, failure = child.Run(ctx, nil, s)
			if projection == "policy" {
				var policy *PolicyFailure
				if !errors.As(failure, &policy) {
					t.Error("missing policy")
				}
				failure = policy
			}
		}
		close(ready)
		if action == ActionBlock {
			<-ctx.Done()
		} else {
			synctest.Wait()
			if ctx.Err() != nil {
				t.Error("correction canceled a sibling")
			}
		}
		return s, nil, failure
	})
	policy := ValidatorFunc[string](func(_ context.Context, s string) (string, *Report, error) {
		<-ready
		return s, &Report{Action: action, Retryable: action == ActionRetry}, nil
	})
	checks := MustNewPipeline(WithParallel(slow, policy))
	pipe := MustCompileJSONArgs(checks, nil)
	if final {
		pipe = MustCompileJSONArgs(MustNewPipeline[string](), nil, WithJSONArgsFinalGuard(checks))
	}
	calls := 0
	run := WrapGuardedJSONArgs(
		pipe,
		nil,
		func(context.Context, GuardedJSONArgs) (int, error) { calls++; return 1, nil },
	)

	// Act.
	_, result, err := run(t.Context(), faultInput)

	// Assert.
	checkFaultProjection(t, result.Decision, err, cause)
	if calls != 0 || result.Object != nil || result.SanitizedRaw != "" {
		t.Fatal("unexpected dispatch or arguments")
	}
}
func TestEvidenceAfterSiblingCancel(t *testing.T) {
	t.Parallel()
	// Arrange. Nested raw validation completes before the sibling denies.
	ready := make(chan struct{})
	classify := ValidatorFunc[string](func(_ context.Context, s string) (string, *Report, error) {
		return s, &Report{PayloadKind: PayloadTechnicalPayload}, nil
	})
	checker := JSONArgsValidatorFunc(func(ctx context.Context, _ map[string]any) *Report {
		close(ready)
		<-ctx.Done()
		return nil
	})
	child := MustCompileJSONArgs(MustNewPipeline(WithSequential(classify)), checker)
	slow := ValidatorFunc[string](func(ctx context.Context, s string) (string, *Report, error) {
		got, err := child.Validate(ctx, nil, s)
		if !got.Decision.IsSystemFault() || !errors.Is(err, context.Canceled) ||
			got.Decision.PayloadKind != PayloadTechnicalPayload {
			t.Error("setup")
		}
		return s, nil, err
	})
	deny := ValidatorFunc[string](func(_ context.Context, s string) (string, *Report, error) {
		<-ready
		return s, &Report{Action: ActionBlock}, nil
	})
	run := MustCompileJSONArgs(MustNewPipeline(WithParallel(deny, slow)), nil)
	// Act.
	x, err := run.Validate(t.Context(), nil, "{}")
	// Assert.
	var pf *PolicyFailure
	if !errors.As(err, &pf) || !x.Decision.IsTerminal() || x.Decision.PayloadKind != PayloadTechnicalPayload ||
		x.PayloadKind != PayloadTechnicalPayload ||
		pf.Decision != x.Decision {
		t.Errorf(
			"got=%s kind=%s decision=%s pf=%s",
			x.Decision.Disposition,
			x.PayloadKind,
			x.Decision.PayloadKind,
			pf.Decision.PayloadKind,
		)
	}
}

func TestDeadlineDuringParallelCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Arrange.
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		ready := make(chan struct{})
		failure := errors.New("detector")
		fault := ValidatorFunc[string](func(context.Context, string) (string, *Report, error) {
			<-ready
			return "", nil, failure
		})
		cleanup := ValidatorFunc[string](func(inner context.Context, s string) (string, *Report, error) {
			close(ready)
			<-inner.Done()
			<-ctx.Done()
			return s, nil, inner.Err()
		})
		p := MustCompileJSONArgs(MustNewPipeline(WithParallel(fault, cleanup)), nil)

		// Act.
		got, err := p.Validate(ctx, nil, faultInput)

		// Assert.
		checkFaultProjection(t, got.Decision, err, failure)
		if !errors.Is(err, context.DeadlineExceeded) || got.Object != nil || got.SanitizedRaw != "" {
			t.Fatal("missing deadline or data retained")
		}
	})
}
