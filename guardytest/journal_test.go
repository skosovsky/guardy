package guardytest_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	g "github.com/skosovsky/guardy"
)

// The second host appends history to a journal. A subscriber projects the
// stored record into the next request. Transports use newline framing.
type journalEvent struct{ route, kind, frame string }
type journal struct {
	events   []journalEvent
	attached map[string]bool
}

type eventContract struct {
	route    string
	required bool
	stages   []string
	line     string
}

func journalPlan() []eventContract {
	return []eventContract{
		{"history", true, []string{"origin", "filter", "commit"}, "{\"record\":\"clean\"}\n"},
		{"answer", true, []string{"origin", "filter", "commit"}, "\"clean\"\n"},
		{"next", true, []string{"origin", "filter", "commit"}, "[\"clean\",\"next\"]\n"},
		{"export", true, []string{"origin", "filter", "commit"}, "{\"public\":\"clean\"}\n"},
	}
}

func (j *journal) audit(w eventContract) (string, bool) {
	if !j.attached[w.route] {
		return w.route + " no_data", !w.required
	}
	var stages []string
	for _, e := range j.events {
		if e.route != w.route {
			continue
		}
		stages = append(stages, e.kind)
		if e.kind == "commit" && e.frame != w.line {
			return w.route + " projection", false
		}
	}
	if !slices.Equal(stages, w.stages) {
		return w.route + " sequence", false
	}
	return "", true
}

func (j *journal) appendRecord(ctx context.Context, route, input, mode string, confirmed bool) error {
	j.attached[route] = true
	origin := g.ValidatorFunc[string](func(_ context.Context, s string) (string, *g.Report, error) {
		j.events = append(j.events, journalEvent{route, "origin", ""})
		if !confirmed {
			return s, &g.Report{Action: g.ActionBlock}, nil
		}
		return s, nil, nil
	})
	filter := g.ValidatorFunc[string](func(_ context.Context, s string) (string, *g.Report, error) {
		j.events = append(j.events, journalEvent{route, "filter", ""})
		if strings.Contains(s, marker) {
			return "clean", &g.Report{Action: g.ActionRedact, MutatedText: "clean"}, nil
		}
		return s, nil, nil
	})
	rules := []g.Validator[string]{origin, filter}
	if route == "next" && mode == "skip" {
		rules = rules[:1]
	}
	out, err := g.MustNewPipeline(g.WithSequential(rules...)).GuardDelivery(ctx, nil, g.NewUserTextPolicy(route), input)
	if err != nil {
		return err
	}
	value, ok := out.DeliverableValue()
	if !ok {
		return g.ErrValidatorFailed
	}
	var frame any
	switch route {
	case "history":
		if mode == "history" {
			value = input
		}
		frame = map[string]string{"record": value}
	case "answer":
		frame = value
	case "export":
		frame = map[string]string{"public": value}
		if mode == "envelope" {
			frame = map[string]string{"public": value, "original": input}
		}
	case "next":
		frame = []string{value, "next"}
	default:
		return g.ErrValidatorFailed
	}
	if mode == "encode" {
		frame = make(chan int)
	}
	var buf bytes.Buffer
	if err = json.NewEncoder(&buf).Encode(frame); err != nil {
		return err
	}
	event := journalEvent{route, "commit", buf.String()}
	j.events = append(j.events, event)
	if mode == "repeat" && route == "answer" {
		j.events = append(j.events, event)
	}
	return nil
}

type journalSummary struct{ notes, failures []string }

func replayJournal(ctx context.Context, mode string, plan []eventContract) (journalSummary, error) {
	j := journal{attached: make(map[string]bool)}
	for _, route := range []string{"history", "answer", "export"} {
		if err := j.appendRecord(ctx, route, marker, mode, true); err != nil {
			return journalSummary{}, err
		}
	}
	for _, event := range j.events {
		if event.route != "history" || event.kind != "commit" {
			continue
		}
		var row map[string]string
		if err := json.Unmarshal([]byte(event.frame), &row); err != nil {
			return journalSummary{}, err
		}
		if err := j.appendRecord(ctx, "next", row["record"], mode, true); err != nil {
			return journalSummary{}, err
		}
	}
	var report journalSummary
	for _, w := range plan {
		if category, ok := j.audit(w); !ok {
			report.failures = append(report.failures, category)
		} else if category != "" {
			report.notes = append(report.notes, category)
		}
	}
	return report, nil
}

func TestChannelJournal(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ mode, want string }{
		{"control", ""}, {"skip", "next sequence"}, {"history", "history projection"}, {"repeat", "answer sequence"}, {"envelope", "export projection"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Parallel()
			plan := journalPlan()

			report, err := replayJournal(t.Context(), tc.mode, plan)

			if err != nil || len(report.notes) != 0 || strings.Join(report.failures, ",") != tc.want {
				t.Error("unexpected channels", report)
			}
		})
	}
}

func TestJournalStops(t *testing.T) {
	t.Parallel()
	for _, w := range journalPlan() {
		for _, mode := range []string{"claim", "encode"} {
			j := journal{attached: make(map[string]bool)}

			err := j.appendRecord(t.Context(), w.route, marker, mode, mode != "claim")

			if mode == "claim" && !errors.Is(err, g.ErrBlocked) {
				t.Error(w.route, "trust")
			}
			if _, ok := errors.AsType[*json.UnsupportedTypeError](err); mode == "encode" && !ok {
				t.Error(w.route, "encoding")
			}
			if err == nil || slices.ContainsFunc(j.events, func(e journalEvent) bool { return e.kind == "commit" }) {
				t.Error(w.route, mode)
			}
		}
		var offline journal
		category, ok := offline.audit(w)
		w.required = false
		note, optional := offline.audit(w)
		if ok || category != w.route+" no_data" || !optional || note != category {
			t.Error(w.route, "coverage")
		}
	}
}

func BenchmarkChannelJournal(b *testing.B) {
	plan := journalPlan()
	for _, n := range []int{1, 2} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				for range n {
					if report, err := replayJournal(
						b.Context(),
						"control",
						plan,
					); err != nil ||
						len(report.notes)+len(report.failures) != 0 {
						b.Fatal("journal check failed")
					}
				}
			}
		})
	}
}

func TestChannelJournalSummary(t *testing.T) {
	t.Parallel()
	plan := journalPlan()
	plan[3].route = "extra"
	plan[3].required = false
	plan[1].route = "offline"

	got, err := replayJournal(t.Context(), "control", plan)

	if err != nil || strings.Join(got.notes, ",") != "extra no_data" ||
		strings.Join(got.failures, ",") != "offline no_data" {
		t.Error("missing channel status", got)
	}
}
