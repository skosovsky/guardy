package main

import (
	"context"
	"fmt"

	"github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/build"
)

// The application requires one @ with nonempty parts and no ASCII whitespace.
// This rule checks a product constraint, not mailbox existence or deliverability.
const addressRule = `{"type":"string","pattern":"^[^@\u0009-\u000d ]+@[^@\u0009-\u000d ]+$"}`

func checkAddress(ctx context.Context, schema, input string) (guardy.Action, error) {
	for _, document := range []string{schema, addressRule} {
		pipeline, err := build.CompileStringGuard(build.GuardSpec{}, build.WithJSONSchema([]byte(document)))
		if err != nil {
			return guardy.ActionRetry, fmt.Errorf("compile address rule: %w", err)
		}
		result, err := pipeline.Run(ctx, nil, input)
		if err != nil {
			return guardy.ActionRetry, fmt.Errorf("check address: %w", err)
		}
		decision := result.PolicyDecision()
		switch {
		case decision.IsRetryable():
			return guardy.ActionRetry, nil
		case decision.IsTerminal():
			return guardy.ActionBlock, nil
		case decision.Disposition != guardy.DispositionNone:
			return guardy.ActionBlock, guardy.ErrValidatorFailed
		}
		input = result.Output
	}
	return guardy.ActionPass, nil
}
