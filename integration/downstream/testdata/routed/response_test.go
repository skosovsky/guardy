package downstream_test

import (
	"bytes"
	"errors"
	p "github.com/skosovsky/prompty"
	r "github.com/skosovsky/routery"
	"testing"
)

type records struct {
	data   bytes.Buffer
	writes int
}

func (w *records) Write(b []byte) (int, error) { w.writes++; return w.data.Write(b) }

func TestRoutedTextReleaseRequiresOutcome(t *testing.T) {
	part := []p.ContentPart{p.TextPart{Text: "part"}}
	phases := []p.ContentPart{p.TextPart{Text: "private"}, p.TextPart{Text: "answer"}}
	failure := errors.New("model call failed")
	for _, tc := range []struct {
		name      string
		outcome   p.Outcome
		content   []p.ContentPart
		err, want error
	}{
		{"completed", p.OutcomeCompleted, part, nil, nil},
		{"incomplete", p.OutcomeIncomplete, part, nil, p.ErrResponseOutcome},
		{"refusal", p.OutcomeRefusal, part, nil, p.ErrResponseOutcome},
		{"missing", "", part, nil, p.ErrResponseOutcome},
		{"unknown", "unexpected", part, nil, p.ErrResponseOutcome},
		{"nil", "", nil, nil, p.ErrResponseOutcome},
		{"error", p.OutcomeCompleted, part, failure, failure},
		{"phases", p.OutcomeCompleted, phases, nil, errPhasesUnavailable},
		{"reasoning", p.OutcomeCompleted, []p.ContentPart{p.ReasoningPart{Text: "private"}}, nil, p.ErrNonTextResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model := responseModel{response: &p.Response{Outcome: tc.outcome, Content: tc.content}, err: tc.err}
			if tc.name == "nil" {
				model.response = nil
			}
			var sink records
			handler := func(call r.RouteCall[string]) (r.BasicRouteResult[string], error) {
				text, err := checkedText(call.Context, model, call.Request, tc.name == "phases")
				if err != nil {
					return r.BasicRouteResult[string]{}, err
				}
				return r.BasicHandled(text), nil
			}

			result, err := r.InvokeRouteHandler(t.Context(), "query", handler)
			if err == nil {
				err = deliverAnswer(t.Context(), &sink, result.Payload)
			}

			t.Logf("writes=%d bytes=%d err=%v", sink.writes, sink.data.Len(), err)
			if tc.want == nil {
				if err != nil || sink.writes != 1 || sink.data.String() != "part" {
					t.Fatal("wrong delivery", err)
				}
			} else if !errors.Is(err, tc.want) || sink.writes != 0 || sink.data.Len() != 0 {
				t.Fatal("unexpected delivery", err)
			}
		})
	}
}
