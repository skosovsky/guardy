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
		case "panic":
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
	case "report":
		cause = inner
	case "policy", "joined":
		var failure *PolicyFailure
		if !errors.As(inner, &failure) || !failure.Decision.IsSystemFault() {
			t.Fatal("missing nested policy")
		}
		inner = failure
		if mode == "joined" {
			inner = errors.Join(&PolicyFailure{Decision: Decision{Disposition: DispositionRetryableCorrection}}, inner)
		}
	}
	return cause, fmt.Errorf("nested: %w", inner)
}

func TestNestedArgumentFault(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"decode", "bind", "encode"} {
		for _, mode := range []string{"fault", "panic", "report", "policy", "joined"} {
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
				if mode == "report" &&
					(result.PayloadKind != PayloadTechnicalPayload || result.Decision.PayloadKind != result.PayloadKind) {
					t.Fatal("lost nested payload kind")
				}
			})
		}
	}
}
