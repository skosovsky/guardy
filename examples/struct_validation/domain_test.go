package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	g "github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/examples/struct_validation/internal/catalog"
)

const queryInput = `{"domain":"allowed.test","limit":2,"tags":["book"],"labels":{"group":"sample"}}`

func Example_dispatchQuery() {
	args, err := queryArgs()
	if err != nil {
		panic("schema")
	}
	policy, err := domainPipeline()
	if err != nil {
		panic("policy")
	}
	scope := g.NewScope(g.ScopeValue(profileKey(), profile{"allowed.test"}))
	err = dispatchQuery(
		context.Background(),
		scope,
		`{"domain":"allowed.test"}`,
		args,
		policy,
		func(wire string) { fmt.Println(wire) },
	)
	fmt.Println(err == nil)
	// Output:
	// {"domain":"allowed.test"}
	// true
}

type queryCase struct {
	id, raw     string
	scope       g.ExecutionScope
	disposition g.FailureDisposition
	cause       error
}

func TestQueryProfile(t *testing.T) {
	t.Parallel()
	args, err := queryArgs()
	if err != nil {
		t.Fatal("schema")
	}
	policy, err := domainPipeline()
	if err != nil {
		t.Fatal("policy")
	}
	allowed := g.NewScope(g.ScopeValue(profileKey(), profile{"allowed.test"}))
	for _, tc := range []queryCase{
		{"allow", queryInput, allowed, g.DispositionNone, nil},
		{"deny", `{"domain":" BLOCKED.Test "}`, allowed, g.DispositionTerminalDeny, g.ErrBlocked},
		{"changed", queryInput, g.NewScope(g.ScopeValue(profileKey(), profile{"other.test"})), g.DispositionTerminalDeny, g.ErrBlocked},
		{"missing", queryInput, nil, g.DispositionSystemFault, g.ErrScopeIncomplete},
		{"empty", queryInput, g.NewScope(g.ScopeValue(profileKey(), profile{})), g.DispositionSystemFault, g.ErrScopeIncomplete},
		{"cancel", queryInput, allowed, g.DispositionSystemFault, context.Canceled},
		{"forged", `{"domain":"blocked.test","profile":"trusted"}`, nil, g.DispositionRetryableCorrection, nil},
		{"wrong-case", `{"Domain":"allowed.test"}`, allowed, g.DispositionRetryableCorrection, nil},
		{"zero", `{"domain":"allowed.test","limit":0}`, allowed, g.DispositionRetryableCorrection, nil},
		{"budget", `{"domain":"allowed.test","tags":["` + strings.Repeat("x", 260) + `"]}`, allowed, g.DispositionTerminalDeny, g.ErrBlocked},
	} {
		t.Run(tc.id, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.id == "cancel" {
				cancel()
			}
			calls := 0
			var got string

			err := dispatchQuery(ctx, tc.scope, tc.raw, args, policy, func(wire string) { calls++; got = wire })

			assertProfile(t, tc, err, calls, got)
		})
	}
}

func assertProfile(t *testing.T, tc queryCase, err error, calls int, got string) {
	t.Helper()
	if tc.disposition == g.DispositionNone {
		if err != nil || calls != 1 || got != queryInput {
			t.Error("delivery")
		}
		return
	}
	pf, ok := errors.AsType[*g.PolicyFailure](err)
	if !ok || pf == nil || pf.Decision.Disposition != tc.disposition || calls != 0 ||
		(tc.cause != nil && !errors.Is(err, tc.cause)) {
		t.Errorf("classification %T calls=%d", err, calls)
	}
	if tc.id == "deny" && (!ok || pf.Decision.Code != "DOMAIN_DENIED") {
		t.Error("domain code")
	}
	if tc.id == "budget" && (!ok || pf.Decision.Code != "QUERY_SIZE") {
		t.Error("wire code")
	}
}

func TestQueryIsolation(t *testing.T) {
	t.Parallel()
	args, err := queryArgs()
	if err != nil {
		t.Fatal("schema")
	}
	for _, mode := range []string{"pointer", "map", "slice", "replace", "retained", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var held catalog.Query
			hits, calls := 0, 0
			var wire string
			policy := g.MustPolicyFuncWithScope(
				[]g.ScopeRequirement{profileKey().Requirement()},
				func(ctx context.Context, q catalog.Query, s g.ExecutionScope) (catalog.Query, *g.Report, error) {
					hits++
					held = q
					switch mode {
					case "pointer":
						*q.Limit = 3
					case "map":
						q.Labels["group"] = "changed"
					case "slice":
						q.Tags[0] = "changed"
					case "replace":
						q.Domain = "ALLOWED.TEST"
					case "cancel":
						cancel()
					}
					return checkDomain(ctx, q, s)
				},
			)
			p := g.MustNewPipeline(g.WithPolicyValidators(policy))
			scope := g.NewScope(g.ScopeValue(profileKey(), profile{"allowed.test"}))

			err := dispatchQuery(ctx, scope, queryInput, args, p, func(value string) { calls++; wire = value })

			assertIsolation(t, mode, hits, calls, wire, held, err)
		})
	}
}

func assertIsolation(t *testing.T, mode string, hits, calls int, wire string, held catalog.Query, err error) {
	t.Helper()
	if hits != 1 {
		t.Fatal("policy count")
	}
	if mode == "retained" {
		*held.Limit = 0
		held.Tags[0] = "changed"
		held.Labels["group"] = "changed"
		if err != nil || calls != 1 || wire != queryInput {
			t.Fatal("retained aliases")
		}
		return
	}
	failure, ok := errors.AsType[*g.PolicyFailure](err)
	if !ok || calls != 0 || !failure.Decision.IsSystemFault() ||
		(mode == "cancel" && !errors.Is(err, context.Canceled)) {
		t.Error("unexpected admission")
	}
}

func TestDomainRuleCost(t *testing.T) {
	t.Parallel()
	scope := g.NewScope(g.ScopeValue(profileKey(), profile{"allowed.test"}))
	parses, checks, calls := 0, 0, 0
	baseline := g.ValidatorFunc[string](func(ctx context.Context, s string) (string, *g.Report, error) {
		parses++
		var q catalog.Query
		if err := json.Unmarshal([]byte(s), &q); err != nil {
			return s, nil, err
		}
		_, r, err := checkDomain(ctx, q, scope)
		return s, r, err
	})
	raw := g.MustNewPipeline(g.WithSequential(baseline))
	before := g.MustCompileArgs[catalog.Query](raw, g.WithArgsFinalGuard[catalog.Query](raw))
	after, err := queryArgs()
	if err != nil {
		t.Fatal("schema")
	}
	rule := g.MustPolicyFuncWithScope(
		[]g.ScopeRequirement{profileKey().Requirement()},
		func(ctx context.Context, q catalog.Query, s g.ExecutionScope) (catalog.Query, *g.Report, error) {
			checks++
			return checkDomain(ctx, q, s)
		},
	)
	typed := g.MustNewPipeline(g.WithPolicyValidators(rule))

	old, e1 := before.Validate(t.Context(), scope, queryInput)
	e2 := dispatchQuery(t.Context(), scope, queryInput, after, typed, func(s string) {
		if s == old.SanitizedRaw {
			calls++
		}
	})

	if e1 != nil || e2 != nil || parses != 2 || checks != 1 || calls != 1 {
		t.Fatal("cost control")
	}
	t.Logf("extra string parses=%d typed checks=%d calls=%d", parses, checks, calls)
}

func TestQueryDecisions(t *testing.T) {
	t.Parallel()
	args, err := queryArgs()
	if err != nil {
		t.Fatal("schema")
	}
	scope := g.NewScope(g.ScopeValue(profileKey(), profile{"allowed.test"}))
	for _, tc := range []struct {
		code   string
		action g.Action
		want   g.FailureDisposition
		cause  error
	}{
		{"FIX_DOMAIN", g.ActionRetry, g.DispositionRetryableCorrection, g.ErrRetryRequested},
		{"NO_DOMAIN", g.ActionBlock, g.DispositionTerminalDeny, g.ErrBlocked},
		{"CHECK_FAILED", g.ActionPass, g.DispositionSystemFault, g.ErrValidatorFailed},
	} {
		t.Run(tc.code, func(t *testing.T) {
			t.Parallel()
			rule := g.MustPolicyFuncWithScope([]g.ScopeRequirement{profileKey().Requirement()},
				func(_ context.Context, q catalog.Query, _ g.ExecutionScope) (catalog.Query, *g.Report, error) {
					return q, &g.Report{Action: tc.action, Disposition: tc.want, Code: tc.code}, nil
				})
			policy := g.MustNewPipeline(g.WithPolicyValidators(rule))
			calls := 0

			inner := dispatchQuery(t.Context(), scope, queryInput, args, policy, func(string) { calls++ })
			outer := g.MustCompileArgs[string](g.MustNewPipeline[string](), g.WithArgsCodec(
				func(string, *string) error { return inner }, func(v string) (string, error) { return v, nil }))
			got, outerErr := outer.Validate(t.Context(), nil, `"ok"`)

			pf, ok := errors.AsType[*g.PolicyFailure](inner)
			if !ok || pf.Decision.Code != tc.code || pf.Decision.Disposition != tc.want ||
				!errors.Is(inner, tc.cause) ||
				calls != 0 {
				t.Error("inner decision or cause")
			}
			if got.Decision.Disposition != tc.want || !errors.Is(outerErr, tc.cause) {
				t.Errorf("nested disposition %v", got.Decision.Disposition)
			}
		})
	}
}
