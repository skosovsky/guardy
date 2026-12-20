package downstream_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/skosovsky/toolsy"

	g "github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/ext/jsonschema"
	d "github.com/skosovsky/guardy/integration/downstream"
)

func ExampleNewArgsBinder() {
	// Arrange: final is required; adapter also enforces the real manifest schema.
	raw := g.MustNewPipeline(
		g.WithSequential(g.ValidatorFunc[string](func(_ context.Context, s string) (string, *g.Report, error) {
			return strings.ReplaceAll(s, "secret", "safe"), &g.Report{Action: g.ActionRedact}, nil
		})),
	)
	binder, err := d.NewArgsBinder[sampleArgs](raw, g.MustNewPipeline[string](), nil)
	if err != nil {
		panic(err)
	}
	tool, err := toolsy.NewTypedTool(
		toolsy.TypedToolSpec[toolsy.NoSubject, toolsy.NoScope, sampleArgs, string, string]{
			Name:        "echo",
			Description: "Echo approved args",
			ArgsBinder:  binder,
			Handler: func(_ context.Context, _ toolsy.TypedCallContext[toolsy.NoSubject, toolsy.NoScope], _ *toolsy.RunEnv, args toolsy.ValidatedArgs[sampleArgs]) (toolsy.ToolResult[string, string], error) {
				fmt.Println(string(args.Raw))
				return toolsy.NewToolResult[string, string](args.Value.Value), nil
			},
		},
	)
	if err != nil {
		panic(err)
	}
	// Act.
	err = tool.Execute(
		context.Background(),
		nil,
		toolsy.ToolInput{ArgsJSON: []byte(`{"value":"secret"}`)},
		func(chunk toolsy.Chunk) error { fmt.Println(string(chunk.Data)); return nil },
	)
	// Assert.
	if err != nil {
		panic(err)
	}
	// Output:
	// {"value":"safe"}
	// "safe"
}

type update struct {
	Amount     int      `json:"amount"`
	Recipients []string `json:"recipients,omitempty"`
}

type approvedUpdate struct{ operation, raw, schema string }

const updatePermission = "host.update.allowed"

func updateScope(access []string) g.ExecutionScope {
	return g.NewScope(g.ScopeValue(g.NewScopeKey[bool](updatePermission), slices.Contains(access, "update")))
}

func updateBinder(facts g.ScopeFactory) (toolsy.ArgsBinder[update], error) {
	// The raw guard rejects duplicate keys, unknown fields, null recipients and malformed JSON before decoding.
	schema, err := jsonschema.NewJSONSchemaValidator(
		`{"type":"object","required":["amount"],"additionalProperties":false,"properties":{"amount":{"type":"integer"},"recipients":{"type":"array","items":{"type":"string"}}}}`,
	)
	if err != nil {
		return nil, fmt.Errorf("compile update schema: %w", err)
	}
	raw := g.MustNewPipeline(g.WithSequential(schema))
	final := g.MustNewPipeline(
		g.WithPolicyValidators(g.MustTypedAttributeEquals[string](g.NewScopeKey[bool](updatePermission), true)),
	)
	codec := g.WithArgsCodec(func(raw string, dst *update) error {
		if !utf8.ValidString(raw) {
			return errors.New("invalid update encoding")
		}
		if err := json.Unmarshal([]byte(raw), dst); err != nil {
			return fmt.Errorf("decode update: %w", err)
		}
		return nil
	}, encodeUpdate)
	return d.NewArgsBinder[update](raw, final, facts, codec)
}

// A missing list leaves recipients unchanged. An explicit empty list clears them.
func encodeUpdate(value update) (string, error) {
	wire := struct {
		Amount     int       `json:"amount"`
		Recipients *[]string `json:"recipients,omitempty"`
	}{Amount: value.Amount}
	if value.Recipients != nil {
		wire.Recipients = &value.Recipients
	}
	data, err := json.Marshal(wire)
	if err != nil {
		return "", fmt.Errorf("encode update: %w", err)
	}
	return string(data), nil
}

// Each invocation gets its own wrapper. Only the host supplies the operation ID
// and the frozen approval. A match still requires toolsy to verify a live grant.
func checkApproval(
	next toolsy.ArgsBinder[update],
	operation string,
	approved *approvedUpdate,
	save func(approvedUpdate),
) toolsy.ArgsBinder[update] {
	var frozen approvedUpdate
	resuming := approved != nil
	if resuming {
		frozen = *approved
	}
	return func(ctx context.Context, req toolsy.ArgsBindRequest) (toolsy.ValidatedArgs[update], error) {
		args, err := next(ctx, req)
		if err != nil {
			return toolsy.ValidatedArgs[update]{}, err
		}
		schema, err := json.Marshal(req.Manifest.Parameters)
		if err != nil {
			return toolsy.ValidatedArgs[update]{}, d.MapArgsError(err)
		}
		current := approvedUpdate{operation: operation, raw: string(args.Raw), schema: string(schema)}
		if operation == "" || (resuming && current != frozen) {
			return toolsy.ValidatedArgs[update]{}, d.MapArgsError(errors.New("approval does not match update"))
		}
		save(current)
		return args, nil
	}
}

// This host has already checked the operator identity and loaded an approval.
// A mismatch stops the call before the execution profile can request a grant.
func ExampleNewArgsBinder_resume() {
	binder, err := updateBinder(
		func(context.Context) (g.ExecutionScope, error) { return updateScope([]string{"update"}), nil },
	)
	if err != nil {
		panic(err)
	}
	approved := approvedUpdate{operation: "op", raw: `{"amount":10}`, schema: `{"type":"object"}`}
	resume := checkApproval(binder, "op", &approved, func(approvedUpdate) {})
	req := toolsy.ArgsBindRequest{
		Manifest: toolsy.ToolManifest{Parameters: map[string]any{"type": "object"}},
		Input:    toolsy.ToolInput{ArgsJSON: []byte(`{"amount":10,"recipients":[]}`)},
	}

	_, err = resume(context.Background(), req)

	fmt.Println("stopped before execution:", err != nil)
	// Output:
	// stopped before execution: true
}
