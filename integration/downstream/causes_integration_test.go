//go:build integration

package downstream_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/skosovsky/toolsy"

	g "github.com/skosovsky/guardy"
	d "github.com/skosovsky/guardy/integration/downstream"
)

type rejectedInput struct{ Value string }

var errRejectedInput = errors.New("PRIVATE-MARKER")

func (*rejectedInput) ValidatePostBind(context.Context) error {
	return fmt.Errorf("domain: %w", errRejectedInput)
}

func TestIntegrationCorrectionCauses(t *testing.T) {
	t.Parallel()
	p := g.MustNewPipeline[string]()
	typed, err := d.NewArgsBinder[rejectedInput](p, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	custom, err := d.NewArgsBinder(p, p, nil, g.WithArgsCodec(
		func(string, *rejectedInput) error { return fmt.Errorf("decode: %w", errRejectedInput) },
		func(rejectedInput) (string, error) { return "{}", nil },
	))
	if err != nil {
		t.Fatal(err)
	}
	dynamic, err := d.NewJSONArgsBinder(p, p, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, binder := range []toolsy.ArgsBinder[rejectedInput]{typed, custom} {
		cause := executeCorrection(t, binder, "{}")
		if !errors.Is(cause, errRejectedInput) {
			t.Fatal("lost hook cause")
		}
	}
	mismatch := executeCorrection(t, typed, `{"value":123}`)
	input := toolsy.ToolInput{ArgsJSON: []byte(`{"value":?}`)}
	_, syntax := dynamic(t.Context(), toolsy.ArgsBindRequest{Input: input})
	tool := newTool(t, dynamic, func(toolsy.ValidatedArgs[map[string]any]) (toolsy.ToolResult[string, string], error) {
		t.Fatal("malformed arguments reached handler")
		return toolsy.NewToolResult[string, string](""), nil
	}, nil)
	err = tool.Execute(t.Context(), nil, input, func(toolsy.Chunk) error {
		t.Fatal("unexpected output")
		return nil
	})
	mapped, ok := toolsy.AsToolError(err)
	_, found := errors.AsType[*g.PolicyFailure](err)
	if !ok || mapped.Code != toolsy.CodeSchemaInvalid || mapped.Retryable || found {
		t.Fatal("expected terminal Toolsy syntax rejection before binding")
	}
	if _, ok := errors.AsType[*json.UnmarshalTypeError](mismatch); !ok {
		t.Fatal("lost type error")
	}
	if _, ok := errors.AsType[*json.SyntaxError](syntax); !ok {
		t.Fatal("lost syntax error")
	}
}

func executeCorrection[T any](t *testing.T, binder toolsy.ArgsBinder[T], raw string) error {
	t.Helper()
	tool := newTool(t, binder, func(toolsy.ValidatedArgs[T]) (toolsy.ToolResult[string, string], error) {
		t.Fatal("unexpected call")
		return toolsy.NewToolResult[string, string](""), nil
	}, nil)

	err := tool.Execute(
		t.Context(),
		nil,
		toolsy.ToolInput{ArgsJSON: []byte(raw)},
		func(toolsy.Chunk) error { t.Fatal("unexpected output"); return nil },
	)

	mapped, ok := toolsy.AsToolError(err)
	failure, found := errors.AsType[*g.PolicyFailure](err)
	if !ok || mapped.Code != toolsy.CodeValidationFailed || !mapped.Retryable || !found ||
		!failure.Decision.IsRetryable() ||
		!errors.Is(failure, g.ErrRetryRequested) ||
		strings.Contains(mapped.SafeMessage+mapped.Reason+mapped.Error(), "PRIVATE-MARKER") {
		t.Fatal("unexpected correction")
	}
	return failure
}

type panickingInput struct{}

func (*panickingInput) UnmarshalJSON([]byte) error {
	panic(&g.PolicyFailure{Decision: g.Decision{Action: g.ActionRetry, Disposition: g.DispositionRetryableCorrection}})
}

func TestIntegrationRecoveredScopeFailure(t *testing.T) {
	t.Parallel()
	raw := g.MustNewPipeline[string]()
	_, fault := g.MustCompileArgs[panickingInput](raw).Validate(t.Context(), nil, "{}")
	codec, ok := errors.AsType[*g.ValidatorFaultError](fault)
	if !ok || !errors.Is(codec.Cause, g.ErrValidatorFailed) {
		t.Fatal("expected codec fault")
	}
	checkRecoveredScope(t, codec.Cause, g.ErrValidatorFailed)
	for _, decision := range []g.Decision{
		{Action: g.ActionRetry, Disposition: g.DispositionRetryableCorrection},
		{Action: g.ActionBlock, Disposition: g.DispositionTerminalDeny},
	} {
		cause := &g.PolicyFailure{Decision: decision}
		pipeline := g.MustNewPipeline(
			g.WithSequential(
				g.ValidatorFunc[string](func(context.Context, string) (string, *g.Report, error) { panic(cause) }),
			),
		)
		_, err := pipeline.Run(t.Context(), nil, "{}")
		recovered, found := errors.AsType[*g.ValidatorPanicError](err)
		if !found {
			t.Fatal("expected validator panic")
		}
		checkRecoveredScope(t, recovered, cause)
	}
}

func checkRecoveredScope(t *testing.T, recovered, cause error) {
	t.Helper()
	p := g.MustNewPipeline[string]()
	for _, deadline := range []bool{false, true} {
		wrapped := fmt.Errorf("scope: %w", recovered)
		if deadline {
			wrapped = errors.Join(wrapped, context.DeadlineExceeded)
		}
		scope := func(context.Context) (g.ExecutionScope, error) { return nil, wrapped }
		typed, err := d.NewArgsBinder[sampleArgs](p, p, scope)
		if err != nil {
			t.Fatal(err)
		}
		dynamic, err := d.NewJSONArgsBinder(p, p, scope, nil)
		if err != nil {
			t.Fatal(err)
		}
		verifyScopeFailure(t, typed, cause, wrapped, deadline)
		verifyScopeFailure(t, dynamic, cause, wrapped, deadline)
	}
}

func TestIntegrationCompletedScopeDecision(t *testing.T) {
	t.Parallel()
	raw := g.MustNewPipeline[string]()
	_, correction := g.MustCompileJSONArgs(raw, nil).Validate(t.Context(), nil, "[]")
	if !errors.Is(correction, g.ErrRetryRequested) {
		t.Fatal("expected a correction")
	}
	for _, tc := range []struct {
		name   string
		report g.Report
		code   toolsy.ErrorCode
	}{
		{"fault", g.Report{Disposition: g.DispositionSystemFault}, toolsy.CodeInternal},
		{"block", g.Report{Action: g.ActionBlock}, toolsy.CodePolicyDenied},
		{"pass", g.Report{Action: g.ActionPass}, toolsy.CodeValidationFailed},
		{"retry", g.Report{Action: g.ActionRetry, Retryable: true}, toolsy.CodeValidationFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cause := g.WithCompletedObservations(correction, &tc.report)
			scope := func(context.Context) (g.ExecutionScope, error) { return nil, fmt.Errorf("scope: %w", cause) }
			typed, err := d.NewArgsBinder[sampleArgs](raw, raw, scope)
			if err != nil {
				t.Fatal(err)
			}
			dynamic, err := d.NewJSONArgsBinder(raw, raw, scope, nil)
			if err != nil {
				t.Fatal(err)
			}

			checkCompletedScope(t, typed, correction, tc.code)
			checkCompletedScope(t, dynamic, correction, tc.code)
		})
	}
}

func checkCompletedScope[T any](t *testing.T, binder toolsy.ArgsBinder[T], cause error, code toolsy.ErrorCode) {
	t.Helper()
	tool := newTool(t, binder, func(toolsy.ValidatedArgs[T]) (toolsy.ToolResult[string, string], error) {
		t.Fatal("unexpected call")
		return toolsy.NewToolResult[string, string](""), nil
	}, nil)

	err := tool.Execute(
		t.Context(),
		nil,
		toolsy.ToolInput{ArgsJSON: []byte("{}")},
		func(toolsy.Chunk) error { t.Fatal("unexpected output"); return nil },
	)

	mapped, ok := toolsy.AsToolError(err)
	if !ok || mapped.Code != code || mapped.Retryable != (code == toolsy.CodeValidationFailed) ||
		!errors.Is(err, cause) {
		t.Errorf("expected %v, got %v", code, err)
	}
}
