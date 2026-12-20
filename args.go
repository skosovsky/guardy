package guardy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/skosovsky/guardy/internal/jsondoc"
)

var errArgsPipelineNil = errors.New("guardy: args pipeline requires non-nil raw pipeline")

// ShapeProvider exposes optional schema or shape metadata without tying guardy
// to a concrete generator.
type ShapeProvider[T any] interface {
	Shape() any
}

// ShapeProviderFunc adapts a function to [ShapeProvider].
type ShapeProviderFunc[T any] func() any

// Shape implements [ShapeProvider].
func (f ShapeProviderFunc[T]) Shape() any {
	if f == nil {
		return nil
	}
	return f()
}

// GuardedArgs is the canonical typed argument boundary returned by guardy.
type GuardedArgs[T any] struct {
	Value           T
	Raw             string
	SanitizedRaw    string
	Reports         []Report
	Decision        Decision
	PayloadKind     PayloadKind
	ConfigurationID string
}

// ArgsPipeline validates raw arguments and decodes them into T as one guardy-owned contract.
type ArgsPipeline[T any] struct {
	raw        *Pipeline[string]
	shape      ShapeProvider[T]
	final      *Pipeline[string]
	decode     func(string, *T) error
	encode     func(T) (string, error)
	finalCount int
	identity   string
}

// WithArgsConfigurationID attaches caller-owned policy/configuration identity.
func WithArgsConfigurationID[T any](identity string) ArgsOption[T] {
	return func(p *ArgsPipeline[T]) { p.identity = identity }
}

// WithArgsFinalGuard checks canonical bytes after decode and all post-bind hooks.
// Providing this option requires a non-nil pipeline; omitting it permits no final checks.
// Changing canonical bytes during validation is a system fault at runtime.
// Install at most once, including through composed options. Combine multiple
// read-only checks in one [WithSequential] pipeline. A single nil is invalid.
func WithArgsFinalGuard[T any](final *Pipeline[string]) ArgsOption[T] {
	return func(p *ArgsPipeline[T]) {
		p.finalCount++
		if p.finalCount == 1 {
			p.final = final
		}
	}
}

// WithArgsCodec installs caller-owned bind/encode functions. Both are required.
// A custom JSON decoder must reject invalid UTF-8 before decoding.
// Encode must faithfully represent the bound value; custom codecs own this invariant.
func WithArgsCodec[T any](decode func(string, *T) error, encode func(T) (string, error)) ArgsOption[T] {
	return func(p *ArgsPipeline[T]) { p.decode, p.encode = decode, encode }
}

// ArgsOption configures [ArgsPipeline].
type ArgsOption[T any] func(*ArgsPipeline[T])

// WithArgsShapeProvider attaches optional shape metadata to an args pipeline.
func WithArgsShapeProvider[T any](provider ShapeProvider[T]) ArgsOption[T] {
	return func(p *ArgsPipeline[T]) {
		p.shape = provider
	}
}

// CompileArgs builds a typed arguments pipeline from a raw string guard.
func CompileArgs[T any](raw *Pipeline[string], opts ...ArgsOption[T]) (*ArgsPipeline[T], error) {
	if raw == nil {
		return nil, configurationError("args", "raw", "required")
	}
	p := &ArgsPipeline[T]{
		raw:        raw,
		shape:      nil,
		final:      nil,
		decode:     decodeDefaultArgs[T],
		encode:     encodeDefaultArgs[T],
		finalCount: 0,
		identity:   raw.name,
	}
	for i, opt := range opts {
		if opt == nil {
			return nil, configurationError("args", fmt.Sprintf("options[%d]", i), "required")
		}
		opt(p)
		if p.finalCount > 1 {
			return nil, configurationError("args", "final", "duplicate")
		}
	}
	if p.decode == nil || p.encode == nil {
		return nil, configurationError("args", "codec", "incomplete")
	}
	if p.finalCount == 1 && p.final == nil {
		return nil, configurationError("args", "final", "required")
	}
	return p, nil
}

// MustCompileArgs is like [CompileArgs] but panics on invalid configuration.
func MustCompileArgs[T any](raw *Pipeline[string], opts ...ArgsOption[T]) *ArgsPipeline[T] {
	p, err := CompileArgs[T](raw, opts...)
	if err != nil {
		panic(err)
	}
	return p
}

// Shape returns optional metadata attached at compile time.
func (p *ArgsPipeline[T]) Shape() (any, bool) {
	if p == nil || p.shape == nil {
		return nil, false
	}
	return p.shape.Shape(), true
}

// RequiredScope returns typed scope requirements from the raw guard.
func (p *ArgsPipeline[T]) RequiredScope() []ScopeRequirement {
	if p == nil || p.raw == nil {
		return nil
	}
	if p.final == nil {
		return p.raw.RequiredScope()
	}
	return mergeScopeRequirements(p.raw.RequiredScope(), p.final.RequiredScope())
}

// RequiredScopeKeys returns scope keys from the raw guard.
func (p *ArgsPipeline[T]) RequiredScopeKeys() []string {
	if p == nil || p.raw == nil {
		return nil
	}
	return scopeRequirementKeys(p.RequiredScope())
}

func (p *ArgsPipeline[T]) diagnostics(raw string) GuardedArgs[T] {
	var payload GuardedArgs[T]
	payload.Raw = raw
	if p != nil {
		payload.ConfigurationID = p.identity
	}
	return payload
}

// Validate exposes approved arguments only on success. Keep Raw and reports private.
// It runs raw validation before decoding into T.
// Cancellation is checked before/after each codec and post-bind callback and outranks
// correction. Wrapped cancellation causes remain accessible through [errors.Is].
func (p *ArgsPipeline[T]) Validate(ctx context.Context, scope ExecutionScope, raw string) (GuardedArgs[T], error) {
	payload := p.diagnostics(raw)
	if p == nil || p.raw == nil {
		return argsFault(ctx, payload, errArgsPipelineNil)
	}
	if err := checkScopeRequirements(scope, p.RequiredScope()); err != nil {
		return argsFault(ctx, payload, err)
	}
	result, err := p.raw.Run(ctx, scope, raw)
	payload.Reports = append([]Report(nil), result.Reports...)
	rawReport := policyDecisionReport(result.Reports, result.OutputKind)
	payload.Decision = DecisionFromReport(rawReport)
	payload.PayloadKind = result.OutputKind
	if err != nil {
		return payload, err
	}
	if decErr := errorFromDecision(rawReport); decErr != nil {
		return payload, decErr
	}

	value, bindReport, bindErr := p.bind(ctx, result.Output)
	if bindReport != nil {
		return bindRejection(payload, bindReport, bindErr)
	}
	if bindErr != nil {
		return argsFault(ctx, payload, bindErr)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return argsFault(ctx, payload, ctxErr)
	}
	canonical, encodeErr := p.encode(value)
	if ctxErr := callbackCancellation(ctx, encodeErr); ctxErr != nil {
		return argsFault(ctx, payload, ctxErr)
	}
	if encodeErr != nil {
		return argsFault(ctx, payload, encodeErr)
	}
	if p.final != nil {
		checked, checkErr := runFinalGuard(ctx, scope, p.final, canonical)
		payload.Reports = append(payload.Reports, checked.Reports...)
		rep := refreshGuardedArgsDecision(&payload)
		if checkErr != nil {
			return payload, validatorFaultErrorFromReport(ctx, rep, checkErr)
		}
		if decErr := errorFromDecision(rep); decErr != nil {
			return payload, decErr
		}
		if checked.Output != canonical {
			return argsFault(ctx, payload, errors.New("guardy: final args guard mutated canonical payload"))
		}
	}
	if err := ctx.Err(); err != nil {
		return argsFault(ctx, payload, err)
	}
	payload.Value, payload.SanitizedRaw = value, canonical
	return payload, nil
}

// bind separates domain corrections from execution faults before canonical encoding.
func (p *ArgsPipeline[T]) bind(ctx context.Context, raw string) (T, *Report, error) {
	var value T
	if ctxErr := ctx.Err(); ctxErr != nil {
		return value, nil, ctxErr
	}
	unmarshalErr := p.decode(raw, &value)
	if ctxErr := bindCallbackFault(ctx, unmarshalErr); ctxErr != nil {
		return value, nil, ctxErr
	}
	if unmarshalErr != nil {
		rep := FinishReport(&Report{
			Action:   ActionRetry,
			Code:     CodeJSONInvalid,
			Reason:   "invalid JSON for decode",
			Feedback: unmarshalErr.Error(),
		}, ControlSpec{Action: ActionRetry})
		return value, rep, unmarshalErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return value, nil, ctxErr
	}
	bindErr := invokePostBind(ctx, &value)
	if ctxErr := bindCallbackFault(ctx, bindErr); ctxErr != nil {
		return value, nil, ctxErr
	}
	if bindErr != nil {
		rep := FinishReport(&Report{
			Action:   ActionRetry,
			Code:     CodePostBindViolation,
			Reason:   bindErr.Error(),
			Feedback: bindErr.Error(),
		}, ControlSpec{Action: ActionRetry})
		return value, rep, bindErr
	}
	return value, nil, nil
}

func argsFault[T any](ctx context.Context, payload GuardedArgs[T], cause error) (GuardedArgs[T], error) {
	var zero T
	payload.Value, payload.SanitizedRaw = zero, ""
	payload.Reports = appendCompletedObservations(payload.Reports, cause)
	payload.Reports = append(payload.Reports, validatorFaultReport(cause))
	rep := refreshGuardedArgsDecision(&payload)
	return payload, validatorFaultErrorFromReport(ctx, rep, cause)
}

func refreshGuardedArgsDecision[T any](args *GuardedArgs[T]) *Report {
	if args == nil {
		return nil
	}
	args.PayloadKind = AggregatePayloadKind(args.Reports)
	decisionReport := policyDecisionReport(args.Reports, args.PayloadKind)
	args.Decision = DecisionFromReport(decisionReport)
	return decisionReport
}

// A callback can delegate to a second Guardy boundary. Its infrastructure
// failures must not become a request to correct the input.
func bindCallbackFault(ctx context.Context, err error) error {
	if fault := callbackCancellation(ctx, err); fault != nil {
		return fault
	}
	if err != nil && (errors.Is(err, ErrValidatorFailed) || nestedDecision(err).IsSystemFault()) {
		return err
	}
	return nil
}

// Preserve an explicit nested policy decision without interpreting ordinary
// codec errors as policy denials. Only the outer decision is public.
func bindRejection[T any](payload GuardedArgs[T], rep *Report, cause error) (GuardedArgs[T], error) {
	decision := nestedDecision(cause)
	if decision.IsTerminal() || errors.Is(cause, ErrBlocked) {
		rep = FinishReport(&Report{Action: ActionBlock, Code: CodePolicyViolation}, ControlSpec{Action: ActionBlock})
	}
	rep.PayloadKind = decision.PayloadKind
	if completed := CompletedReportFromError(cause); completed != nil {
		rep.PayloadKind = AggregatePayloadKind([]Report{*completed, *rep})
	}
	payload.Reports = append(payload.Reports, *rep)
	outer := errorFromDecision(refreshGuardedArgsDecision(&payload))
	if decision.Disposition != DispositionNone || errors.Is(cause, ErrBlocked) {
		return payload, &PolicyFailure{Decision: payload.Decision, Cause: errors.Join(outer, cause)}
	}
	return payload, outer
}

// The standard library can inspect a user-defined JSON error before returning
// it to Guardy. Keep recovery local to the default codec.
func decodeDefaultArgs[T any](input string, dst *T) error {
	return defaultJSONCall(func() error { return jsondoc.Bind(input, dst) })
}

func encodeDefaultArgs[T any](value T) (string, error) {
	var data []byte
	err := defaultJSONCall(func() error {
		var marshalErr error
		data, marshalErr = json.Marshal(value)
		return marshalErr
	})
	return string(data), err
}

func defaultJSONCall(call func() error) (err error) {
	completed := false
	defer func() {
		if !completed {
			cause, _ := recover().(error)
			err = &defaultJSONPanicError{cause: cause}
		}
	}()
	err = call()
	completed = true
	return err
}

type defaultJSONPanicError struct{ cause error }

func (*defaultJSONPanicError) Error() string        { return "guardy: default JSON codec panicked" }
func (e *defaultJSONPanicError) Unwrap() error      { return e.cause }
func (*defaultJSONPanicError) Is(target error) bool { return target == ErrValidatorFailed }
