package main

import (
	"context"
	"encoding/json"
	"strings"

	g "github.com/skosovsky/guardy"
)

const (
	category = "synthetic_match"
	sample   = "SYNTHETIC-FLAG"
)

type finding struct{ matched, known bool }

type detector func(context.Context, string) (finding, error)

// The host supplies its own catalog. This stub only recognizes a test literal.
func syntheticDetector(_ context.Context, s string) (finding, error) {
	known := strings.Contains(s, "known:"+sample)
	return finding{matched: !known && strings.Contains(s, sample), known: known}, nil
}

func externalRule(scan detector) g.ValidatorFunc[string] {
	return func(ctx context.Context, s string) (string, *g.Report, error) {
		hit, err := scan(ctx, s)
		if err != nil {
			return "", nil, err
		}
		if hit.matched || hit.known {
			return "", &g.Report{Action: g.ActionBlock, Code: category}, nil
		}
		return s, nil, nil
	}
}

// The returned decision and error stay inside the application. Only the
// encoded bytes cross the export boundary.
func checkedExport(ctx context.Context, scan detector, input string) ([]byte, g.Decision, error) {
	p := g.MustNewPipeline(g.WithSequential(externalRule(scan)))
	out, err := p.GuardDelivery(ctx, nil, g.NewUserTextPolicy("export"), input)
	if err != nil {
		if out.Decision.IsTerminal() && out.Decision.Code == category {
			code, encodeErr := json.Marshal(struct {
				Code string `json:"code"`
			}{category})
			if encodeErr != nil {
				return nil, out.Decision, encodeErr
			}
			return code, out.Decision, err
		}
		return nil, out.Decision, err
	}
	projection, ok := out.Projection()
	if !ok {
		return nil, out.Decision, g.ErrValidatorFailed
	}
	b, err := json.Marshal(projection)
	return b, out.Decision, err
}
