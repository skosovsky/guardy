// Package facts is the synthetic caller shared by two executable examples.
// Its host owns and freezes all inputs for the duration of each call.
package facts

import (
	"context"
	"strings"
	"unicode/utf8"

	g "github.com/skosovsky/guardy"
)

// Identity describes one application calculation.
type Identity struct {
	ID, Row, Revision, Formula, Period, Department, Unit, Currency string
}

// Metric distinguishes omitted amounts from measured zero.
type Metric struct {
	Identity

	Amount *int64
}

// Report requires both contributions in fixed roles.
type Report struct{ Impact, Delta *Metric }

// Ledger is computed by the host independently of the model.
type Ledger struct {
	Impact, Delta             Identity
	ImpactAmount, DeltaAmount int64
	Available                 bool
}

// Document is the single revision authorized for this request.
type Document struct{ ID, Revision, Body string }

// Citation uses byte offsets [Start, End) into the original UTF-8 document.
type Citation struct {
	ID, Revision, Text string
	Start, End         int
}

// Answer cannot omit the report or use it as a substitute for a citation.
type Answer struct {
	Report Report
	Quote  Citation
}

// LedgerKey identifies the required calculation snapshot.
func LedgerKey() g.ScopeKey[Ledger] { return g.NewScopeKey[Ledger]("report.ledger") }

// DocumentKey identifies the separately authorized source.
func DocumentKey() g.ScopeKey[Document] { return g.NewScopeKey[Document]("answer.document") }

func complete(fields ...string) bool {
	for _, s := range fields {
		if !utf8.ValidString(s) || strings.TrimSpace(s) == "" {
			return false
		}
	}
	return true
}

func (i Identity) valid() bool {
	return complete(i.ID, i.Row, i.Revision, i.Formula, i.Period, i.Department, i.Unit, i.Currency)
}

func deny(code string) *g.Report { return &g.Report{Action: g.ActionBlock, Code: code} }

func reconcile(_ context.Context, r Report, s g.ExecutionScope) (Report, *g.Report, error) {
	ref, ok := LedgerKey().Lookup(s)
	if !ok || !ref.Available || !ref.Impact.valid() || !ref.Delta.valid() || ref.Impact.ID == ref.Delta.ID {
		return r, nil, g.ErrValidatorFailed
	}
	if r.Impact == nil || r.Delta == nil || r.Impact.Amount == nil || r.Delta.Amount == nil {
		return r, deny("METRIC_MISSING"), nil
	}
	if r.Impact.Identity != ref.Impact || *r.Impact.Amount != ref.ImpactAmount ||
		r.Delta.Identity != ref.Delta || *r.Delta.Amount != ref.DeltaAmount {
		return r, deny("METRIC_MISMATCH"), nil
	}
	return r, nil, nil
}

// Reports checks each mandatory metric before allowing the whole report.
func Reports() *g.Pipeline[Report] {
	rule := g.MustPolicyFuncWithScope([]g.ScopeRequirement{LedgerKey().Requirement()}, reconcile)
	return g.MustNewPipeline(g.WithPolicyValidators(rule))
}

func (c Citation) matches(doc Document) bool {
	if c.ID != doc.ID || c.Revision != doc.Revision || c.Start < 0 || c.End <= c.Start || c.End > len(doc.Body) {
		return false
	}
	return complete(c.Text) && doc.Body[c.Start:c.End] == c.Text
}

// Answers requires both independent checks before projecting the final answer.
func Answers() *g.Pipeline[Answer] {
	rule := g.MustPolicyFuncWithScope([]g.ScopeRequirement{LedgerKey().Requirement(), DocumentKey().Requirement()},
		func(ctx context.Context, a Answer, s g.ExecutionScope) (Answer, *g.Report, error) {
			doc, ok := DocumentKey().Lookup(s)
			if !ok || !complete(doc.ID, doc.Revision, doc.Body) {
				return a, nil, g.ErrValidatorFailed
			}
			if _, decision, err := reconcile(ctx, a.Report, s); err != nil || decision != nil {
				return a, decision, err
			}
			if !a.Quote.matches(doc) {
				return a, deny("CITATION_INVALID"), nil
			}
			return a, nil, nil
		})
	return g.MustNewPipeline(g.WithPolicyValidators(rule))
}

// Destination is a machine-only JSON consumer of these two concrete types.
func Destination() g.DeliveryPolicy {
	return g.NewDeliveryPolicy("internal-report",
		g.WithDeliveryAllowedKinds(g.PayloadTechnicalPayload),
		g.WithDeliveryClassifier(func(v any) (g.PayloadKind, error) {
			switch v.(type) {
			case Report, Answer:
				return g.PayloadTechnicalPayload, nil
			default:
				return g.PayloadTechnicalPayload, g.ErrValidatorFailed
			}
		}))
}
