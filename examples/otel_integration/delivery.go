package main

import (
	"context"
	"fmt"
	"io"

	"github.com/skosovsky/guardy"
)

func deliver(
	ctx context.Context,
	pipeline *guardy.Pipeline[string],
	sink io.Writer,
	text string,
) (guardy.Decision, error) {
	output, err := pipeline.GuardOutput(ctx, nil, text)
	if err != nil {
		return output.Decision, fmt.Errorf("guard output: %w", err)
	}
	value, ok := output.DeliverableValue()
	if !ok {
		return output.Decision, fmt.Errorf("no deliverable value for %s", output.Decision.Disposition)
	}
	if _, err = io.WriteString(sink, value); err != nil {
		return output.Decision, fmt.Errorf("write output: %w", err)
	}
	return output.Decision, nil
}
