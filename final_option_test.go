package guardy_test

import (
	"context"
	"errors"
	"testing"

	g "github.com/skosovsky/guardy"
)

func checkFinalError(t *testing.T, err error, component, code string) {
	t.Helper()
	var cfg *g.ConfigurationError
	if !errors.Is(err, g.ErrConfiguration) || !errors.As(err, &cfg) || cfg.Component != component ||
		cfg.Field != "final" ||
		cfg.Code != code {
		t.Errorf("%s expected %s, got %v", component, code, err)
	}
}

func checkFinalPanic(t *testing.T, component, code string, compile func()) {
	t.Helper()
	defer func() {
		err, ok := recover().(error)
		if !ok {
			t.Errorf("expected %s configuration panic", component)
			return
		}
		checkFinalError(t, err, component, code)
	}()
	compile()
}

func TestFinalOptionCardinality(t *testing.T) {
	t.Parallel()
	// Arrange.
	strict := g.MustNewPipeline(
		g.WithSequential(g.ValidatorFunc[string](func(context.Context, string) (string, *g.Report, error) {
			panic("validator invoked during compilation")
		})),
	)
	empty := g.MustNewPipeline[string]()
	for _, tc := range []struct {
		name          string
		first, second *g.Pipeline[string]
	}{
		{"strict-first", strict, empty}, {"strict-last", empty, strict}, {"same", strict, strict}, {"nil-first", nil, strict}, {"nil-last", strict, nil}, {"nil-both", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, composed := range []bool{false, true} {
				a, b := g.WithArgsFinalGuard[int](tc.first), g.WithArgsFinalGuard[int](tc.second)
				x, y := g.WithJSONArgsFinalGuard(tc.first), g.WithJSONArgsFinalGuard(tc.second)
				typed := []g.ArgsOption[int]{a, b}
				dyn := []g.JSONArgsOption{x, y}
				if composed {
					typed = []g.ArgsOption[int]{func(p *g.ArgsPipeline[int]) { a(p); b(p) }}
					dyn = []g.JSONArgsOption{func(p *g.JSONArgsPipeline) { x(p); y(p) }}
				}
				rejectFinalOptions(t, strict, "duplicate", typed, dyn)
			}
		})
	}
	rejectFinalOptions(
		t,
		strict,
		"required",
		[]g.ArgsOption[int]{g.WithArgsFinalGuard[int](nil)},
		[]g.JSONArgsOption{g.WithJSONArgsFinalGuard(nil)},
	)
}

func rejectFinalOptions(
	t *testing.T,
	raw *g.Pipeline[string],
	code string,
	typed []g.ArgsOption[int],
	dyn []g.JSONArgsOption,
) {
	t.Helper()
	codec := g.WithArgsCodec(
		func(string, *int) error { panic("decode") },
		func(int) (string, error) { panic("encode") },
	)
	typed = append([]g.ArgsOption[int]{codec}, typed...)
	// Act.
	a, ae := g.CompileArgs(raw, typed...)
	b, be := g.CompileJSONArgs(raw, nil, dyn...)
	// Assert.
	if a != nil || b != nil {
		t.Error("invalid pipeline escaped")
	}
	checkFinalError(t, ae, "args", code)
	checkFinalError(t, be, "json_args", code)
	checkFinalPanic(t, "args", code, func() { g.MustCompileArgs(raw, typed...) })
	checkFinalPanic(t, "json_args", code, func() { g.MustCompileJSONArgs(raw, nil, dyn...) })
}

func TestFinalOptionOmitted(t *testing.T) {
	t.Parallel()
	// Arrange.
	raw := g.MustNewPipeline[string]()
	typed := g.MustCompileArgs[struct{}](raw)
	dyn := g.MustCompileJSONArgs(raw, nil)
	// Act.
	_, ae := typed.Validate(t.Context(), nil, "{}")
	_, be := dyn.Validate(t.Context(), nil, "{}")
	// Assert.
	if ae != nil || be != nil {
		t.Fatal(ae, be)
	}
}
