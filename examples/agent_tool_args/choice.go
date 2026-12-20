package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	g "github.com/skosovsky/guardy"
)

type choice struct {
	More    bool   `json:"more,omitempty"`
	SlotRef string `json:"slot_ref,omitempty"`
}

func (c *choice) ValidatePostBind(context.Context) error {
	if c.More == (strings.TrimSpace(c.SlotRef) != "") {
		return errors.New("choose either more or one offered slot")
	}
	return nil
}

// Reject noncanonical names, obsolete start (including null), and explicit
// zero values here. Binding and omitempty can erase those distinctions.
func exactChoice(_ context.Context, raw string) (string, *g.Report, error) {
	if !choiceShape(raw) {
		return raw, &g.Report{
			Action:      g.ActionRetry,
			Disposition: g.DispositionRetryableCorrection,
			Code:        "CHOICE_SHAPE",
		}, nil
	}
	return raw, nil, nil
}

func choiceShape(raw string) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &fields) != nil || fields == nil {
		return false
	}
	for key, v := range fields {
		switch key {
		case "slot_ref":
			var ref string
			if json.Unmarshal(v, &ref) != nil || strings.TrimSpace(ref) == "" {
				return false
			}
		case "more":
			if string(v) != "true" {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Independent byte budget on the actual outbound representation.
func choiceWire(_ context.Context, canonical string) (string, *g.Report, error) {
	const maxWire = 64
	if len(canonical) > maxWire {
		return canonical, &g.Report{Action: g.ActionBlock, Code: "CHOICE_SIZE"}, nil
	}
	return canonical, nil, nil
}

func choiceArgs() *g.ArgsPipeline[choice] {
	raw := g.MustNewPipeline(g.WithSequential(g.ValidatorFunc[string](exactChoice)))
	final := g.MustNewPipeline(g.WithSequential(g.ValidatorFunc[string](choiceWire)))
	return g.MustCompileArgs[choice](raw, g.WithArgsFinalGuard[choice](final))
}

// These immutable facts stand in for the service's current authorization
// and offer. A concurrent service must check them atomically with the action.
type offer struct {
	current    string
	authorized bool
}

func selectOffer(ctx context.Context, raw string, fresh func() offer, handle func(choice)) error {
	checked, err := choiceArgs().Validate(ctx, nil, raw)
	if err != nil {
		return err
	}
	if checked.Decision.Disposition != g.DispositionNone {
		return g.ErrBlocked
	}
	now := fresh()
	if !now.authorized || strings.TrimSpace(now.current) == "" ||
		(!checked.Value.More && now.current != checked.Value.SlotRef) {
		return g.ErrBlocked
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	handle(checked.Value)
	return nil
}
