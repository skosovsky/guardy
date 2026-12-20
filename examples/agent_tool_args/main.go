// Agent tool args: MapJSONRawMessage on opaque tool-args JSON inside a struct pipeline.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/ext"
)

type agentCall struct {
	ToolName string          `json:"tool_name"`
	ToolArgs json.RawMessage `json:"tool_args"`
}

func main() {
	in := agentCall{
		ToolName: "lookup",
		ToolArgs: json.RawMessage(`{"user":"alice","email":"alice@example.com"}`),
	}
	if err := writeApproved(context.Background(), os.Stdout, in); err != nil {
		os.Exit(1)
	}
}

func writeApproved(ctx context.Context, dst io.Writer, in agentCall) error {
	// Validate the original bytes before the text rule sees the document.
	args := guardy.MustCompileJSONArgs(guardy.MustNewPipeline[string](), nil)
	checked, err := args.Validate(ctx, nil, string(in.ToolArgs))
	if err != nil {
		return err
	}
	if checked.Decision.Disposition != guardy.DispositionNone {
		return guardy.ErrBlocked
	}
	in.ToolArgs = json.RawMessage(checked.SanitizedRaw)

	piiV := ext.MustPIIValidator(
		ext.WithAction(guardy.ActionRedact),
		ext.WithCode("PII_IN_TOOL_ARGS"),
	)
	toolArgsGuard := guardy.MapJSONRawMessage(
		piiV,
		func(c *agentCall) json.RawMessage { return c.ToolArgs },
		func(c *agentCall, raw json.RawMessage) *agentCall {
			c.ToolArgs = raw
			return c
		},
	)

	pipeline := guardy.MustNewPipeline(guardy.WithSequential(toolArgsGuard))
	result, err := pipeline.Run(ctx, nil, in)
	if err != nil {
		return err
	}
	decision := result.PolicyDecision()
	if decision.Disposition != guardy.DispositionNone {
		return guardy.ErrBlocked
	}
	_, err = fmt.Fprintf(
		dst,
		"Disposition: %s\nCode: %s\nTool args: %s\n",
		decision.Disposition,
		decision.Code,
		result.Output.ToolArgs,
	)
	return err
}
