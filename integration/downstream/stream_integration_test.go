//go:build integration

//nolint:cyclop // Conformance matrices deliberately cover independent outcomes in one package.
package downstream_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"iter"
	"testing"

	"github.com/skosovsky/prompty"

	g "github.com/skosovsky/guardy"
	d "github.com/skosovsky/guardy/integration/downstream"
)

//nolint:cyclop,gocognit,gocyclo // Outcome matrix asserts distinct real boundary failures and observable effects.
func TestIntegrationRealProducerWholeResponseMatrix(t *testing.T) {
	for _, mode := range []string{"completed", "incomplete", "refusal", "paused", "tool_calls", "unknown", "eof", "producer", "cancel", "observer", "finalizer"} {
		t.Run(mode, func(t *testing.T) {
			// Arrange.
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var sink bytes.Buffer
			cause := errors.New("private transport")
			var failure error
			outcome := prompty.Outcome(mode)
			if mode == "eof" {
				outcome = ""
			}
			if mode == "producer" {
				failure = cause
			}
			before := func() {
				if sink.Len() != 0 {
					t.Fatal("whole response escaped before terminal")
				}
				if mode == "cancel" {
					cancel()
				}
			}
			var opts []prompty.StreamOption
			if mode == "observer" {
				outcome = prompty.OutcomeCompleted
				opts = append(
					opts,
					prompty.WithStreamFrameObserver(
						func(context.Context, *prompty.ResponseChunk) error { return cause },
					),
				)
			}
			if mode == "finalizer" {
				outcome = prompty.OutcomeCompleted
				opts = append(
					opts,
					prompty.WithStreamFinalizer(func(context.Context, *prompty.Response) error { return cause }),
				)
			}
			stream := textStream(ctx, outcome, failure, before, opts...)
			// Act.
			result, err := d.ConsumeTextStream(ctx, stream, &sink, textConfig(g.ReleaseWholeResponse))
			// Assert.
			checkProducerCause(t, mode, err)
			want := d.TextRoute(mode)
			if mode == "unknown" || mode == "eof" || mode == "producer" || mode == "observer" || mode == "finalizer" {
				want = d.TextProducer
			}
			if mode == "cancel" {
				want = d.TextCanceled
			}
			if result.Route != want || !result.Outcome.Terminal {
				t.Fatalf("route=%s err=%v", result.Route, err)
			}
			if mode == "completed" {
				if err != nil || sink.String() != "safe" || result.Outcome.ReleasedBytes != 4 {
					t.Fatalf("completed: %q %v", sink.String(), err)
				}
			} else {
				if err == nil || sink.Len() != 0 || result.Outcome.ReleasedBytes != 0 {
					t.Fatalf("failed leaked: %q %v", sink.String(), err)
				}
			}
			if (mode == "producer" || mode == "observer" || mode == "finalizer") && !errors.Is(err, cause) {
				t.Fatal("producer cause lost")
			}
			if mode == "cancel" && !errors.Is(err, context.Canceled) {
				t.Fatal("cancellation lost")
			}
			// Act: the actual handle is single use.
			var repeat bytes.Buffer
			again, repeatErr := d.ConsumeTextStream(ctx, stream, &repeat, textConfig(g.ReleaseWholeResponse))
			// Assert.
			if !errors.Is(repeatErr, prompty.ErrStreamConsumed) || again.Route != d.TextProducer || repeat.Len() != 0 {
				t.Fatal("repeated consumption emitted")
			}
		})
	}
}

func TestIntegrationSinkFailuresAndProgressivePrefixes(t *testing.T) {
	for _, cause := range []error{nil, errors.New("sink failed"), context.Canceled} {
		// Arrange.
		sink := &shortSink{cause: cause}
		stream := textStream(context.Background(), prompty.OutcomeCompleted, nil, nil)
		// Act.
		result, err := d.ConsumeTextStream(context.Background(), stream, sink, textConfig(g.ReleaseWholeResponse))
		// Assert.
		want := cause
		if want == nil {
			want = io.ErrShortWrite
		}
		if result.Route != d.TextDelivery || !errors.Is(err, want) || result.Outcome.ReleasedBytes != 2 ||
			sink.calls != 1 ||
			sink.data.String() != "sa" {
			t.Fatalf("transport result=%+v err=%v calls=%d", result, err, sink.calls)
		}
	}
	// Arrange: explicit best-effort may release prior to unsuccessful terminal.
	var sink bytes.Buffer
	cfg := textConfig(g.ReleaseBestEffort)
	cfg.MaxUnitBytes = 6
	stream := textStream(context.Background(), prompty.OutcomeIncomplete, nil, nil)
	// Act.
	result, err := d.ConsumeTextStream(context.Background(), stream, &sink, cfg)
	// Assert.
	if result.Route != d.TextIncomplete || err == nil || sink.String() != "safe" || result.Outcome.ReleasedBytes != 4 {
		t.Fatalf("progressive: %q %+v %v", sink.String(), result, err)
	}
}

func TestIntegrationUnsupportedContentAndTerminalProcessor(t *testing.T) {
	// Arrange.
	stream := prompty.NewStream(
		context.Background(),
		prompty.StreamNative,
		func(context.Context) iter.Seq2[*prompty.ResponseChunk, error] {
			return func(yield func(*prompty.ResponseChunk, error) bool) {
				yield(
					&prompty.ResponseChunk{
						Kind:     prompty.StreamDelta,
						Identity: prompty.StreamIdentity{PartIDs: []string{"reasoning"}},
						Content:  []prompty.ContentPart{prompty.ReasoningPart{Text: "private"}},
					},
					nil,
				)
			}
		},
	)
	var sink bytes.Buffer
	// Act.
	result, err := d.ConsumeTextStream(context.Background(), stream, &sink, textConfig(g.ReleaseWholeResponse))
	// Assert.
	if result.Route != d.TextUnsupported || !errors.Is(err, prompty.ErrNonTextResponse) || sink.Len() != 0 {
		t.Fatal("expected unsupported content, typed cause and zero bytes", result, err)
	}
	// Arrange: repeated terminal calls cannot flush twice or accept new content.
	processor, err := g.CompileStream(&sink, textConfig(g.ReleaseWholeResponse))
	if err != nil {
		t.Fatal(err)
	}
	// Act.
	_, err = processor.Write([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	first, firstErr := processor.Complete(context.Background())
	second, secondErr := processor.Complete(context.Background())
	_, writeErr := processor.Write([]byte("late"))
	aborted, abortErr := processor.Abort(errors.New("late abort"))
	// Assert.
	if firstErr != nil || secondErr != nil || abortErr != nil || writeErr == nil || first != second ||
		second != aborted ||
		sink.String() != "safe" {
		t.Fatal("terminal was replayed")
	}
}

func TestIntegrationInvalidConfigurationClosesOwnedProducer(t *testing.T) {
	// Arrange.
	stream := textStream(context.Background(), prompty.OutcomeCompleted, nil, nil)
	var sink bytes.Buffer
	// Act.
	_, err := d.ConsumeTextStream(context.Background(), stream, &sink, g.StreamConfig{})
	// Assert.
	if err == nil || stream.Status().State != prompty.StreamCanceled || sink.Len() != 0 {
		t.Fatalf("invalid configuration leaked handle: status=%+v err=%v", stream.Status(), err)
	}
}

func checkProducerCause(t *testing.T, mode string, err error) {
	t.Helper()
	switch mode {
	case "incomplete", "refusal", "paused", "tool_calls":
		if !errors.Is(err, prompty.ErrResponseOutcome) {
			t.Fatal("outcome cause lost", err)
		}
	case "unknown", "eof":
		if !errors.Is(err, prompty.ErrStreamProtocol) {
			t.Fatal("protocol cause lost", err)
		}
	}
}

func TestIntegrationLateProducerError(t *testing.T) {
	t.Parallel()
	cause := errors.New("after finish")
	var sink bytes.Buffer
	reads := 0
	ctx := t.Context()
	stream := prompty.NewStream(
		ctx,
		prompty.StreamNative,
		func(context.Context) iter.Seq2[*prompty.ResponseChunk, error] {
			return func(yield func(*prompty.ResponseChunk, error) bool) {
				reads++
				if !yield(
					&prompty.ResponseChunk{
						Kind:     prompty.StreamFinish,
						Outcome:  prompty.OutcomeCompleted,
						Content:  []prompty.ContentPart{prompty.TextPart{Text: "secret"}},
						Identity: prompty.StreamIdentity{PartIDs: []string{"p"}},
					},
					nil,
				) {
					return
				}
				if sink.Len() != 0 {
					t.Fatal("premature delivery")
				}
				yield(nil, cause)
			}
		},
	)

	result, err := d.ConsumeTextStream(ctx, stream, &sink, textConfig(g.ReleaseWholeResponse))

	if reads != 1 || !errors.Is(err, cause) || result.Route != d.TextProducer || sink.Len() != 0 ||
		result.Outcome.ReleasedBytes != 0 {
		t.Fatal(result, err)
	}
}

func TestIntegrationFreshChecksAfterPause(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"approve", "deny", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			checkResumedStream(t, mode)
		})
	}
}

func checkResumedStream(t *testing.T, mode string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var sink bytes.Buffer
	checks := 0
	cfg := textConfig(g.ReleaseWholeResponse)
	cfg.Pipeline = g.MustNewPipeline(
		g.WithSequential(g.ValidatorFunc[string](func(_ context.Context, s string) (string, *g.Report, error) {
			checks++
			if mode == "cancel" {
				cancel()
			}
			if mode == "deny" {
				return s, &g.Report{Action: g.ActionBlock}, nil
			}
			return "safe", &g.Report{Action: g.ActionRedact}, nil
		})),
	)
	first := textStream(ctx, prompty.OutcomePaused, nil, nil)
	paused, err := d.ConsumeTextStream(ctx, first, &sink, cfg)
	if paused.Route != d.TextPaused || !errors.Is(err, prompty.ErrResponseOutcome) || checks != 0 ||
		sink.Len() != 0 {
		t.Fatal("bad pause")
	}
	fresh := textStream(ctx, prompty.OutcomeCompleted, nil, nil)

	result, err := d.ConsumeTextStream(ctx, fresh, &sink, cfg)

	if checks != 1 {
		t.Fatal(checks)
	}
	if mode == "approve" {
		if err != nil || sink.String() != "safe" || result.Route != d.TextCompleted ||
			result.Outcome.Sequence != 1 {
			t.Fatal(result, err)
		}
		return
	}
	if sink.Len() != 0 || result.Outcome.ReleasedBytes != 0 {
		t.Fatal("unexpected delivery")
	}
	if mode == "deny" && (!errors.Is(err, g.ErrBlocked) || result.Route != d.TextDelivery) {
		t.Fatal("denial", result, err)
	}
	if mode == "cancel" && (!errors.Is(err, context.Canceled) || result.Route != d.TextCanceled) {
		t.Fatal("cancel", result, err)
	}
}

func orderedSource(ctx context.Context, pointer bool) *prompty.Stream {
	return prompty.NewStream(ctx, prompty.StreamNative, func(context.Context) iter.Seq2[*prompty.ResponseChunk, error] {
		return func(yield func(*prompty.ResponseChunk, error) bool) {
			emit := func(id string, part prompty.ContentPart) bool {
				return yield(
					&prompty.ResponseChunk{
						Kind:     prompty.StreamDelta,
						Identity: prompty.StreamIdentity{PartIDs: []string{id}},
						Content:  []prompty.ContentPart{part},
					},
					nil,
				)
			}
			finish := &prompty.ResponseChunk{Kind: prompty.StreamFinish, Outcome: prompty.OutcomeCompleted}
			if pointer {
				if !emit("a", &prompty.TextPart{Text: "secret"}) {
					return
				}
			} else {
				if !emit("a", prompty.TextPart{Text: "sec"}) || !emit("b", prompty.TextPart{Text: "!"}) ||
					!emit("a", prompty.TextPart{Text: "ret"}) {
					return
				}
				finish.Finalizations = []prompty.StreamPartFinalization{
					{PartID: "a", Content: prompty.TextPart{Text: "secret"}},
				}
			}
			yield(finish, nil)
		}
	})
}

func TestIntegrationAssembledText(t *testing.T) {
	t.Parallel()
	for _, pointer := range []bool{false, true} {
		var sink bytes.Buffer
		stream := orderedSource(t.Context(), pointer)
		suffix := "!"
		if pointer {
			suffix = ""
		}

		got, err := d.ConsumeTextStream(t.Context(), stream, &sink, textConfig(g.ReleaseWholeResponse))

		assembled, strictErr := stream.Status().Result.StrictText()
		if strictErr != nil || assembled != "secret"+suffix || err != nil || got.Route != d.TextCompleted ||
			sink.String() != "safe"+suffix ||
			got.Outcome.Sequence != 1 ||
			got.Outcome.ReleasedBytes != int64(sink.Len()) ||
			got.Outcome.ReceivedBytes != int64(len(assembled)) {
			t.Fatal(got, err, strictErr, sink.String())
		}
	}
}

func TestIntegrationProvisionalLimits(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"input", "pending", "unit", "progressive"} {
		cfg := textConfig(g.ReleaseWholeResponse)
		switch field {
		case "input":
			cfg.MaxInputBytes = 5
		case "pending":
			cfg.MaxPendingBytes = 5
		case "unit":
			cfg.MaxUnitBytes = 5
		case "progressive":
			cfg.Profile = g.ReleaseBestEffort
		}
		var sink bytes.Buffer
		stream := orderedSource(t.Context(), false)

		got, err := d.ConsumeTextStream(t.Context(), stream, &sink, cfg)

		if err == nil || sink.Len() != 0 || stream.Status().State != prompty.StreamCanceled {
			t.Fatal(field, got, err)
		}
		if field == "progressive" {
			if got.Route != d.TextUnsupported {
				t.Fatal(got)
			}
		} else if got.Route != d.TextDelivery || (field == "unit" && !errors.Is(err, g.ErrStreamUnitLimit)) {
			t.Fatal(got, err)
		}
	}
}

func TestIntegrationLimitDiagnostic(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"input", "pending", "unit", "output"} {
		cfg := textConfig(g.ReleaseWholeResponse)
		switch field {
		case "input":
			cfg.MaxInputBytes = 5
		case "pending":
			cfg.MaxPendingBytes = 5
		case "unit":
			cfg.MaxUnitBytes = 5
		case "output":
			cfg.MaxOutputBytes = 3
		}
		var observed g.StreamCategory
		cfg.Observer = func(e g.StreamEvent) { observed = e.Outcome.Category }
		var sink bytes.Buffer
		stream := textStream(t.Context(), prompty.OutcomeCompleted, nil, nil)

		r, err := d.ConsumeTextStream(t.Context(), stream, &sink, cfg)

		var failure *g.ReleaseError
		if !errors.As(err, &failure) {
			t.Fatal("no ReleaseError")
		}
		if r.Outcome.Category != g.StreamLimit || failure.Outcome.Category != g.StreamLimit ||
			observed != g.StreamLimit || r.Route != d.TextDelivery || sink.Len() != 0 {
			t.Errorf("%s outcome=%s err=%s observed=%s route=%s bytes=%d",
				field, r.Outcome.Category, failure.Outcome.Category, observed, r.Route, sink.Len())
		}
	}
}

type invalidCountSink struct{ count, calls int }

func (s *invalidCountSink) Write([]byte) (int, error) {
	s.calls++
	return s.count, io.ErrClosedPipe
}

func TestIntegrationInvalidCountCause(t *testing.T) {
	t.Parallel()
	for _, profile := range []g.ReleaseProfile{g.ReleaseWholeResponse, g.ReleaseValidatedUnits} {
		for _, n := range []int{-1, 5} {
			ctx := t.Context()
			sink := &invalidCountSink{count: n}
			stream := textStream(ctx, prompty.OutcomeCompleted, nil, nil)

			result, err := d.ConsumeTextStream(ctx, stream, sink, textConfig(profile))

			if !errors.Is(err, io.ErrClosedPipe) || result.Route != d.TextDelivery ||
				result.Outcome.Category != g.StreamTransport ||
				result.Outcome.Sequence != 1 ||
				result.Outcome.ReleasedBytes != 0 ||
				sink.calls != 1 {
				t.Errorf(
					"profile=%s count=%d route=%s cause=%v",
					profile,
					n,
					result.Route,
					errors.Is(err, io.ErrClosedPipe),
				)
			}
		}
	}
}
