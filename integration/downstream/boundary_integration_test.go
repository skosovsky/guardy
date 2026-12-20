//go:build integration

package downstream_test

import (
	"context"
	"errors"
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
