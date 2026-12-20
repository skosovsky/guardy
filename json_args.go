package guardy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/skosovsky/guardy/internal/jsondoc"
)

var errJSONArgsPipelineNil = errors.New("guardy: JSON args pipeline requires non-nil raw pipeline")

// JSONArgsValidator checks decoded objects using caller-owned rules.
// Metadata is supplied separately through WithJSONArgsMetadata.
type JSONArgsValidator interface {
	ValidateJSONArgs(context.Context, map[string]any) *Report
}

// JSONArgsValidatorFunc adapts an executable callback to JSONArgsValidator.
// CompileJSONArgs rejects a nil function. Callback rules remain caller-owned.
type JSONArgsValidatorFunc func(context.Context, map[string]any) *Report

// ValidateJSONArgs implements JSONArgsValidator.
func (f JSONArgsValidatorFunc) ValidateJSONArgs(ctx context.Context, object map[string]any) *Report {
	if f == nil {
		r := validatorFaultReport(ErrConfiguration)
		return &r
	}
	return f(ctx, object)
}

// JSONArgsMetadata describes a caller schema without implying enforcement.
type JSONArgsMetadata struct {
	ID    string
	Shape any
}

// GuardedJSONArgs is the dynamic JSON argument boundary returned by guardy.
type GuardedJSONArgs struct {
	Raw             string
	SanitizedRaw    string
	Object          map[string]any
	SchemaID        string
	Reports         []Report
	Decision        Decision
	PayloadKind     PayloadKind
	ConfigurationID string
}

// JSONArgsPipeline validates raw JSON and keeps the sanitized raw payload,
// decoded object, schema identity, and decision in one boundary value.
type JSONArgsPipeline struct {
	raw        *Pipeline[string]
	checker    JSONArgsValidator
	metadata   *JSONArgsMetadata
	final      *Pipeline[string]
	finalCount int
	identity   string
}

// JSONArgsOption declares final checking and configuration identity.
type JSONArgsOption func(*JSONArgsPipeline)

// WithJSONArgsFinalGuard requires final schema/policy checks on canonical bytes.
// Install at most once, including through composed options. Combine multiple
// read-only checks in one [WithSequential] pipeline. A single nil is invalid.
// Changing canonical bytes during validation is a system fault at runtime.
func WithJSONArgsFinalGuard(final *Pipeline[string]) JSONArgsOption {
	return func(p *JSONArgsPipeline) {
		p.finalCount++
		if p.finalCount == 1 {
			p.final = final
		}
	}
}

// WithJSONArgsMetadata attaches identity and shape only; it does not install a checker.
func WithJSONArgsMetadata(metadata JSONArgsMetadata) JSONArgsOption {
	return func(p *JSONArgsPipeline) { p.metadata = &metadata }
}

// WithJSONArgsConfigurationID attaches caller policy/configuration identity.
func WithJSONArgsConfigurationID(identity string) JSONArgsOption {
	return func(p *JSONArgsPipeline) { p.identity = identity }
}

// CompileJSONArgs builds a dynamic JSON arguments pipeline from a raw string guard.
func CompileJSONArgs(
	raw *Pipeline[string],
	checker JSONArgsValidator,
	opts ...JSONArgsOption,
) (*JSONArgsPipeline, error) {
	if raw == nil {
		return nil, configurationError("json_args", "raw", "required")
	}
	if checker != nil && nilImplementation(checker) {
		return nil, configurationError("json_args", "checker", "required")
	}
	p := &JSONArgsPipeline{
		raw:        raw,
		checker:    checker,
		metadata:   nil,
		final:      nil,
		finalCount: 0,
		identity:   raw.name,
	}
	for i, opt := range opts {
		if opt == nil {
			return nil, configurationError("json_args", fmt.Sprintf("options[%d]", i), "required")
		}
		opt(p)
		if p.finalCount > 1 {
			return nil, configurationError("json_args", "final", "duplicate")
		}
	}
	if p.finalCount == 1 && p.final == nil {
		return nil, configurationError("json_args", "final", "required")
	}
	return p, nil
}

// MustCompileJSONArgs is like [CompileJSONArgs] but panics on invalid configuration.
func MustCompileJSONArgs(raw *Pipeline[string], checker JSONArgsValidator, opts ...JSONArgsOption) *JSONArgsPipeline {
	p, err := CompileJSONArgs(raw, checker, opts...)
	if err != nil {
		panic(err)
	}
	return p
}

// Shape returns optional schema or shape metadata attached at compile time.
func (p *JSONArgsPipeline) Shape() (any, bool) {
	if p == nil || p.metadata == nil {
		return nil, false
	}
	return p.metadata.Shape, true
}

// SchemaID returns the provider-supplied schema identity, if present.
func (p *JSONArgsPipeline) SchemaID() string {
	if p == nil || p.metadata == nil {
		return ""
	}
	return p.metadata.ID
}

// RequiredScope returns typed scope requirements from the raw guard.
func (p *JSONArgsPipeline) RequiredScope() []ScopeRequirement {
	if p == nil || p.raw == nil {
		return nil
	}
	if p.final == nil {
		return p.raw.RequiredScope()
	}
	return mergeScopeRequirements(p.raw.RequiredScope(), p.final.RequiredScope())
}

// RequiredScopeKeys returns scope keys from the raw guard.
func (p *JSONArgsPipeline) RequiredScopeKeys() []string {
	if p == nil || p.raw == nil {
		return nil
	}
	return scopeRequirementKeys(p.RequiredScope())
}

func (p *JSONArgsPipeline) diagnostics(raw string) GuardedJSONArgs {
	var args GuardedJSONArgs
	args.Raw = raw
	if p != nil {
		args.ConfigurationID = p.identity
		args.SchemaID = p.SchemaID()
	}
	return args
}

// Validate exposes approved arguments only on success. Keep Raw and reports private.
// It runs raw validation before decoding into a dynamic JSON object.
// Context cancellation before/after the schema callback outranks its policy report.
func (p *JSONArgsPipeline) Validate(ctx context.Context, scope ExecutionScope, raw string) (GuardedJSONArgs, error) {
	args := p.diagnostics(raw)
	if p == nil || p.raw == nil {
		return jsonArgsFault(ctx, args, errJSONArgsPipelineNil)
	}
	if err := checkScopeRequirements(ctx, scope, p.RequiredScope()); err != nil {
		return jsonArgsFault(ctx, args, err)
	}
	result, err := p.raw.Run(ctx, scope, raw)
	args.Reports = append([]Report(nil), result.Reports...)
	rawReport := policyDecisionReport(result.Reports, result.OutputKind)
	args.Decision = DecisionFromReport(rawReport)
	args.PayloadKind = result.OutputKind
	if err != nil {
		return args, err
	}
	if decErr := errorFromDecision(rawReport); decErr != nil {
		return args, decErr
	}

	document, decodeErr := jsondoc.Decode(result.Output)
	if interrupted := callbackCancellation(ctx, decodeErr); interrupted != nil {
		return jsonArgsFault(ctx, args, interrupted)
	}
	object, _ := document.(map[string]any)
	if decodeErr != nil || object == nil {
		return rejectJSONObject(args, decodeErr)
	}
	canonical, encodeErr := json.Marshal(object)
	if encodeErr != nil {
		return jsonArgsFault(ctx, args, encodeErr)
	}
	encoded := string(canonical)

	rep, schemaErr := p.validateSchema(ctx, object)
	if schemaErr != nil {
		return jsonArgsFault(ctx, args, schemaErr)
	}
	if rep != nil {
		args.Reports = append(args.Reports, normalizeReport(rep))
		decisionReport := refreshGuardedJSONArgsDecision(&args)
		if decErr := errorFromDecision(decisionReport); decErr != nil {
			return args, decErr
		}
	}
	return p.finish(ctx, scope, args, object, encoded)
}

func (p *JSONArgsPipeline) finish(
	ctx context.Context,
	scope ExecutionScope,
	args GuardedJSONArgs,
	object map[string]any,
	encoded string,
) (GuardedJSONArgs, error) {
	if p.final != nil {
		checked, finalErr := runFinalGuard(ctx, scope, p.final, encoded)
		args.Reports = append(args.Reports, checked.Reports...)
		rep := refreshGuardedJSONArgsDecision(&args)
		if finalErr != nil {
			return args, validatorFaultErrorFromReport(ctx, rep, finalErr)
		}
		if e := errorFromDecision(rep); e != nil {
			return args, e
		}
		if checked.Output != encoded {
			return jsonArgsFault(ctx, args, errors.New("guardy: dynamic final guard mutated canonical bytes"))
		}
	}
	if err := ctx.Err(); err != nil {
		return jsonArgsFault(ctx, args, err)
	}
	args.Object, args.SanitizedRaw = object, encoded
	return args, nil
}

func (p *JSONArgsPipeline) validateSchema(ctx context.Context, object map[string]any) (*Report, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var rep *Report
	if p.checker != nil {
		rep = p.checker.ValidateJSONArgs(ctx, copyStringAnyMap(object))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return rep, nil
}

func jsonArgsFault(ctx context.Context, args GuardedJSONArgs, cause error) (GuardedJSONArgs, error) {
	args.Object, args.SanitizedRaw = nil, ""
	args.Reports = appendCompletedObservations(args.Reports, cause)
	args.Reports = append(args.Reports, validatorFaultReport(cause))
	rep := refreshGuardedJSONArgsDecision(&args)
	return args, validatorFaultErrorFromReport(ctx, rep, cause)
}

func refreshGuardedJSONArgsDecision(args *GuardedJSONArgs) *Report {
	if args == nil {
		return nil
	}
	args.PayloadKind = AggregatePayloadKind(args.Reports)
	decisionReport := policyDecisionReport(args.Reports, args.PayloadKind)
	args.Decision = DecisionFromReport(decisionReport)
	return decisionReport
}

func rejectJSONObject(args GuardedJSONArgs, decodeErr error) (GuardedJSONArgs, error) {
	rep := FinishReport(&Report{
		Action:   ActionRetry,
		Code:     CodeJSONInvalid,
		Reason:   "invalid JSON object for dynamic args",
		Feedback: jsonObjectFeedback(decodeErr),
	}, ControlSpec{Action: ActionRetry})
	args.Reports = append(args.Reports, *rep)
	decisionReport := refreshGuardedJSONArgsDecision(&args)
	return args, retryErrorWithCause(decisionReport, decodeErr)
}

func jsonObjectFeedback(err error) string {
	if err != nil {
		return err.Error()
	}
	return "JSON payload must be an object"
}

func copyStringAnyMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	// JSON-decoded values contain only maps, slices and scalar JSON values.
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = copyJSONValue(v)
	}
	return out
}

func copyJSONValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return copyStringAnyMap(v)
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = copyJSONValue(child)
		}
		return out
	default:
		return v
	}
}
