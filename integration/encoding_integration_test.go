//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	g "github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/ext/jsonredact"
	"github.com/skosovsky/guardy/ext/jsonschema"
)

func TestIntegrationJSONEncoding(t *testing.T) {
	t.Parallel()
	// Arrange.
	schema, err := jsonschema.NewJSONSchemaValidator(`true`)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	leaf := g.ValidatorFunc[string](
		func(_ context.Context, v string) (string, *g.Report, error) { calls++; return v, nil, nil },
	)
	redactor := jsonredact.NewJSONRedactValidator(leaf, "")
	raw := g.MustNewPipeline[string]()
	typed := g.WrapArgs(
		g.MustCompileArgs[map[string]any](raw),
		nil,
		func(context.Context, map[string]any) (int, error) { calls++; return 1, nil },
	)
	dynamic := g.WrapGuardedJSONArgs(
		g.MustCompileJSONArgs(raw, nil),
		nil,
		func(context.Context, g.GuardedJSONArgs) (int, error) { calls++; return 1, nil },
	)
	for _, input := range []string{"{\"\xff\":\"ok\"}", "{\"key\":\"\xff\"}", "{\"key\":\"\xe2\x82\"}"} {
		// Act.
		_, a, ae := typed(t.Context(), input)
		_, b, be := dynamic(t.Context(), input)
		// Assert.
		if !errors.Is(ae, g.ErrRetryRequested) || !errors.Is(be, g.ErrRetryRequested) ||
			a.Decision.Code != g.CodeJSONInvalid ||
			b.Decision.Code != g.CodeJSONInvalid ||
			a.Value != nil ||
			b.Object != nil ||
			calls != 0 {
			t.Error(a.Decision, b.Decision, calls)
		}
		for _, rule := range []g.Validator[string]{schema, redactor} {
			// Act.
			out, rep, checkErr := rule.Validate(t.Context(), input)
			// Assert.
			if checkErr != nil || rep == nil || rep.Action != g.ActionRetry || rep.Code != g.CodeJSONInvalid ||
				out != input ||
				calls != 0 {
				t.Error(checkErr, rep, calls)
			}
		}
	}
}

func TestIntegrationJSONMapperEncoding(t *testing.T) {
	t.Parallel()
	// Arrange.
	schema, err := jsonschema.NewJSONSchemaValidator(`true`)
	if err != nil {
		t.Fatal(err)
	}
	const invalid = "\"\xff\""
	edit := g.ValidatorFunc[string](func(context.Context, string) (string, *g.Report, error) {
		return invalid, &g.Report{Action: g.ActionRedact}, nil
	})
	type envelope struct{ Payload json.RawMessage }
	for _, tc := range []struct {
		rule        g.Validator[string]
		input, code string
	}{
		{schema, invalid, g.CodeJSONInvalid}, {edit, `"ok"`, g.CodeJSONRedactCorrupted},
	} {
		calls := 0
		mapper := g.MapJSONRawMessage(
			tc.rule,
			func(v *envelope) json.RawMessage { return v.Payload },
			func(v *envelope, data json.RawMessage) *envelope { calls++; v.Payload = data; return v },
		)
		original := envelope{Payload: json.RawMessage(tc.input)}
		// Act.
		out, rep, checkErr := mapper.Validate(t.Context(), original)
		// Assert.
		if checkErr != nil || calls != 0 || string(out.Payload) != tc.input || string(original.Payload) != tc.input ||
			rep == nil ||
			rep.Action != g.ActionRetry ||
			rep.Code != tc.code {
			t.Error(checkErr, calls, rep)
		}
	}
}
