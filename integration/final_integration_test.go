//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	g "github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/ext/jsonschema"
)

type finalRequest struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
}

func TestIntegrationFinalChecks(t *testing.T) {
	t.Parallel()
	// Arrange. Execute the audit's schema before and after a possible edit.
	rule, err := jsonschema.NewJSONSchemaValidator(
		`{"type":"object","required":["kind"],"properties":{"kind":{"const":"registered"}}}`,
	)
	if err != nil {
		t.Fatal(err)
	}
	edit := g.ValidatorFunc[string](func(_ context.Context, v string) (string, *g.Report, error) {
		return strings.ReplaceAll(v, "registered", "hidden"), &g.Report{Action: g.ActionRedact}, nil
	})
	strict := g.MustNewPipeline(g.WithSequential[string](rule))
	changed := g.MustNewPipeline(g.WithSequential[string](rule, edit))
	for _, tc := range []struct {
		name        string
		raw, final  *g.Pipeline[string]
		disposition g.FailureDisposition
	}{
		{"registered", strict, strict, g.DispositionNone},
		{"hidden", changed, strict, g.DispositionRetryableCorrection},
		{"mutating-final", strict, changed, g.DispositionSystemFault},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			checkFinalDispatch(t, tc.raw, tc.final, tc.disposition)
		})
	}
}

func checkFinalDispatch(t *testing.T, raw, final *g.Pipeline[string], want g.FailureDisposition) {
	t.Helper()
	const input = `{"id":9007199254740993,"kind":"registered"}`
	typed := g.MustCompileArgs(raw, g.WithArgsFinalGuard[finalRequest](final))
	dynamic := g.MustCompileJSONArgs(raw, nil, g.WithJSONArgsFinalGuard(final))
	var calls [3]int
	plain := g.WrapArgs(
		typed,
		nil,
		func(_ context.Context, v finalRequest) (int64, error) { calls[0]++; return v.ID, nil },
	)
	guarded := g.WrapGuardedArgs(typed, nil, func(_ context.Context, v g.GuardedArgs[finalRequest]) (int64, error) {
		calls[1]++
		return v.Value.ID, nil
	})
	object := g.WrapGuardedJSONArgs(dynamic, nil, func(_ context.Context, v g.GuardedJSONArgs) (int64, error) {
		calls[2]++
		id, ok := v.Object["id"].(json.Number)
		if !ok {
			t.Fatal("lost JSON number")
		}
		return id.Int64()
	})
	// Act.
	first, a, ae := plain(t.Context(), input)
	second, b, be := guarded(t.Context(), input)
	third, c, ce := object(t.Context(), input)
	// Assert.
	if a.Decision.Disposition != want || b.Decision.Disposition != want || c.Decision.Disposition != want {
		t.Fatal(a.Decision, b.Decision, c.Decision)
	}
	if want == g.DispositionNone {
		const id = 9007199254740993
		if first != id || second != id || third != id || calls != [3]int{1, 1, 1} || ae != nil || be != nil ||
			ce != nil {
			t.Fatal(calls, first, second, third, ae, be, ce)
		}
		return
	}
	for _, err := range []error{ae, be, ce} {
		if err == nil || calls != [3]int{} ||
			errors.Is(err, g.ErrRetryRequested) != (want == g.DispositionRetryableCorrection) {
			t.Fatal(calls, err)
		}
	}
}
