//go:build integration

package downstream_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/skosovsky/toolsy"

	g "github.com/skosovsky/guardy"
)

const originalUpdate = `{"amount":10}`

type editOnResume struct {
	toolsy.Tool

	raw string
}

func (e editOnResume) SupportsPreparedExecution() bool {
	return e.Tool.(toolsy.PreparedExecutionTool).SupportsPreparedExecution()
}

func (e editOnResume) Execute(
	ctx context.Context,
	env *toolsy.RunEnv,
	input toolsy.ToolInput,
	yield func(toolsy.Chunk) error,
) error {
	if input.CallID == "resume" {
		input.ArgsJSON = []byte(e.raw)
	}
	return e.Tool.Execute(ctx, env, input, yield)
}

type updateScenario struct {
	operation, raw string
	access         []string
	schemaChanged  bool
}

func TestIntegrationApprovalAfterLastEdit(t *testing.T) {
	t.Parallel()
	for name, scenario := range map[string]updateScenario{
		"unchanged":    {"op", originalUpdate, []string{"update"}, false},
		"clear":        {"op", `{"amount":10,"recipients":[]}`, []string{"update"}, false},
		"amount":       {"op", `{"amount":20}`, []string{"update"}, false},
		"operation":    {"other", originalUpdate, []string{"update"}, false},
		"schema":       {"op", originalUpdate, []string{"update"}, true},
		"nil access":   {"op", originalUpdate, nil, false},
		"empty access": {"op", originalUpdate, []string{}, false},
		"revoked":      {"op", originalUpdate, []string{"read"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newApprovalHost(t)
			initial := updateScenario{"op", originalUpdate, []string{"update"}, false}
			err := h.run(t, initial, "initial")
			var pending *toolsy.PendingApprovalError
			if !errors.As(err, &pending) || h.effects != 0 || h.prepared != 1 || h.scopes != 1 ||
				string(pending.Challenge.DisplayJSON) != originalUpdate {
				t.Fatalf("initial=%v host=%+v", err, h)
			}
			h.approve(t, pending)

			err = h.run(t, scenario, "resume")

			if h.scopes != 2 {
				t.Fatalf("scope calls=%d", h.scopes)
			}
			if name == "unchanged" {
				if err != nil || h.effects != 1 || h.prepared != 2 {
					t.Fatalf("resume=%v host=%+v", err, h)
				}
				return
			}
			if err == nil || h.effects != 0 || h.prepared != 1 || errors.As(err, &pending) {
				t.Fatalf("stale grant err=%v host=%+v", err, h)
			}
		})
	}
}

func TestIntegrationDistinctRecipientIntent(t *testing.T) {
	t.Parallel()
	binder := mustUpdateBinder(
		t,
		func(context.Context) (g.ExecutionScope, error) { return updateScope([]string{"update"}), nil },
	)
	req := toolsy.ArgsBindRequest{Manifest: toolsy.ToolManifest{Parameters: map[string]any{"type": "object"}}}
	const clearRecipients = `{"amount":10,"recipients":[]}`
	req.Input.ArgsJSON = []byte(originalUpdate)
	omitted, err := binder(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Input.ArgsJSON = []byte(clearRecipients)

	empty, err := binder(t.Context(), req)

	if err != nil || omitted.Value.Recipients != nil || empty.Value.Recipients == nil ||
		string(omitted.Raw) != originalUpdate ||
		string(empty.Raw) != clearRecipients {
		t.Fatalf("omitted=%s empty=%s err=%v", omitted.Raw, empty.Raw, err)
	}
}

type approvalHost struct {
	store                     *toolsy.MemoryOperationStore
	now                       time.Time
	grant                     string
	approved                  *approvedUpdate
	current                   approvedUpdate
	effects, prepared, scopes int
}

func newApprovalHost(t *testing.T) *approvalHost {
	t.Helper()
	return &approvalHost{store: toolsy.NewMemoryOperationStore(), now: time.Unix(1000, 0)}
}

func (h *approvalHost) approve(t *testing.T, pending *toolsy.PendingApprovalError) {
	t.Helper()
	h.grant = "grant"
	binding := pending.Challenge.Binding
	if err := h.store.PutGrant(
		t.Context(),
		toolsy.ApprovalGrant{
			ID:        h.grant,
			Issuer:    "host",
			Binding:   binding,
			IssuedAt:  h.now,
			ExpiresAt: h.now.Add(time.Hour),
		},
	); err != nil {
		t.Fatal(err)
	}
	h.approved = &approvedUpdate{
		operation: binding.OperationID,
		raw:       string(pending.Challenge.DisplayJSON),
		schema:    h.current.schema,
	}
}

func (h *approvalHost) run(t *testing.T, s updateScenario, id string) error {
	t.Helper()
	if id == "resume" && !h.hasResumeState() {
		return errors.New("missing approved update")
	}
	binder := mustUpdateBinder(
		t,
		func(context.Context) (g.ExecutionScope, error) { h.scopes++; return updateScope(s.access), nil },
	)
	checked := checkApproval(binder, s.operation, h.approved, func(current approvedUpdate) { h.current = current })
	tool, err := toolsy.NewTypedTool(toolsy.TypedToolSpec[toolsy.NoSubject, toolsy.NoScope, update, string, string]{
		Name:        "update",
		Description: "Update transfer",
		Options:     []toolsy.ToolOption{toolsy.WithRequiresConfirmation()},
		ArgsBinder: func(ctx context.Context, req toolsy.ArgsBindRequest) (toolsy.ValidatedArgs[update], error) {
			if s.schemaChanged {
				req.Manifest.Parameters = map[string]any{"type": "object", "required": []string{"amount"}}
			}
			return checked(ctx, req)
		},
		Handler: func(_ context.Context, _ toolsy.TypedCallContext[toolsy.NoSubject, toolsy.NoScope], _ *toolsy.RunEnv, args toolsy.ValidatedArgs[update]) (toolsy.ToolResult[string, string], error) {
			h.effects++
			if args.Value.Amount != 10 || args.Value.Recipients != nil || string(args.Raw) != originalUpdate {
				t.Error("unexpected effect")
			}
			return toolsy.NewToolResult[string, string]("ok"), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := toolsy.NewOperationProfile(toolsy.OperationProfileConfig{
		Store:   h.store,
		Issuer:  "host",
		Lease:   time.Minute,
		Clock:   func() time.Time { return h.now },
		Codec:   toolsy.JSONResultCodec[string, string]{},
		Prepare: h.prepare,
	})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := toolsy.NewRegistryBuilder(toolsy.WithExecutionProfile(profile)).
		Use(func(next toolsy.Tool) toolsy.Tool { return editOnResume{next, s.raw} }).
		Add(tool).
		Build()
	if err != nil {
		t.Fatal(err)
	}
	return reg.Execute(
		t.Context(),
		toolsy.ToolCall{ToolName: "update", Input: toolsy.ToolInput{CallID: id, ArgsJSON: []byte(originalUpdate)}},
		func(toolsy.Chunk) error { return nil },
	)
}

func (h *approvalHost) prepare(_ context.Context, call toolsy.PreparedCall) (toolsy.OperationIntent, error) {
	h.prepared++
	return toolsy.OperationIntent{
		Namespace:         "billing",
		Scope:             "tenant",
		Subject:           "alice",
		OperationID:       h.current.operation,
		AttemptID:         call.Input.CallID,
		GrantID:           h.grant,
		PolicyFingerprint: "policy",
		CanonicalDigest:   "v1:" + h.current.raw,
		CanonicalRules:    "json",
		DisplayJSON:       json.RawMessage(h.current.raw),
	}, nil
}

func mustUpdateBinder(t *testing.T, facts g.ScopeFactory) toolsy.ArgsBinder[update] {
	t.Helper()
	binder, err := updateBinder(facts)
	if err != nil {
		t.Fatal(err)
	}
	return binder
}

func TestIntegrationMissingResumeStateStops(t *testing.T) {
	t.Parallel()
	for _, missing := range []string{"id", "store", "snapshot"} {
		t.Run(missing, func(t *testing.T) {
			t.Parallel()
			h := newApprovalHost(t)
			original := updateScenario{"op", originalUpdate, []string{"update"}, false}
			err := h.run(t, original, "initial")
			var pending *toolsy.PendingApprovalError
			if !errors.As(err, &pending) {
				t.Fatal(err)
			}
			h.approve(t, pending)
			switch missing {
			case "id":
				h.grant = ""
			case "store":
				h.store = toolsy.NewMemoryOperationStore()
			case "snapshot":
				h.approved = nil
			}

			err = h.run(t, original, "resume")

			if err == nil || errors.As(err, &pending) || h.prepared != 1 || h.effects != 0 {
				t.Fatalf("err=%v prepared=%d effects=%d", err, h.prepared, h.effects)
			}
		})
	}
}

// A presence check only. The operation profile still verifies and claims the grant.
func (h *approvalHost) hasResumeState() bool {
	if h.approved == nil || h.grant == "" || h.store == nil {
		return false
	}
	_, ok := h.store.Snapshot().Grants[h.grant]
	return ok
}
