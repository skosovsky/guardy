//go:build integration

package downstream_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/skosovsky/toolsy"

	g "github.com/skosovsky/guardy"
	d "github.com/skosovsky/guardy/integration/downstream"
)

func TestIntegrationNoApprovalBeforeCanonicalChecks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		schema map[string]any
	}{
		{"missing", nil},
		{"external", map[string]any{"$ref": "https://unavailable.invalid/schema"}},
		{"manifest", map[string]any{"type": "integer"}},
		{"mutation", map[string]any{"type": "object"}},
		{"fault", map[string]any{"type": "object"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw := g.MustNewPipeline[string]()
			final := g.MustNewPipeline(
				g.WithSequential(g.ValidatorFunc[string](func(_ context.Context, s string) (string, *g.Report, error) {
					switch tc.name {
					case "mutation":
						return s + " ", nil, nil
					case "fault":
						return s, nil, errors.New("execution failed")
					default:
						return s, nil, nil
					}
				})),
			)
			typed, err := d.NewArgsBinder[sampleArgs](raw, final, nil)
			if err != nil {
				t.Fatal(err)
			}
			dynamic, err := d.NewJSONArgsBinder(raw, final, nil, nil)
			if err != nil {
				t.Fatal(err)
			}

			verifyRejected(t, typed, tc.schema)
			verifyRejected(t, dynamic, tc.schema)
		})
	}
}

func verifyRejected[T any](t *testing.T, binder toolsy.ArgsBinder[T], schema map[string]any) {
	t.Helper()
	calls, approvals := 0, 0
	tool := newTool(t, func(ctx context.Context, req toolsy.ArgsBindRequest) (toolsy.ValidatedArgs[T], error) {
		req.Manifest.Parameters = schema
		return binder(ctx, req)
	}, func(toolsy.ValidatedArgs[T]) (toolsy.ToolResult[string, string], error) {
		calls++
		return toolsy.NewToolResult[string, string]("bad"), nil
	}, nil)
	env := toolsy.NewRunEnv(
		nil,
		toolsy.WithRunExecutionProfile(
			profileFunc(
				func(_ context.Context, _ toolsy.PreparedCall, next toolsy.InvocationHandler, y func(toolsy.Chunk) error) error {
					approvals++
					return next(y)
				},
			),
		),
	)

	err := tool.Execute(
		t.Context(),
		env,
		toolsy.ToolInput{ArgsJSON: []byte(`{"value":"ok"}`)},
		func(toolsy.Chunk) error { return nil },
	)

	if err == nil || approvals != 0 || calls != 0 {
		t.Fatalf("err=%v approvals=%d calls=%d", err, approvals, calls)
	}
}

func TestIntegrationTypedNilScopeFailure(t *testing.T) {
	t.Parallel()
	for _, failure := range []error{
		(*g.PolicyFailure)(nil), (*g.ValidatorFaultError)(nil), (*g.ConfigurationError)(nil),
		(*g.ValidatorPanicError)(nil), (*g.ReleaseError)(nil), (*toolsy.ToolError)(nil),
	} {
		for _, tc := range []struct {
			name     string
			err      error
			deadline bool
		}{
			{"retry", &g.PolicyFailure{Decision: g.Decision{Action: g.ActionRetry, Disposition: g.DispositionRetryableCorrection}, Cause: failure}, false},
			{"deny", &g.PolicyFailure{Decision: g.Decision{Action: g.ActionBlock, Disposition: g.DispositionTerminalDeny}, Cause: failure}, false},
			{"direct", failure, false}, {"wrapped", fmt.Errorf("marker %w", failure), false},
			{"cancel", errors.Join(failure, context.Canceled), false},
			{"deadline", errors.Join(failure, context.DeadlineExceeded), true},
		} {
			t.Run(fmt.Sprintf("%T/%s", failure, tc.name), func(t *testing.T) {
				t.Parallel()
				scope := func(context.Context) (g.ExecutionScope, error) { return nil, tc.err }
				raw, final := g.MustNewPipeline[string](), g.MustNewPipeline[string]()
				typed, err := d.NewArgsBinder[sampleArgs](raw, final, scope)
				if err != nil {
					t.Fatal(err)
				}
				dynamic, err := d.NewJSONArgsBinder(raw, final, scope, nil)
				if err != nil {
					t.Fatal(err)
				}

				verifyNilFailure(t, typed, failure, tc.err, tc.deadline)
				verifyNilFailure(t, dynamic, failure, tc.err, tc.deadline)
			})
		}
	}
}

func verifyNilFailure[T any](t *testing.T, binder toolsy.ArgsBinder[T], failure, original error, deadline bool) {
	t.Helper()
	mapped := verifyScopeFailure(t, binder, failure, original, deadline)

	_, joined := original.(interface{ Unwrap() []error })
	cancelled := joined && !deadline
	// errors.As matches the outer policy first when both nodes have that type.
	if policy, ok := any(original).(*g.PolicyFailure); ok && policy != nil {
		if _, sameType := any(failure).(*g.PolicyFailure); sameType {
			if got, found := errors.AsType[*g.PolicyFailure](mapped.Err); !found || got != policy {
				t.Fatal("lost enclosing policy")
			}
			return
		}
	}
	target := reflect.New(reflect.TypeOf(failure))
	if !errors.As(mapped.Err, target.Interface()) || !target.Elem().IsNil() ||
		errors.Is(mapped, context.Canceled) != cancelled {
		t.Fatal("incorrect cause")
	}
}

func verifyScopeFailure[T any](
	t *testing.T,
	binder toolsy.ArgsBinder[T],
	failure, original error,
	deadline bool,
) *toolsy.ToolError {
	t.Helper()
	code := toolsy.CodeInternal
	if deadline {
		code = toolsy.CodeTimeout
	}
	tool := newTool(t, binder, func(toolsy.ValidatedArgs[T]) (toolsy.ToolResult[string, string], error) {
		t.Fatal("unexpected call")
		return toolsy.NewToolResult[string, string](""), nil
	}, nil)

	env := toolsy.NewRunEnv(
		nil,
		toolsy.WithRunExecutionProfile(
			profileFunc(
				func(context.Context, toolsy.PreparedCall, toolsy.InvocationHandler, func(toolsy.Chunk) error) error {
					t.Fatal("unexpected approval")
					return nil
				},
			),
		),
	)

	// Act.
	err := tool.Execute(
		t.Context(),
		env,
		toolsy.ToolInput{ArgsJSON: []byte(`{"value":"ok"}`)},
		func(toolsy.Chunk) error { t.Fatal("unexpected output"); return nil },
	)

	// Assert.
	mapped, ok := toolsy.AsToolError(err)
	if !ok || mapped.Code != code || mapped.Retryable || !errors.Is(err, failure) || !errors.Is(err, original) ||
		errors.Is(err, context.DeadlineExceeded) != deadline {
		t.Fatalf("got %v", err)
	}

	return mapped
}

func TestIntegrationJoinedScopeDecisions(t *testing.T) {
	t.Parallel()
	correction := &g.PolicyFailure{
		Decision: g.Decision{Action: g.ActionRetry, Disposition: g.DispositionRetryableCorrection},
		Cause:    errors.New("diagnostic"),
	}
	deny := &g.PolicyFailure{Decision: g.Decision{Action: g.ActionBlock, Disposition: g.DispositionTerminalDeny}}
	fault := &g.PolicyFailure{Decision: g.Decision{Disposition: g.DispositionSystemFault}}
	for _, tc := range []struct {
		name  string
		other error
		code  toolsy.ErrorCode
	}{
		{"deny", deny, toolsy.CodePolicyDenied},
		{"fault", fault, toolsy.CodeInternal},
		{"unknown", errors.New("unexpected"), toolsy.CodeInternal},
		{"correction", correction, toolsy.CodeValidationFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, joined := range []error{errors.Join(correction, tc.other), errors.Join(tc.other, correction)} {
				scope := func(context.Context) (g.ExecutionScope, error) { return nil, fmt.Errorf("wrapped: %w", joined) }
				binder, err := d.NewArgsBinder[sampleArgs](
					g.MustNewPipeline[string](),
					g.MustNewPipeline[string](),
					scope,
				)
				if err != nil {
					t.Fatal(err)
				}
				tool := newTool(
					t,
					binder,
					func(toolsy.ValidatedArgs[sampleArgs]) (toolsy.ToolResult[string, string], error) {
						t.Fatal("unexpected call")
						return toolsy.NewToolResult[string, string](""), nil
					},
					nil,
				)

				err = tool.Execute(
					t.Context(),
					nil,
					toolsy.ToolInput{ArgsJSON: []byte(`{"value":"ok"}`)},
					func(toolsy.Chunk) error { return nil },
				)

				mapped, ok := toolsy.AsToolError(err)
				if !ok || mapped.Code != tc.code || mapped.Retryable != (tc.name == "correction") ||
					!errors.Is(err, correction) ||
					!errors.Is(err, tc.other) {
					t.Fatalf("got %+v", mapped)
				}
			}
		})
	}
}

func TestIntegrationNilValidatorCause(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"direct", "wrapped", "panic", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			// Arrange.
			var failure error = (*toolsy.ToolError)(nil)
			raw := g.MustNewPipeline(
				g.WithSequential(
					g.ValidatorFunc[string](func(_ context.Context, input string) (string, *g.Report, error) {
						switch mode {
						case "panic":
							panic(failure)
						case "wrapped":
							return input, nil, fmt.Errorf("private: %w", failure)
						case "deadline":
							return input, nil, errors.Join(failure, context.DeadlineExceeded)
						default:
							return input, nil, failure
						}
					}),
				),
			)
			final := g.MustNewPipeline[string]()
			typed, err := d.NewArgsBinder[sampleArgs](raw, final, nil)
			if err != nil {
				t.Fatal(err)
			}
			dynamic, err := d.NewJSONArgsBinder(raw, final, nil, nil)
			if err != nil {
				t.Fatal(err)
			}

			// Act and assert on both real tools.
			verifyNilFailure(t, typed, failure, failure, mode == "deadline")
			verifyNilFailure(t, dynamic, failure, failure, mode == "deadline")
		})
	}
}
