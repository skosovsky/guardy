package main

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"

	g "github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/examples/struct_validation/internal/catalog"
	schema "github.com/skosovsky/guardy/ext/jsonschema"
)

type profile struct{ allowed string }

func profileKey() g.ScopeKey[profile] { return g.NewScopeKey[profile]("host.profile") }

const querySchema = `{
 "type":"object","required":["domain"],"additionalProperties":false,
 "properties":{
  "domain":{"type":"string","minLength":1},
  "limit":{"type":"integer","minimum":1},
  "tags":{"type":"array","minItems":1,"items":{"type":"string"}},
  "labels":{"type":"object","minProperties":1,"additionalProperties":{"type":"string"}}
 }
}`

func queryArgs() (*g.ArgsPipeline[catalog.Query], error) {
	shape, err := schema.NewJSONSchemaValidator(querySchema)
	if err != nil {
		return nil, err
	}
	raw := g.MustNewPipeline(g.WithSequential[string](shape))
	size := g.ValidatorFunc[string](func(_ context.Context, s string) (string, *g.Report, error) {
		const maxBytes = 256
		if len(s) > maxBytes {
			return s, &g.Report{Action: g.ActionBlock, Code: "QUERY_SIZE"}, nil
		}
		return s, nil, nil
	})
	final := g.MustNewPipeline(g.WithSequential[string](shape, size))
	return g.CompileArgs[catalog.Query](raw, g.WithArgsFinalGuard[catalog.Query](final))
}

func checkDomain(_ context.Context, q catalog.Query, scope g.ExecutionScope) (catalog.Query, *g.Report, error) {
	p, ok := profileKey().Lookup(scope)
	if !ok || p.allowed == "" {
		return q, nil, g.ErrScopeIncomplete
	}
	// A synthetic catalog key, never a URL or a network destination.
	key := strings.ToLower(strings.TrimSpace(q.Domain))
	if key != p.allowed {
		return q, &g.Report{Action: g.ActionBlock, Code: "DOMAIN_DENIED"}, nil
	}
	return q, nil, nil
}

func domainPipeline() (*g.Pipeline[catalog.Query], error) {
	rule, err := g.NewPolicyFuncWithScope([]g.ScopeRequirement{profileKey().Requirement()}, checkDomain)
	if err != nil {
		return nil, err
	}
	return g.NewPipeline(g.WithPolicyValidators(rule))
}

// Keep the original independent of all pointer, map and slice fields.
func isolated(q catalog.Query) catalog.Query {
	if q.Limit != nil {
		n := *q.Limit
		q.Limit = &n
	}
	q.Tags = slices.Clone(q.Tags)
	q.Labels = maps.Clone(q.Labels)
	return q
}

func queryFault(cause error) error {
	return &g.PolicyFailure{
		Decision: g.Decision{Action: g.ActionPass, Disposition: g.DispositionSystemFault, Code: g.CodeValidatorFailed},
		Cause:    cause,
	}
}

func queryFailure(d g.Decision) error {
	cause := g.ErrValidatorFailed
	switch {
	case d.IsTerminal():
		cause = g.ErrBlocked
	case d.IsRetryable():
		cause = g.ErrRetryRequested
	}
	return &g.PolicyFailure{Decision: d, Cause: cause}
}

// The policy may inspect the value only during Run. Dispatch only the
// immutable string already accepted by the final guard.
func dispatchQuery(
	ctx context.Context,
	scope g.ExecutionScope,
	raw string,
	args *g.ArgsPipeline[catalog.Query],
	policy *g.Pipeline[catalog.Query],
	handle func(string),
) error {
	bound, err := args.Validate(ctx, scope, raw)
	if err != nil {
		return err
	}
	if bound.Decision.Disposition != g.DispositionNone {
		return queryFailure(bound.Decision)
	}
	input := isolated(bound.Value)
	checked, err := policy.Run(ctx, scope, input)
	if err != nil {
		return err
	}
	decision := checked.PolicyDecision()
	if decision.Disposition != g.DispositionNone {
		return queryFailure(decision)
	}
	data, err := json.Marshal(checked.Output)
	if err != nil {
		return queryFault(err)
	}
	if !reflect.DeepEqual(input, bound.Value) || !reflect.DeepEqual(checked.Output, bound.Value) ||
		string(data) != bound.SanitizedRaw {
		return queryFault(errors.New("checked query changed"))
	}
	if err = ctx.Err(); err != nil {
		return queryFault(err)
	}
	handle(bound.SanitizedRaw)
	return nil
}
