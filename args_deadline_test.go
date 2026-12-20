package guardy

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestRetryCauseFromCaller(t *testing.T) {
	t.Parallel()
	cause := errors.New("domain")
	retry := &RetryError{
		Failure: PolicyFailure{
			Decision: Decision{Action: ActionRetry, Disposition: DispositionRetryableCorrection},
			Cause:    cause,
		},
	}

	original, category := errors.Is(retry, cause), errors.Is(retry, ErrRetryRequested)

	if !original || !category {
		t.Fatalf("original=%v category=%v", original, category)
	}
}

// The empty raw pipeline takes one context snapshot at completion. Cancel
// immediately after that snapshot, before the decoder can return a correction.
type cancelAfterSnapshot struct {
	context.Context

	cancel context.CancelFunc
}

func (c cancelAfterSnapshot) Err() error {
	err := c.Context.Err()
	c.cancel()
	return err
}

func TestDynamicDecodeCancellation(t *testing.T) {
	t.Parallel()
	p := MustCompileJSONArgs(MustNewPipeline[string](), nil)
	for _, raw := range []string{`{"value":?}`, "[]"} {
		ctx, cancel := context.WithCancel(t.Context())

		args, err := p.Validate(cancelAfterSnapshot{ctx, cancel}, nil, raw)
		cancel()

		_, syntax := errors.AsType[*json.SyntaxError](err)
		if !errors.Is(err, context.Canceled) || !args.Decision.IsSystemFault() || args.Object != nil ||
			args.SanitizedRaw != "" ||
			syntax != (raw != "[]") {
			t.Fatal(args.Decision.Disposition, err)
		}
	}
}

func TestScopeCheckDeadline(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"precheck", "raw", "final"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				checkScopeDeadline(t, stage)
			})
		})
	}
}

func checkScopeDeadline(t *testing.T, stage string) {
	t.Helper()
	policy := MustNewPipeline(
		WithPolicyValidators(MustTypedAttributeEquals[string](NewScopeKey[int]("required"), 1)),
	)
	empty := MustNewPipeline[string]()
	raw, final := policy, empty
	if stage == "final" {
		raw, final = empty, policy
	}
	for _, dynamic := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		reads := 0
		scope := ScopeFunc(func(string) (any, bool) {
			reads++
			if stage != "precheck" && reads == 1 {
				return 1, true
			}
			<-ctx.Done()
			return nil, false
		})

		var err error
		if dynamic {
			_, err = MustCompileJSONArgs(raw, nil, WithJSONArgsFinalGuard(final)).Validate(ctx, scope, "{}")
		} else {
			_, err = MustCompileArgs[struct{}](
				raw,
				WithArgsFinalGuard[struct{}](final),
			).Validate(ctx, scope, "{}")
		}
		cancel()

		if !errors.Is(err, ErrScopeIncomplete) || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("dynamic=%v err=%v", dynamic, err)
		}
	}
}
