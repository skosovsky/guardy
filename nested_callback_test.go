package guardy

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func nestedCallbackFailure(t *testing.T, mode string) (error, error) {
	t.Helper()
	cause := errors.New("PRIVATE-MARKER")
	v := ValidatorFunc[string](func(context.Context, string) (string, *Report, error) {
		switch mode {
		case "panic", "extracted":
			panic(cause)
		case "report":
			return "", &Report{Disposition: DispositionSystemFault, PayloadKind: PayloadTechnicalPayload}, nil
		default:
			return "", nil, cause
		}
	})
	p := MustNewPipeline(WithSequential(v))
	_, inner := MustCompileArgs[faultArgs](p).Validate(t.Context(), NewScope(), faultInput)
	if inner == nil {
		t.Fatal("missing nested fault")
	}
	switch mode {
	case "extracted":
		var recovered *ValidatorPanicError
		if !errors.As(inner, &recovered) {
			t.Fatal("missing panic cause")
		}
		inner = recovered
	case "report":
		cause = inner
	case "policy", "joined":
		var failure *PolicyFailure
		if !errors.As(inner, &failure) || !failure.Decision.IsSystemFault() {
			t.Fatal("missing nested policy")
		}
		inner = failure
		if mode == "joined" {
			inner = errors.Join(
				&PolicyFailure{
					Decision: Decision{
						Action:      ActionRetry,
						Disposition: DispositionRetryableCorrection,
						PayloadKind: PayloadTechnicalPayload,
					},
				},
				inner,
			)
		}
	}
	return cause, fmt.Errorf("nested: %w", inner)
}

func TestNestedArgumentFault(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"decode", "bind", "encode"} {
		for _, mode := range []string{"fault", "panic", "extracted", "report", "policy", "joined"} {
			t.Run(stage+"/"+mode, func(t *testing.T) {
				t.Parallel()
				// Arrange.
				cause, nested := nestedCallbackFailure(t, mode)
				step := func(at string) error {
					if at == stage {
						return nested
					}
					return nil
				}
				codec := WithArgsCodec(func(_ string, dst **faultBindProbe) error {
					*dst = &faultBindProbe{after: func() error { return step("bind") }}
					return step("decode")
				}, func(*faultBindProbe) (string, error) { return faultInput, step("encode") })
				pipe := MustCompileArgs(MustNewPipeline[string](), codec)
				calls := 0
				run := WrapGuardedArgs(
					pipe,
					nil,
					func(context.Context, GuardedArgs[*faultBindProbe]) (int, error) { calls++; return 1, nil },
				)

				// Act.
				_, result, err := run(t.Context(), faultInput)

				// Assert.
				checkFaultProjection(t, result.Decision, err, cause)
				if calls != 0 || result.Value != nil || result.SanitizedRaw != "" || !errors.Is(err, nested) {
					t.Fatal("invalid callback result or missing cause")
				}
				if (mode == "report" || mode == "joined") &&
					(result.PayloadKind != PayloadTechnicalPayload || result.Decision.PayloadKind != result.PayloadKind) {
					t.Fatal("lost nested payload kind")
				}
			})
		}
	}
}

func TestNestedArgumentDecision(t *testing.T) {
	t.Parallel()
	for _, action := range []Action{ActionBlock, ActionRetry} {
		t.Run(action.String(), func(t *testing.T) {
			t.Parallel()
			// Arrange.
			rule := ValidatorFunc[string](func(_ context.Context, s string) (string, *Report, error) {
				return s, &Report{
					Action:      action,
					Retryable:   action == ActionRetry,
					PayloadKind: PayloadTechnicalPayload,
				}, nil
			})
			inner := MustCompileJSONArgs(MustNewPipeline(WithSequential(rule)), nil)
			denied, cause := inner.Validate(t.Context(), nil, faultInput)
			if cause == nil || denied.Decision.Action != action {
				t.Fatal("missing nested decision")
			}
			codec := WithArgsCodec(
				func(string, *string) error { return cause },
				func(s string) (string, error) { return s, nil },
			)
			p := MustCompileArgs(MustNewPipeline[string](), codec)

			// Act.
			got, err := p.Validate(t.Context(), nil, faultInput)

			// Assert.
			var failure *PolicyFailure
			if !errors.Is(err, cause) || !errors.As(err, &failure) || got.Decision != failure.Decision ||
				got.Decision.Disposition != denied.Decision.Disposition ||
				got.PayloadKind != PayloadTechnicalPayload ||
				got.SanitizedRaw != "" ||
				got.Value != "" {
				t.Fatal("nested decision changed")
			}
		})
	}
}

func TestParallelArgumentCauses(t *testing.T) {
	t.Parallel()
	for _, final := range []bool{true, false} {
		t.Run(fmt.Sprintf("final=%t", final), func(t *testing.T) {
			t.Parallel()
			// Arrange. One completed nested check returns after its sibling cancels the phase.
			_, nested := nestedCallbackFailure(t, "report")
			first := errors.New("first")
			ready := make(chan struct{})
			early := ValidatorFunc[string](func(_ context.Context, s string) (string, *Report, error) {
				<-ready
				return s, nil, first
			})
			late := ValidatorFunc[string](func(ctx context.Context, s string) (string, *Report, error) {
				close(ready)
				<-ctx.Done()
				return s, nil, nested
			})
			checks := MustNewPipeline(WithParallel(early, late))
			pipe := MustCompileJSONArgs(checks, nil)
			if final {
				pipe = MustCompileJSONArgs(MustNewPipeline[string](), nil, WithJSONArgsFinalGuard(checks))
			}

			// Act.
			got, err := pipe.Validate(t.Context(), nil, faultInput)

			// Assert.
			checkFaultProjection(t, got.Decision, err, first)
			if !errors.Is(err, nested) || got.PayloadKind != PayloadTechnicalPayload ||
				got.Decision.PayloadKind != got.PayloadKind ||
				got.Object != nil ||
				got.SanitizedRaw != "" {
				t.Fatal("parallel failure lost evidence or retained data")
			}
		})
	}
}
