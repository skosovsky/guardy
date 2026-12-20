package guardy

import (
	"context"
	"errors"
	"testing"
)

func TestCompletedBindDecisions(t *testing.T) {
	t.Parallel()
	for _, report := range []Report{
		{Action: ActionBlock},
		{Disposition: DispositionSystemFault},
		{Action: ActionRetry, Disposition: DispositionRetryableCorrection},
	} {
		report.PayloadKind = PayloadTechnicalPayload
		rule := ValidatorFunc[string](
			func(_ context.Context, s string) (string, *Report, error) { return s, &report, nil },
		)
		run, err := MustNewPipeline(WithSequential(rule)).Run(t.Context(), nil, faultInput)
		if err != nil {
			t.Fatal(err)
		}
		for _, post := range []bool{false, true} {
			checkCompletedBindDecision(t, run.Decision(), post)
		}
	}
}

func checkCompletedBindDecision(t *testing.T, rep *Report, post bool) {
	t.Helper()
	cause := errors.New("PRIVATE-MARKER")
	attested := WithCompletedObservations(cause, rep)
	codec := WithArgsCodec(func(_ string, v *faultBindProbe) error {
		if !post {
			return attested
		}
		v.after = func() error { return attested }
		return nil
	}, func(faultBindProbe) (string, error) { return "{}", nil })
	pipeline := MustCompileArgs(MustNewPipeline[string](), codec)
	calls := 0
	run := WrapArgs(pipeline, nil, func(context.Context, faultBindProbe) (int, error) { calls++; return 1, nil })

	_, got, err := run(t.Context(), faultInput)

	failure, ok := errors.AsType[*PolicyFailure](err)
	if !ok || failure.Decision != got.Decision || got.Decision.Disposition != rep.Disposition ||
		got.PayloadKind != rep.PayloadKind ||
		!errors.Is(err, cause) ||
		calls != 0 ||
		got.Value.after != nil ||
		got.SanitizedRaw != "" {
		t.Errorf("post=%v expected=%v got=%v", post, rep.Disposition, got.Decision.Disposition)
	}
}

func TestTypedNilScopeDiagnostics(t *testing.T) {
	t.Parallel()
	var missing *ScopeIncompleteError
	p := MustCompileArgs[struct{}](MustNewPipeline[string]())
	run := WrapArgs(
		p,
		func(context.Context) (ExecutionScope, error) { return nil, missing },
		func(context.Context, struct{}) (int, error) { t.Fatal("unexpected call"); return 0, nil },
	)

	_, args, err := run(t.Context(), "{}")

	if !args.Decision.IsSystemFault() || !errors.Is(err, missing) || MissingScopeKeys(err) != nil ||
		MissingScopeRequirements(err) != nil {
		t.Fatal("invalid missing scope projection")
	}
}

func TestArgumentWrapperCauses(t *testing.T) {
	t.Parallel()
	deny := Decision{Action: ActionBlock, Disposition: DispositionTerminalDeny}
	fault := Decision{Disposition: DispositionSystemFault}
	for _, e := range []error{
		&BlockError{Failure: PolicyFailure{Decision: deny, Cause: context.DeadlineExceeded}},
		&ValidatorFaultError{Failure: PolicyFailure{Decision: fault}, Cause: context.DeadlineExceeded},
		&ValidatorFaultError{Failure: PolicyFailure{Decision: fault, Cause: context.DeadlineExceeded}},
		&ValidatorFaultError{Failure: PolicyFailure{Decision: fault, Cause: errors.New("other")}, Cause: context.DeadlineExceeded},
	} {
		p := MustCompileArgs(
			MustNewPipeline[string](),
			WithArgsCodec(func(string, *string) error { return e }, func(s string) (string, error) { return s, nil }),
		)

		args, err := p.Validate(t.Context(), nil, "{}")

		f, ok := errors.AsType[*PolicyFailure](e)
		if !ok || !errors.Is(f, context.DeadlineExceeded) || !errors.Is(err, context.DeadlineExceeded) ||
			!args.Decision.IsSystemFault() ||
			!errors.Is(err, e) {
			t.Errorf("lost cause for %T", e)
		}
	}
}
