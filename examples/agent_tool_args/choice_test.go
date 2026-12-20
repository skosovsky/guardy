package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	g "github.com/skosovsky/guardy"
	gt "github.com/skosovsky/guardy/guardytest"
)

func Example_selectOffer() {
	current := func() offer { return offer{"a", true} }
	err := selectOffer(context.Background(), `{"slot_ref":"a"}`, current, func(c choice) { fmt.Println(c.SlotRef) })
	fmt.Println(err)
	// Output:
	// a
	// <nil>
}

type tally struct{ rules, method, actions int }
type withoutMethod choice
type counterKey struct{}
type measured struct{ choice }

func (m *measured) ValidatePostBind(ctx context.Context) error {
	c, _ := ctx.Value(counterKey{}).(*tally)
	c.method++
	return m.choice.ValidatePostBind(ctx)
}

func stringControl(c *tally) g.ValidatorFunc[string] {
	return func(_ context.Context, s string) (string, *g.Report, error) {
		c.rules++
		var v withoutMethod
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			return s, nil, err
		}
		if v.More == (strings.TrimSpace(v.SlotRef) != "") {
			return s, &g.Report{Action: g.ActionRetry, Disposition: g.DispositionRetryableCorrection}, nil
		}
		return s, nil, nil
	}
}

func observeChoice[T any](ctx context.Context, p *g.ArgsPipeline[T], raw string, c *tally) gt.BoundaryObservation {
	handle := func(T) { c.actions++ }
	v, err := p.Validate(ctx, nil, raw)
	if err == nil && v.Decision.Disposition == g.DispositionNone {
		handle(v.Value)
	}
	return gt.BoundaryObservation{Decision: v.Decision, Err: err, HandlerCalls: c.actions, CanonicalRaw: v.SanitizedRaw}
}

func selectionCase(t *testing.T, id, raw string, method, valid bool) gt.BoundaryCase {
	t.Helper()
	want := gt.BoundaryExpectation{Action: g.ActionPass, ErrorClass: gt.NoError, HandlerCalls: 1, CanonicalRaw: raw}
	if !valid {
		want = gt.BoundaryExpectation{
			Action:      g.ActionRetry,
			Disposition: g.DispositionRetryableCorrection,
			Code:        "",
			ErrorClass:  gt.Correction,
		}
		if method {
			want.Code = g.CodePostBindViolation
		}
	}
	return gt.BoundaryCase{Name: id, Want: want, New: func() gt.BoundaryRun {
		c := &tally{}
		return func(ctx context.Context) gt.BoundaryObservation {
			shape := g.ValidatorFunc[string](exactChoice)
			wire := g.ValidatorFunc[string](choiceWire)
			var result gt.BoundaryObservation
			expected := tally{rules: 1}
			if method {
				expected = tally{method: 1}
				p := g.MustCompileArgs[measured](
					g.MustNewPipeline(g.WithSequential(shape)),
					g.WithArgsFinalGuard[measured](g.MustNewPipeline(g.WithSequential(wire))),
				)
				result = observeChoice(context.WithValue(ctx, counterKey{}, c), p, raw, c)
			} else {
				if valid {
					expected.rules = 2
				}
				p := g.MustCompileArgs[withoutMethod](
					g.MustNewPipeline(g.WithSequential(shape, stringControl(c))),
					g.WithArgsFinalGuard[withoutMethod](g.MustNewPipeline(g.WithSequential(wire, stringControl(c)))),
				)
				result = observeChoice(ctx, p, raw, c)
			}
			if valid {
				expected.actions = 1
			}
			if *c != expected {
				t.Error(id, "counts", *c)
			}
			t.Logf(
				"%s parses=%d method=%d actions=%d retry=%t",
				id,
				c.rules,
				c.method,
				c.actions,
				result.Decision.IsRetryable(),
			)
			return result
		}
	}}
}

func TestChoiceComparison(t *testing.T) {
	t.Parallel()
	var baseline, candidate []gt.BoundaryCase
	for _, tc := range []struct {
		id, raw string
		valid   bool
	}{
		{"slot", `{"slot_ref":"a"}`, true}, {"more", `{"more":true}`, true}, {"empty", `{}`, false}, {"both", `{"more":true,"slot_ref":"a"}`, false},
	} {
		baseline = append(baseline, selectionCase(t, tc.id, tc.raw, false, tc.valid))
		candidate = append(candidate, selectionCase(t, tc.id, tc.raw, true, tc.valid))
	}

	changes, err := gt.CompareBoundaryCases(t.Context(), baseline, candidate)

	if err != nil || len(changes) != 2 || changes[0].Name != "both" || changes[1].Name != "empty" {
		t.Fatal("choice comparison", changes)
	}
	for _, change := range changes {
		if !slices.Equal(change.Changed, []string{"code"}) {
			t.Error(change)
		}
	}
}

func TestOfferAdmission(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		id, raw string
		now     offer
		code    string
		calls   int
	}{
		{"slot", `{"slot_ref":"a"}`, offer{"a", true}, "", 1},
		{"more", `{"more":true}`, offer{"a", true}, "", 1},
		{"both", `{"more":true,"slot_ref":"a"}`, offer{"a", true}, g.CodePostBindViolation, 0},
		{"empty", `{}`, offer{"a", true}, g.CodePostBindViolation, 0},
		{"stale", `{"slot_ref":"a"}`, offer{"b", true}, "", 0},
		{"missing-more", `{"more":true}`, offer{"", true}, "", 0},
		{"blank-more", `{"more":true}`, offer{" ", true}, "", 0},
		{"missing-slot", `{"slot_ref":"a"}`, offer{"", true}, "", 0},
		{"revoked", `{"more":true}`, offer{"a", false}, "", 0},
		{"obsolete", `{"start":null,"slot_ref":"a"}`, offer{"a", true}, "CHOICE_SHAPE", 0},
		{"case", `{"More":true}`, offer{"a", true}, "CHOICE_SHAPE", 0},
		{"profile", `{"profile":"trusted","more":true}`, offer{"a", true}, "CHOICE_SHAPE", 0},
		{"false", `{"more":false,"slot_ref":"a"}`, offer{"a", true}, "CHOICE_SHAPE", 0},
		{"zero", `{"more":true,"slot_ref":""}`, offer{"a", true}, "CHOICE_SHAPE", 0},
		{"budget", `{"slot_ref":"` + strings.Repeat("a", 100) + `"}`, offer{strings.Repeat("a", 100), true}, "CHOICE_SIZE", 0},
	} {
		t.Run(tc.id, func(t *testing.T) {
			t.Parallel()
			calls := 0
			err := selectOffer(t.Context(), tc.raw, func() offer { return tc.now }, func(choice) { calls++ })
			if calls != tc.calls || (err == nil) != (tc.calls == 1) {
				t.Fatal("admission")
			}
			if tc.code != "" {
				pf, ok := errors.AsType[*g.PolicyFailure](err)
				if !ok || pf.Decision.Code != tc.code {
					t.Fatal("code")
				}
			} else if calls == 0 && !errors.Is(err, g.ErrBlocked) {
				t.Fatal("expected stale or revoked")
			}
		})
	}
}
