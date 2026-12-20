package guardy

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const faultInput = `{"kind":"PRIVATE-MARKER","nested":{"kind":"PRIVATE-MARKER"}}`

type faultArgs struct {
	Kind   string `json:"kind"`
	Nested struct {
		Kind string `json:"kind"`
	} `json:"nested"`
}

func checkFaultProjection(t *testing.T, d Decision, err, cause error) {
	t.Helper()
	var failure *PolicyFailure
	if !d.IsSystemFault() || !errors.Is(err, ErrValidatorFailed) || !errors.Is(err, cause) ||
		!errors.As(err, &failure) ||
		failure.Decision != d {
		t.Fatalf("inconsistent fault: %+v %v", d, err)
	}
	if strings.Contains(err.Error()+failure.Error()+d.SafeMessage, "PRIVATE-MARKER") {
		t.Fatal("marker in public error")
	}
}

func TestArgumentFaultNil(t *testing.T) {
	t.Parallel()
	// Arrange.
	var typed *ArgsPipeline[faultArgs]
	var dynamic *JSONArgsPipeline
	// Act.
	a, ae := typed.Validate(t.Context(), nil, faultInput)
	b, be := dynamic.Validate(t.Context(), nil, faultInput)
	// Assert.
	if a.SanitizedRaw != "" || b.SanitizedRaw != "" || a.Value != (faultArgs{}) || b.Object != nil {
		t.Error("nil receiver returned data")
	}
	checkFaultProjection(t, a.Decision, ae, errArgsPipelineNil)
	checkFaultProjection(t, b.Decision, be, errJSONArgsPipelineNil)
}

func TestArgumentFaultStages(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"factory", "scope", "raw", "raw-report", "final", "final-report", "edit", "cancel"} {
		t.Run(stage, func(t *testing.T) {
			t.Parallel()
			testArgumentFaultStage(t, stage)
		})
	}
}

func testArgumentFaultStage(t *testing.T, stage string) {
	t.Helper()
	// Arrange.
	var cancel context.CancelFunc
	fresh := func() context.Context {
		ctx, stop := context.WithCancel(t.Context())
		cancel = stop
		t.Cleanup(stop)
		return ctx
	}
	hits := 0
	cause := errors.New("PRIVATE-MARKER")
	var factory ScopeFactory
	if stage == "factory" {
		factory = func(context.Context) (ExecutionScope, error) { return nil, cause }
	}
	raw, final := MustNewPipeline[string](), MustNewPipeline[string]()
	if stage == "scope" {
		raw = MustNewPipeline(
			WithPolicyValidators(MustTypedAttributeEquals[string](NewScopeKey[int]("required"), 1)),
		)
		cause = ErrScopeIncomplete
	}
	bad := MustNewPipeline(
		WithSequential(ValidatorFunc[string](func(_ context.Context, v string) (string, *Report, error) {
			switch stage {
			case "cancel":
				hits++
				cancel()
				return v, nil, nil
			case "edit":
				return v + " ", nil, nil
			case "raw-report", "final-report":
				return v, &Report{
					Action:      ActionPass,
					Disposition: DispositionSystemFault,
					Reason:      "PRIVATE-MARKER",
				}, nil
			default:
				return v, nil, cause
			}
		})),
	)
	switch stage {
	case "raw", "raw-report":
		raw = bad
	case "final", "final-report", "edit", "cancel":
		final = bad
	}
	switch stage {
	case "cancel":
		cause = context.Canceled
	case "edit", "raw-report", "final-report":
		cause = ErrValidatorFailed
	}
	checkFaultWrappers(fresh, t, raw, final, factory, cause)
	if stage == "cancel" && hits != 3 {
		t.Fatalf("final calls = %d", hits)
	}
}

func checkFaultWrappers(
	fresh func() context.Context,
	t *testing.T,
	raw, final *Pipeline[string],
	factory ScopeFactory,
	cause error,
) {
	t.Helper()
	typed := MustCompileArgs(raw, WithArgsConfigurationID[faultArgs]("config"), WithArgsFinalGuard[faultArgs](final))
	dynamic := MustCompileJSONArgs(
		raw,
		nil,
		WithJSONArgsConfigurationID("config"),
		WithJSONArgsMetadata(JSONArgsMetadata{ID: "schema"}),
		WithJSONArgsFinalGuard(final),
	)
	calls := 0
	plain := WrapArgs(typed, factory, func(context.Context, faultArgs) (int, error) { calls++; return 1, nil })
	wrapped := WrapGuardedArgs(
		typed,
		factory,
		func(context.Context, GuardedArgs[faultArgs]) (int, error) { calls++; return 1, nil },
	)
	object := WrapGuardedJSONArgs(
		dynamic,
		factory,
		func(context.Context, GuardedJSONArgs) (int, error) { calls++; return 1, nil },
	)
	// Act.
	x, a, ae := plain(fresh(), faultInput)
	y, b, be := wrapped(fresh(), faultInput)
	z, c, ce := object(fresh(), faultInput)
	// Assert.
	if calls != 0 || x != 0 || y != 0 || z != 0 {
		t.Fatal("fault dispatched")
	}
	if a.Value != (faultArgs{}) || b.Value != (faultArgs{}) || c.Object != nil ||
		a.SanitizedRaw+b.SanitizedRaw+c.SanitizedRaw != "" {
		t.Error("returned unapproved arguments")
	}
	if a.ConfigurationID != "config" || b.ConfigurationID != "config" || c.ConfigurationID != "config" ||
		c.SchemaID != "schema" {
		t.Error("lost identity")
	}
	checkFaultProjection(t, a.Decision, ae, cause)
	checkFaultProjection(t, b.Decision, be, cause)
	checkFaultProjection(t, c.Decision, ce, cause)
}

func TestArgumentFaultCallbacks(t *testing.T) {
	t.Parallel()
	// Arrange.
	raw := MustNewPipeline[string]()
	cause := errors.New("PRIVATE-MARKER")
	typed := MustCompileArgs(
		raw,
		WithArgsCodec(
			func(s string, v *faultArgs) error { return json.Unmarshal([]byte(s), v) },
			func(faultArgs) (string, error) { return faultInput, cause },
		),
	)
	dynamic := MustCompileJSONArgs(raw, JSONArgsValidatorFunc(func(context.Context, map[string]any) *Report {
		return &Report{Disposition: DispositionSystemFault, Reason: "PRIVATE-MARKER"}
	}))
	calls := 0
	plain := WrapArgs(typed, nil, func(context.Context, faultArgs) (int, error) { calls++; return 1, nil })
	object := WrapGuardedJSONArgs(
		dynamic,
		nil,
		func(context.Context, GuardedJSONArgs) (int, error) { calls++; return 1, nil },
	)
	// Act.
	_, a, ae := plain(t.Context(), faultInput)
	_, b, be := object(t.Context(), faultInput)
	// Assert.
	if calls != 0 || a.Value != (faultArgs{}) || b.Object != nil || a.SanitizedRaw+b.SanitizedRaw != "" {
		t.Error("unapproved callback data")
	}
	checkFaultProjection(t, a.Decision, ae, cause)
	checkFaultProjection(t, b.Decision, be, ErrValidatorFailed)
}

func TestArgumentHandlerFailure(t *testing.T) {
	t.Parallel()
	// Arrange.
	calls := 0
	cause := errors.New("handler failed")
	p := MustCompileArgs[faultArgs](MustNewPipeline[string]())
	run := WrapArgs(p, nil, func(_ context.Context, v faultArgs) (int, error) {
		calls++
		if v.Nested.Kind != "PRIVATE-MARKER" {
			t.Fatal("missing approved value")
		}
		return 1, cause
	})
	// Act.
	_, boundary, err := run(t.Context(), faultInput)
	// Assert.
	if !errors.Is(err, cause) || boundary.Decision.Disposition != DispositionNone || calls != 1 {
		t.Fatal(err, boundary.Decision, calls)
	}
}

type rejectedArgs faultArgs

func (v *rejectedArgs) ValidatePostBind(context.Context) error {
	return errors.New("expected a registered kind")
}

func TestArgumentCorrectionAndDenial(t *testing.T) {
	t.Parallel()
	// Arrange.
	raw := MustNewPipeline[string]()
	calls := 0
	retry := WrapArgs(
		MustCompileArgs[rejectedArgs](raw),
		nil,
		func(context.Context, rejectedArgs) (int, error) { calls++; return 1, nil },
	)
	deny := JSONArgsValidatorFunc(func(context.Context, map[string]any) *Report { return &Report{Action: ActionBlock} })
	block := WrapGuardedJSONArgs(
		MustCompileJSONArgs(raw, deny),
		nil,
		func(context.Context, GuardedJSONArgs) (int, error) { calls++; return 1, nil },
	)
	// Act.
	_, a, ae := retry(t.Context(), faultInput)
	_, b, be := block(t.Context(), faultInput)
	// Assert.
	if !a.Decision.IsRetryable() || !errors.Is(ae, ErrRetryRequested) || a.Decision.Code != CodePostBindViolation ||
		!b.Decision.IsTerminal() || !errors.Is(be, ErrBlocked) || calls != 0 {
		t.Fatal(a.Decision, b.Decision, calls)
	}
	if a.Value != (rejectedArgs{}) || b.Object != nil || a.SanitizedRaw+b.SanitizedRaw != "" {
		t.Fatal("returned unapproved arguments")
	}
}

func TestArgumentFaultSchemaCancellation(t *testing.T) {
	t.Parallel()
	// Arrange.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	checker := JSONArgsValidatorFunc(func(context.Context, map[string]any) *Report {
		cancel()
		return &Report{Action: ActionRetry}
	})
	pipeline := MustCompileJSONArgs(MustNewPipeline[string](), checker)
	run := WrapGuardedJSONArgs(
		pipeline,
		nil,
		func(context.Context, GuardedJSONArgs) (int, error) { calls++; return 1, nil },
	)
	// Act.
	_, result, err := run(ctx, faultInput)
	// Assert.
	checkFaultProjection(t, result.Decision, err, context.Canceled)
	if calls != 0 || result.Object != nil || result.SanitizedRaw != "" {
		t.Fatal("canceled callback released arguments")
	}
}

func TestArgumentRawClassification(t *testing.T) {
	t.Parallel()
	for _, disposition := range []FailureDisposition{DispositionTerminalDeny, DispositionRetryableCorrection, DispositionSystemFault} {
		t.Run(disposition.String(), func(t *testing.T) {
			t.Parallel()
			// Arrange.
			classify := ValidatorFunc[string](func(_ context.Context, v string) (string, *Report, error) {
				return v, &Report{PayloadKind: PayloadTechnicalPayload}, nil
			})
			stop := ValidatorFunc[string](func(_ context.Context, v string) (string, *Report, error) {
				if disposition == DispositionRetryableCorrection {
					return v, &Report{Action: ActionRetry, Disposition: disposition}, nil
				}
				return v, &Report{Disposition: disposition}, nil
			})
			raw := MustNewPipeline(WithSequential(classify, stop))
			typed := MustCompileArgs[faultArgs](raw)
			dynamic := MustCompileJSONArgs(raw, nil)
			// Act.
			a, ae := typed.Validate(t.Context(), nil, faultInput)
			b, be := dynamic.Validate(t.Context(), nil, faultInput)
			// Assert.
			for _, r := range []struct {
				d   Decision
				err error
			}{{a.Decision, ae}, {b.Decision, be}} {
				var pf *PolicyFailure
				if !errors.As(r.err, &pf) || r.d.Disposition != disposition ||
					r.d.PayloadKind != PayloadTechnicalPayload ||
					r.d != pf.Decision {
					t.Error("classification mismatch", r.d, pf)
				}
			}
		})
	}
}

func TestArgumentAttestedFailure(t *testing.T) {
	t.Parallel()
	// Arrange.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cause := errors.New("PRIVATE-MARKER")
	attested := WithCompletedObservations(cause, &Report{PayloadKind: PayloadTechnicalPayload})
	factory := func(context.Context) (ExecutionScope, error) { cancel(); return nil, attested }
	raw := MustNewPipeline[string]()
	typed := MustCompileArgs(
		raw,
		WithArgsCodec(
			func(s string, v *faultArgs) error { return json.Unmarshal([]byte(s), v) },
			func(faultArgs) (string, error) { return "", attested },
		),
	)
	dynamic := WrapGuardedJSONArgs(
		MustCompileJSONArgs(raw, nil),
		factory,
		func(context.Context, GuardedJSONArgs) (int, error) { t.Fatal("dispatch"); return 0, nil },
	)
	// Act.
	a, ae := typed.Validate(t.Context(), nil, faultInput)
	_, b, be := dynamic(ctx, faultInput)
	// Assert.
	checkFaultProjection(t, a.Decision, ae, cause)
	checkFaultProjection(t, b.Decision, be, cause)
	if !errors.Is(be, context.Canceled) {
		t.Error("lost cancellation")
	}
	if a.PayloadKind != PayloadTechnicalPayload || b.PayloadKind != PayloadTechnicalPayload ||
		a.Decision.PayloadKind != a.PayloadKind ||
		b.Decision.PayloadKind != b.PayloadKind {
		t.Error("lost attested classification", a.PayloadKind, b.PayloadKind)
	}
}

type faultBindProbe struct {
	faultArgs

	after func() error
}

func (p *faultBindProbe) ValidatePostBind(context.Context) error {
	return p.after()
}

func TestArgumentBindEvidence(t *testing.T) {
	t.Parallel()
	for _, stage := range []string{"decode", "bind", "encode"} {
		for _, mode := range []string{"cancel", "error", "typed-nil", "nested-nil"} {
			t.Run(stage+"/"+mode, func(t *testing.T) {
				t.Parallel()
				testArgumentBindEvidence(t, stage, mode)
			})
		}
	}
}

func testArgumentBindEvidence(t *testing.T, stage, mode string) {
	t.Helper()
	// Arrange.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cause, callbackErr := bindEvidenceCause(ctx, mode)
	var trace string
	step := func(name string) error {
		trace += name
		if name != stage {
			return nil
		}
		if mode == "cancel" {
			cancel()
		}
		return WithCompletedObservations(callbackErr, &Report{PayloadKind: PayloadInternalControlSignal})
	}
	codec := WithArgsCodec(func(input string, v **faultBindProbe) error {
		value := &faultBindProbe{after: func() error { return step("bind") }}
		if err := json.Unmarshal([]byte(input), &value.faultArgs); err != nil {
			return err
		}
		*v = value
		return step("decode")
	}, func(*faultBindProbe) (string, error) { return faultInput, step("encode") })
	pipeline := MustCompileArgs(MustNewPipeline[string](), codec)
	calls := 0
	handler := WrapGuardedArgs(
		pipeline,
		nil,
		func(context.Context, GuardedArgs[*faultBindProbe]) (int, error) { calls++; return 1, nil },
	)
	// Act.
	out, result, err := handler(ctx, faultInput)
	// Assert.
	want := map[string]string{"decode": "decode", "bind": "decodebind", "encode": "decodebindencode"}
	if trace != want[stage] || out != 0 || calls != 0 || result.Value != nil || result.SanitizedRaw != "" {
		t.Fatalf("stage %s returned data or dispatched", trace)
	}
	var failure *PolicyFailure
	if !errors.As(err, &failure) || result.Decision != failure.Decision ||
		strings.Contains(err.Error()+failure.Error()+result.Decision.SafeMessage, "PRIVATE-MARKER") {
		t.Fatal("public error mismatch")
	}
	if mode == "cancel" || mode == "typed-nil" || mode == "nested-nil" || stage == "encode" {
		checkFaultProjection(t, result.Decision, err, cause)
		if mode == "cancel" && !errors.Is(err, context.Canceled) {
			t.Fatal("lost cancellation")
		}
	} else if !errors.Is(err, ErrRetryRequested) || !result.Decision.IsRetryable() {
		t.Fatal("expected correction")
	}
	if result.PayloadKind != PayloadInternalControlSignal ||
		result.Decision.PayloadKind != result.PayloadKind {
		t.Error("lost completed classification")
	}
}

func bindEvidenceCause(ctx context.Context, mode string) (error, error) {
	if mode != "typed-nil" && mode != "nested-nil" {
		cause := errors.New("PRIVATE-MARKER")
		return cause, cause
	}
	var cause error = (*ValidatorPanicError)(nil)
	if mode == "typed-nil" {
		return cause, cause
	}
	raw := MustNewPipeline(WithSequential(ValidatorFunc[string](func(context.Context, string) (string, *Report, error) {
		return "", nil, cause
	})))
	_, failure := raw.Run(ctx, NewScope(), faultInput)
	return cause, failure
}
