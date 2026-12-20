package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestRejectBeforeOutput(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"{\"user\":\"\xff\"}", "{\"\xff\":1}", `{"k":1,"k":2}`, `{}` + "{}", `null`, `[]`, ""} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			// Arrange.
			var dst bytes.Buffer
			call := agentCall{ToolName: "lookup", ToolArgs: json.RawMessage(raw)}
			// Act.
			err := writeApproved(t.Context(), &dst, call)
			// Assert.
			if err == nil || dst.Len() != 0 {
				t.Fatal("unapproved arguments reached output")
			}
		})
	}
}

func TestApprovedRedaction(t *testing.T) {
	t.Parallel()
	// Arrange.
	var dst bytes.Buffer
	call := agentCall{
		ToolName: "lookup",
		ToolArgs: json.RawMessage(`{"user":"�","id":9007199254740993,"email":"alice@example.com"}`),
	}
	// Act.
	err := writeApproved(t.Context(), &dst, call)
	// Assert.
	_, raw, found := strings.Cut(dst.String(), "Tool args: ")
	if err != nil || !found || !json.Valid([]byte(raw)) || strings.Contains(raw, "alice@example.com") ||
		!strings.Contains(raw, "�") ||
		!strings.Contains(raw, "9007199254740993") {
		t.Fatal("incorrect redaction")
	}
}

func TestCanceledBeforeOutput(t *testing.T) {
	t.Parallel()
	// Arrange.
	var dst bytes.Buffer
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	// Act.
	err := writeApproved(ctx, &dst, agentCall{ToolName: "lookup", ToolArgs: json.RawMessage("{}")})
	// Assert.
	if err == nil || dst.Len() != 0 {
		t.Fatal("canceled arguments reached output")
	}
}
