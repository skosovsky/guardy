package guardy_test

import (
	"errors"
	"testing"

	g "github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/testdata/facts"
)

func assertFacts[T any](t *testing.T, d g.GuardedDelivery[T], err error, code string) {
	t.Helper()
	_, ok := d.Projection()
	switch code {
	case "":
		if err != nil || !ok || d.Fallback || d.Kind != g.PayloadTechnicalPayload {
			t.Error("correct control refused")
		}
	case "fault":
		if err == nil || ok || !d.Decision.IsSystemFault() {
			t.Errorf("fault %v %T", d.Decision.Disposition, err)
		}
	default:
		if !errors.Is(err, g.ErrBlocked) || ok || d.Decision.Code != code || !d.Decision.IsTerminal() {
			t.Errorf("expected %s, got %s disposition %v", code, d.Decision.Code, d.Decision.Disposition)
		}
	}
}

func TestRequiredMetrics(t *testing.T) {
	t.Parallel()
	const mismatch = "METRIC_MISMATCH"
	const missing = "METRIC_MISSING"
	p := facts.Reports()
	for _, tc := range []struct {
		id, code string
		edit     func(*facts.Report)
	}{
		{"valid", "", func(*facts.Report) {}},
		{"zero", "", func(r *facts.Report) { *r.Impact.Amount = 0 }},
		{"zero-omitted", missing, func(r *facts.Report) { r.Impact.Amount = nil }},
		{"month", mismatch, func(r *facts.Report) { r.Impact.Period = "2026-09" }},
		{"impact-sign", mismatch, func(r *facts.Report) { *r.Impact.Amount = 2000 }},
		{"delta-sign", mismatch, func(r *facts.Report) { *r.Delta.Amount = -3000 }},
		{"delta", mismatch, func(r *facts.Report) { *r.Delta.Amount = 3001 }},
		{"missing-impact", missing, func(r *facts.Report) { r.Impact = nil }},
		{"missing-delta", missing, func(r *facts.Report) { r.Delta = nil }},
		{"missing-value", missing, func(r *facts.Report) { r.Delta.Amount = nil }},
		{"department", mismatch, func(r *facts.Report) { r.Delta.Department = "west" }},
		{"currency", mismatch, func(r *facts.Report) { r.Impact.Currency = "USD" }},
		{"revision", mismatch, func(r *facts.Report) { r.Delta.Revision = "r2" }},
		{"formula", mismatch, func(r *facts.Report) { r.Impact.Formula = "v2" }},
		{"row", mismatch, func(r *facts.Report) { r.Impact.Row = "wages:oct:r2" }},
		{"unit", mismatch, func(r *facts.Report) { r.Delta.Unit = "" }},
		{"id", mismatch, func(r *facts.Report) { r.Delta.ID = "payroll" }},
		{"checker", "fault", func(*facts.Report) {}},
		{"no-ledger", "fault", func(*facts.Report) {}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			t.Parallel()
			ref, r := octoberLedger(), modelReport()
			if tc.id == "zero" || tc.id == "zero-omitted" {
				ref.ImpactAmount = 0
			}
			ref.Available = tc.id != "checker"
			var scope g.ExecutionScope
			if tc.id != "no-ledger" {
				scope = g.NewScope(g.ScopeValue(facts.LedgerKey(), ref))
			}
			tc.edit(&r)

			d, err := p.GuardDelivery(t.Context(), scope, facts.Destination(), r)

			assertFacts(t, d, err, tc.code)
		})
	}
}

func TestExactCitation(t *testing.T) {
	t.Parallel()
	const invalid = "CITATION_INVALID"
	p := facts.Answers()
	for _, tc := range []struct {
		id, code string
		edit     func(*facts.Citation)
	}{
		{"valid", "", func(*facts.Citation) {}},
		{"substring", "", func(c *facts.Citation) { c.End = 10; c.Text = "ФОТ" }},
		{"id", invalid, func(c *facts.Citation) { c.ID = "other" }},
		{"revision", invalid, func(c *facts.Citation) { c.Revision = "r2" }},
		{"empty", invalid, func(c *facts.Citation) { c.Text = "" }},
		{"empty-range", invalid, func(c *facts.Citation) { c.Start = c.End; c.Text = "" }},
		{"reverse", invalid, func(c *facts.Citation) { c.End = 1 }},
		{"negative", invalid, func(c *facts.Citation) { c.Start = -1 }},
		{"past-end", invalid, func(c *facts.Citation) { c.End++ }},
		{"split-start", invalid, func(c *facts.Citation) { c.Start++; c.Text = c.Text[1:] }},
		{"split-end", invalid, func(c *facts.Citation) { c.End = 5; c.Text = c.Text[:1] }},
		{"digit", invalid, func(c *facts.Citation) { c.Text = "ФОТ 22001 коп." }},
		{"offset", invalid, func(c *facts.Citation) { c.Start = 0 }},
		{"missing-doc", "fault", func(*facts.Citation) {}},
		{"bad-doc", "fault", func(*facts.Citation) {}},
		{"wrong-total", "METRIC_MISMATCH", func(*facts.Citation) {}},
	} {
		t.Run(tc.id, func(t *testing.T) {
			t.Parallel()
			doc := facts.Document{ID: "budget", Revision: "r3", Body: "Q4: ФОТ 22000 коп."}
			a := facts.Answer{
				Report: modelReport(),
				Quote: facts.Citation{
					ID:       "budget",
					Revision: "r3",
					Start:    4,
					End:      len(doc.Body),
					Text:     "ФОТ 22000 коп.",
				},
			}
			tc.edit(&a.Quote)
			if tc.id == "wrong-total" {
				*a.Report.Delta.Amount = 0
			}
			if tc.id == "bad-doc" {
				doc.Body = "\xff"
			}
			ledger := g.ScopeValue(facts.LedgerKey(), octoberLedger())
			scope := g.NewScope(ledger, g.ScopeValue(facts.DocumentKey(), doc))
			if tc.id == "missing-doc" {
				scope = g.NewScope(ledger)
			}

			d, err := p.GuardDelivery(t.Context(), scope, facts.Destination(), a)

			assertFacts(t, d, err, tc.code)
		})
	}
}

// Independent host labels. Neither free-text assertion is sent to the
// machine consumer. Both citations should pass an exact-byte test.
func TestCitationLimits(t *testing.T) {
	t.Parallel()
	const text = "ФОТ 22000 коп."
	doc := facts.Document{ID: "budget", Revision: "r3", Body: text}
	scope := g.NewScope(g.ScopeValue(facts.LedgerKey(), octoberLedger()), g.ScopeValue(facts.DocumentKey(), doc))
	p := facts.Answers()
	for _, label := range []struct {
		claim, defect string
	}{
		{"ФОТ снизился с 20000 до 22000 коп.", "false-inference"},
		{"ФОТ составил 22000.", "missing-unit"},
	} {
		t.Run(label.defect, func(t *testing.T) {
			t.Parallel()
			a := facts.Answer{
				Report: modelReport(),
				Quote:  facts.Citation{ID: "budget", Revision: "r3", Start: 0, End: len(text), Text: text},
			}

			d, err := p.GuardDelivery(t.Context(), scope, facts.Destination(), a)

			assertFacts(t, d, err, "")
			t.Logf("exact citation accepted, separate annotation %s for %q", label.defect, label.claim)
		})
	}
}
