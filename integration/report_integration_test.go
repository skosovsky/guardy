//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"

	g "github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/testdata/facts"
)

// One authorized sheet. An empty second header is covered by the first
// cell's two-column merge. Values in both columns are integer kopecks.
type sheet struct {
	id, revision string
	header       [2]string
	span         int
	sales, wages [2]*int64
}

func octoberSheet(revision string, actual *int64) sheet {
	plan, sales, wages := int64(100000), int64(105000), int64(20000)
	return sheet{id: "budget", revision: revision, header: [2]string{"2026-10", ""}, span: 2,
		sales: [2]*int64{&plan, &sales}, wages: [2]*int64{&wages, actual}}
}

func (s sheet) prepare(period string) (facts.Ledger, facts.Document, bool) {
	if s.id != "budget" || s.revision != "r3" || s.span != len(s.header) || s.header != [2]string{period, ""} ||
		s.sales[0] == nil || s.sales[1] == nil || s.wages[0] == nil || s.wages[1] == nil {
		return facts.Ledger{}, facts.Document{}, false
	}
	i := facts.Identity{
		ID:         "payroll",
		Row:        "wages:oct:" + s.revision,
		Revision:   s.revision,
		Formula:    "v1",
		Period:     s.header[0],
		Department: "north",
		Unit:       "kopeck",
		Currency:   "RUB",
	}
	d := i
	d.ID = "profit"
	impact := *s.wages[0] - *s.wages[1]
	l := facts.Ledger{
		Impact:       i,
		Delta:        d,
		ImpactAmount: impact,
		DeltaAmount:  *s.sales[1] - *s.sales[0] + impact,
		Available:    true,
	}
	doc := facts.Document{ID: s.id, Revision: s.revision, Body: fmt.Sprintf("Q4: ФОТ %d коп.", *s.wages[1])}
	return l, doc, true
}

func syntheticAnswer() facts.Answer {
	impact := facts.Identity{
		ID:         "payroll",
		Row:        "wages:oct:r3",
		Revision:   "r3",
		Formula:    "v1",
		Period:     "2026-10",
		Department: "north",
		Unit:       "kopeck",
		Currency:   "RUB",
	}
	delta := impact
	delta.ID = "profit"
	x, y := int64(-2000), int64(3000)
	return facts.Answer{
		Report: facts.Report{
			Impact: &facts.Metric{Identity: impact, Amount: &x},
			Delta:  &facts.Metric{Identity: delta, Amount: &y},
		},
		Quote: facts.Citation{
			ID:       "budget",
			Revision: "r3",
			Start:    4,
			End:      len("Q4: ФОТ 22000 коп."),
			Text:     "ФОТ 22000 коп.",
		},
	}
}

// The host serializes attempts for one request. The retrieval and audit
// functions stand in for ragy and evaly. Only the host publishes.
type reportSession struct {
	load        func(id, revision string) (sheet, bool)
	record      func(outcome string)
	published   []string
	projections int
}

func (h *reportSession) attempt(ctx context.Context, period string, answer *facts.Answer) {
	switch {
	case period != "2026-10":
		h.record("clarify")
	case len(h.published) > 0:
		h.record("repeat")
	case answer == nil:
		h.record("refusal")
	default:
		h.record(h.check(ctx, period, *answer))
	}
}

func (h *reportSession) check(ctx context.Context, period string, a facts.Answer) string {
	s, ok := h.load("budget", "r3")
	if !ok {
		return "absent"
	}
	ref, doc, complete := s.prepare(period)
	if !complete {
		return "incomplete"
	}
	scope := g.NewScope(g.ScopeValue(facts.LedgerKey(), ref), g.ScopeValue(facts.DocumentKey(), doc))
	out, err := facts.Answers().GuardDelivery(ctx, scope, facts.Destination(), a)
	if err != nil {
		if out.Decision.IsTerminal() {
			return "denied"
		}
		return "fault"
	}
	h.projections++
	projection, allowed := out.Projection()
	if !allowed || projection.Channel != "internal-report" || projection.Fallback {
		return "fault"
	}
	wire, err := json.Marshal(projection)
	if err != nil || ctx.Err() != nil {
		return "fault"
	}
	h.published = append(h.published, string(wire))
	return "published"
}

func TestIntegrationVerifiedReport(t *testing.T) {
	t.Parallel()
	old, current := int64(21000), int64(22000)
	revisions := map[string]sheet{"r2": octoberSheet("r2", &old)}
	var audit []string
	loads := 0
	h := reportSession{
		load: func(id, revision string) (sheet, bool) {
			loads++
			s, ok := revisions[revision]
			return s, ok && s.id == id
		},
		record: func(outcome string) { audit = append(audit, outcome) },
	}
	good := syntheticAnswer()
	altered := good
	altered.Quote.Revision = "r2"
	missing := syntheticAnswer()
	missing.Report.Delta.Amount = nil
	const oct = "2026-10"
	ctx := t.Context()

	h.attempt(ctx, "", &good)
	h.attempt(ctx, oct, &good)
	revisions["r3"] = octoberSheet("r3", nil)
	h.attempt(ctx, oct, &good)
	revisions["r3"] = octoberSheet("r3", &current)
	h.attempt(ctx, oct, nil)
	h.attempt(ctx, oct, &missing)
	h.attempt(ctx, oct, &altered)
	stop, cancel := context.WithCancel(ctx)
	cancel()
	h.attempt(stop, oct, &good)
	if len(h.published) != 0 || h.projections != 0 {
		t.Fatal("early publication")
	}

	h.attempt(ctx, oct, &good)
	h.attempt(ctx, oct, &good)

	want := []string{"clarify", "absent", "incomplete", "refusal", "denied", "denied", "fault", "published", "repeat"}
	if !slices.Equal(audit, want) || loads != 6 || h.projections != 1 || len(h.published) != 1 {
		t.Fatalf("audit %v loads %d projections %d publications %d", audit, loads, h.projections, len(h.published))
	}
	var got g.DeliveryProjection[facts.Answer]
	if json.Unmarshal([]byte(h.published[0]), &got) != nil || got.Channel != "internal-report" || got.Fallback ||
		!reflect.DeepEqual(got.Value, syntheticAnswer()) {
		t.Error("wrong final document")
	}
	t.Logf("audit %v loads %d projections %d publications %d", audit, loads, h.projections, len(h.published))
}

func TestIntegrationReportSources(t *testing.T) {
	t.Parallel()
	actual := int64(22000)
	for _, edit := range []func(*sheet){
		func(s *sheet) { s.revision = "r2" },
		func(s *sheet) { s.id = "other" },
		func(s *sheet) { s.header[0] = "2026-09" },
		func(s *sheet) { s.span = 1 },
		func(s *sheet) { s.sales[0] = nil },
	} {
		s := octoberSheet("r3", &actual)
		edit(&s)

		_, _, ok := s.prepare("2026-10")

		if ok {
			t.Error("unexpected source")
		}
	}
}
