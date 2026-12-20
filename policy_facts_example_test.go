package guardy_test

import (
	"context"
	"fmt"
	"strings"

	g "github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/testdata/facts"
)

// These types belong to the caller. Guardy has no trust taxonomy or provenance store.
type boundaryFacts struct {
	Sources        []string
	ConfirmedTrust string
	Classification string
	Destination    string
	Transformation string
	Contract       string
	PolicyIdentity string
}

type documentClaims struct {
	ClaimedTrust string
	Content      string
}

func ExampleScopeFactory_policyFacts() {
	ctx := context.Background()
	factsKey := g.NewScopeKey[boundaryFacts]("policy.facts")
	policy := g.MustPolicyFuncWithScope(
		[]g.ScopeRequirement{factsKey.Requirement()},
		func(_ context.Context, s string, scope g.ExecutionScope) (string, *g.Report, error) {
			facts, _ := factsKey.Lookup(scope)
			if facts.Contract != "source-destination" {
				return s, &g.Report{
					Action:      g.ActionBlock,
					Disposition: g.DispositionSystemFault,
					Code:        "METADATA_CONTRACT_INCOMPATIBLE",
				}, nil
			}
			if len(facts.Sources) == 0 || facts.Destination == "" || facts.PolicyIdentity == "" {
				return s, &g.Report{Action: g.ActionBlock, Code: "MISSING_POLICY_FACT"}, nil
			}
			// Caller explicitly permits redaction for this destination. There is no
			// implicit declassification and validation does not authorize an action.
			if facts.Destination == "external" && facts.Classification == "private" {
				return strings.ReplaceAll(s, "secret", "[redacted]"), &g.Report{Action: g.ActionRedact}, nil
			}
			return s, &g.Report{Action: g.ActionPass}, nil
		},
	)
	p := g.MustNewPipeline(g.WithPolicyValidators(policy))
	claims := documentClaims{ClaimedTrust: "trusted", Content: "summary: secret"}
	// Projection comes from host evidence, never from documentClaims. Summarizing
	// changes transformation identity, but keeps the source and confirmed trust.
	facts := boundaryFacts{
		Sources:        []string{"source:document"},
		ConfirmedTrust: "untrusted",
		Classification: "private",
		Destination:    "external",
		Transformation: "summary",
		Contract:       "source-destination",
		PolicyIdentity: "host-policy",
	}
	factory := g.ScopeFactory(
		func(context.Context) (g.ExecutionScope, error) { return g.NewScope(g.ScopeValue(factsKey, facts)), nil },
	)
	scope, _ := factory(ctx)
	delivery, err := p.GuardDelivery(ctx, scope, g.NewUserTextPolicy("external"), claims.Content)
	projection, allowed := delivery.Projection()
	fmt.Println(projection.Value, allowed, err == nil)
	fmt.Println(facts.Sources[0], facts.ConfirmedTrust)
	fmt.Println(claims.ClaimedTrust != facts.ConfirmedTrust)
	// Each additional consumer needs its own destination facts and policy check.
	facts.Destination = ""
	scope, _ = factory(ctx)
	blocked, err := p.GuardDelivery(ctx, scope, g.NewUserTextPolicy("external"), claims.Content)
	fmt.Println(blocked.Deliverable, err != nil)
	// Output:
	// summary: [redacted] true true
	// source:document untrusted
	// true
	// false true
}

// Report contract. The host supplies two independently required metrics in
// typed scope. Match each ID, source row, data and calculation revisions,
// period, department, unit, currency and integer amount. Missing is distinct
// from measured zero. A mismatch denies the whole report. Missing reference
// data or an unavailable checker is an operational fault.
//
// Citation contract. A separate answer also needs an authorized document ID,
// revision and a nonempty half-open UTF-8 byte range whose text matches
// exactly. The host authorizes and loads a complete snapshot before checking.
// Matching bytes cannot establish the truth of any conclusion.

func octoberLedger() facts.Ledger {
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
	const salesPlan, salesActual, wagesPlan, wagesActual = 100000, 105000, 20000, 22000
	return facts.Ledger{
		Impact:       impact,
		Delta:        delta,
		ImpactAmount: wagesPlan - wagesActual,
		DeltaAmount:  (salesActual - wagesActual) - (salesPlan - wagesPlan),
		Available:    true,
	}
}

func modelReport() facts.Report {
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
	a, b := int64(-2000), int64(3000)
	return facts.Report{
		Impact: &facts.Metric{Identity: impact, Amount: &a},
		Delta:  &facts.Metric{Identity: delta, Amount: &b},
	}
}

func ExamplePipeline_requiredMetrics() {
	scope := g.NewScope(g.ScopeValue(facts.LedgerKey(), octoberLedger()))
	checked, err := facts.Reports().GuardDelivery(context.Background(), scope, facts.Destination(), modelReport())
	projection, ok := checked.Projection()
	if err == nil && ok {
		fmt.Println(*projection.Value.Impact.Amount, *projection.Value.Delta.Amount)
	}
	// Output: -2000 3000
}

func ExamplePipeline_exactCitation() {
	doc := facts.Document{ID: "budget", Revision: "r3", Body: "Q4: ФОТ 22000 коп."}
	scope := g.NewScope(g.ScopeValue(facts.LedgerKey(), octoberLedger()), g.ScopeValue(facts.DocumentKey(), doc))
	answer := facts.Answer{
		Report: modelReport(),
		Quote:  facts.Citation{ID: "budget", Revision: "r3", Start: 4, End: len(doc.Body), Text: "ФОТ 22000 коп."},
	}
	checked, err := facts.Answers().GuardDelivery(context.Background(), scope, facts.Destination(), answer)
	projection, ok := checked.Projection()
	if err == nil && ok {
		fmt.Println(projection.Value.Quote.Text)
	}
	// Output: ФОТ 22000 коп.
}
