package guardy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/skosovsky/guardy/internal/partitions"
)

type lineSink struct {
	data  bytes.Buffer
	calls uint64
}

func (w *lineSink) Write(p []byte) (int, error) {
	w.calls++
	return w.data.Write(p)
}

func compileLines(t *testing.T, w *lineSink, cfg StreamConfig) *StreamProcessor {
	t.Helper()
	stream, err := CompileStream(w, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return stream
}

func TestAuditFraming(t *testing.T) {
	t.Parallel()
	const input = "{\"a\":\n12}\n"
	chunks := partitions.SingleCuts(input)
	if len(chunks) != 11 {
		t.Fatal(len(chunks))
	}
	checkMergedLines(t, chunks, "{\"a\":\n", 6)
}

func TestAuditMergedUnits(t *testing.T) {
	t.Parallel()
	chunks := releasePartitions("abc\ndef\n")
	if len(chunks) != 13 {
		t.Fatal(len(chunks))
	}
	checkMergedLines(t, chunks, "abc\n", 4)
}

func checkMergedLines(t *testing.T, partitions [][]string, first string, limit int) {
	t.Helper()
	// Arrange. Only the first record loses its delimiter.
	capabilities := StreamCapabilities{Unit: true, Final: true}
	edit := WithStreamingCapabilities(ValidatorFunc[string](func(_ context.Context, v string) (string, *Report, error) {
		if strings.HasPrefix(v, first) {
			return strings.Replace(v, first, strings.TrimSuffix(first, "\n"), 1), &Report{Action: ActionRedact}, nil
		}
		return v, nil, nil
	}), capabilities)
	deny := WithStreamingCapabilities(ValidatorFunc[string](func(_ context.Context, v string) (string, *Report, error) {
		if strings.Contains(v, "abcdef") {
			return v, &Report{Action: ActionBlock}, nil
		}
		return v, nil, nil
	}), capabilities)
	cfg := testStreamConfig(MustNewPipeline(WithSequential(edit), WithParallel(deny)))
	cfg.MaxInputBytes, cfg.MaxPendingBytes, cfg.MaxOutputBytes = 64, 64, 64
	for _, profile := range []ReleaseProfile{ReleaseValidatedUnits, ReleaseWholeResponse} {
		cfg.Profile, cfg.MaxUnitBytes = profile, limit
		want, cause := StreamFault, ErrInvalidStreamUnit
		if profile == ReleaseWholeResponse {
			cfg.MaxUnitBytes, want, cause = 64, StreamBlocked, ErrBlocked
		}
		for i, chunks := range partitions {
			var sink lineSink
			stream := compileLines(t, &sink, cfg)
			// Act.
			err := writePartition(t.Context(), stream, chunks)
			out := stream.Outcome()
			again, second := stream.Complete(t.Context())
			// Assert.
			if out.Category != want || !errors.Is(err, cause) || !errors.Is(second, cause) ||
				!reflect.DeepEqual(out, again) ||
				!out.Terminal ||
				out.Sequence != 0 ||
				out.ReleasedBytes != 0 ||
				sink.calls != 0 ||
				sink.data.Len() != 0 {
				t.Errorf("%s partition %d: %+v errors %v/%v writes %d", profile, i, out, err, second, sink.calls)
			}
		}
	}
}

func lineConfig(source, replacement string) StreamConfig {
	rule := WithStreamingCapabilities(ValidatorFunc[string](func(_ context.Context, v string) (string, *Report, error) {
		switch v {
		case "deny\n":
			return "", &Report{Action: ActionBlock}, nil
		case "fault\n":
			return "", nil, errors.New("offline")
		case source:
			return replacement, &Report{Action: ActionRedact}, nil
		default:
			return v, nil, nil
		}
	}), StreamCapabilities{Unit: true})
	cfg := testStreamConfig(MustNewPipeline(WithSequential(rule)))
	cfg.Profile = ReleaseValidatedUnits
	return cfg
}

func TestLineEdits(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		input, edit, wire string
		category          StreamCategory
		writes            uint64
	}{
		{"edit\n", "界\n", "界\n", StreamSuccess, 1},
		{"edit\n", "ok\r\n", "ok\r\n", StreamSuccess, 1},
		{"edit\n", "\n", "\n", StreamSuccess, 1},
		{"edit\n", "", "", StreamSuccess, 0},
		{"edit\ntail", "", "tail", StreamSuccess, 1},
		{"edit", "tail", "tail", StreamSuccess, 1},
		{"edit\n", "\xff\n", "", StreamFault, 0},
		{"edit\n", "a\nb\n", "", StreamFault, 0},
		{"edit", "a\nb", "", StreamFault, 0},
		{"deny\n", "", "", StreamBlocked, 0},
		{"fault\n", "", "", StreamFault, 0},
	} {
		// Arrange.
		var events []StreamEvent
		cfg := lineConfig(strings.SplitAfterN(tc.input, "\n", 2)[0], tc.edit)
		cfg.Observer = func(e StreamEvent) { events = append(events, e) }
		var sink lineSink
		stream := compileLines(t, &sink, cfg)
		// Act.
		err := writePartition(t.Context(), stream, []string{tc.input})
		out := stream.Outcome()
		// Assert.
		if (err == nil) != (tc.category == StreamSuccess) || out.Category != tc.category ||
			sink.data.String() != tc.wire ||
			sink.calls != tc.writes ||
			out.Sequence != tc.writes ||
			out.ReleasedBytes != int64(len(tc.wire)) ||
			len(events) != int(tc.writes)+1 ||
			!events[len(events)-1].Outcome.Terminal ||
			events[len(events)-1].Outcome.Sequence != tc.writes {
			t.Errorf("%q -> %q: %+v events=%v err=%v", tc.input, tc.edit, out, events, err)
		}
	}
}

func TestLineFaultAfterPrefix(t *testing.T) {
	t.Parallel()
	// Arrange.
	cfg := lineConfig("edit\n", "bad")
	cfg.Delivery.Fallback = "safe"
	var sink lineSink
	stream := compileLines(t, &sink, cfg)
	// Act.
	err := writePartition(t.Context(), stream, []string{"ok\nedit\n"})
	_, fallback := stream.DeliverFallback(t.Context())
	out := stream.Outcome()
	// Assert.
	if !errors.Is(err, ErrInvalidStreamUnit) || fallback == nil || sink.data.String() != "ok\n" || sink.calls != 1 ||
		out.ReleasedBytes != 3 ||
		out.Sequence != 1 ||
		out.Category != StreamFault {
		t.Fatal(out, err, fallback)
	}
}

func TestLineFallback(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		source, edit, wire string
		budget             int64
		category           StreamCategory
		writes             uint64
	}{
		{"ok", "ok", "ok", 5, StreamSuccess, 1},
		{"ok\n", "ok", "", 6, StreamFault, 0},
		{"ok\n", "", "", 3, StreamSuccess, 0},
		{"ok\n", "ok\n", "ok\n", 6, StreamSuccess, 1},
		{"ok\n", "ok\n", "", 5, StreamLimit, 0},
		{"a\nb", "", "", 9, StreamUnsupported, 0},
		{"edit", "x\ny", "", 9, StreamFault, 0},
	} {
		// Arrange.
		cfg := lineConfig(tc.source, tc.edit)
		cfg.Delivery.Fallback = tc.source
		cfg.MaxOutputBytes = tc.budget
		var sink lineSink
		stream := compileLines(t, &sink, cfg)
		if err := writePartition(t.Context(), stream, []string{"hi\ndeny\n"}); !errors.Is(err, ErrBlocked) {
			t.Fatal(err)
		}
		primary := stream.Outcome()
		// Act.
		out, err := stream.DeliverFallback(t.Context())
		_, again := stream.DeliverFallback(t.Context())
		// Assert.
		if !out.Fallback || !out.Terminal || out.Category != tc.category ||
			(err == nil) != (tc.category == StreamSuccess) ||
			(tc.category == StreamFault && !errors.Is(err, ErrInvalidStreamUnit)) ||
			out.Sequence != tc.writes ||
			out.ReleasedBytes != int64(len(tc.wire)) ||
			sink.calls != 1+tc.writes ||
			sink.data.String() != "hi\n"+tc.wire ||
			again == nil ||
			primary.Category != StreamBlocked ||
			!reflect.DeepEqual(primary, stream.Outcome()) {
			t.Errorf("%+v: %+v %v %v", tc, out, err, again)
		}
	}
}
func TestAuditFinalSchema(t *testing.T) {
	for _, fault := range []bool{false, true} {
		// Arrange. Remove a required field, then apply an explicit final rule.
		var sink bytes.Buffer
		var checked string
		unavailable := errors.New("schema unavailable")
		transform := ValidatorFunc[string](func(_ context.Context, _ string) (string, *Report, error) {
			return "{}", &Report{Action: ActionRedact}, nil
		})
		schema := ValidatorFunc[string](func(_ context.Context, value string) (string, *Report, error) {
			checked = value
			if fault {
				return value, nil, unavailable
			}
			if value == "{}" {
				return value, &Report{Action: ActionBlock, Code: CodeJSONSchemaInvalid}, nil
			}
			return value, nil, nil
		})
		stream, err := CompileStream(
			&sink,
			StreamConfig{
				Identity:          "audit",
				Profile:           ReleaseWholeResponse,
				JSONValues:        true,
				Pipeline:          MustNewPipeline(WithSequential(transform, schema)),
				MaxInputBytes:     64,
				MaxPendingBytes:   64,
				MaxUnitBytes:      64,
				MaxOutputBytes:    64,
				ValidationTimeout: time.Second,
				Delivery: NewUserTextPolicy(
					"internal",
					WithDeliveryAllowedKinds(PayloadSafeUserText, PayloadTechnicalPayload),
				),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		// Act.
		_, werr := stream.Write([]byte("{\"required\":true}"))
		out, err := stream.Complete(t.Context())
		// Assert. Neither the original nor the transformed value should be released.
		if werr != nil || checked != "{}" || sink.Len() != 0 || err == nil {
			t.Fatalf("write=%v checked=%q sink=%q err=%v", werr, checked, sink.String(), err)
		}
		if fault {
			if out.Category != StreamFault || !errors.Is(err, unavailable) {
				t.Fatalf("fault=%+v err=%v", out, err)
			}
		} else if out.Category != StreamBlocked || out.Decision.Code != CodeJSONSchemaInvalid {
			t.Fatalf("blocked=%+v err=%v", out, err)
		}
	}
}

func TestLineCloseDiscardsTail(t *testing.T) {
	t.Parallel()
	// Arrange.
	var sink lineSink
	stream := compileLines(t, &sink, lineConfig("tail", "edited"))
	if _, err := stream.Write([]byte("tail")); err != nil {
		t.Fatal(err)
	}
	// Act.
	err := stream.Close()
	out, again := stream.Complete(t.Context())
	// Assert.
	if err == nil || !errors.Is(again, err) || out.Category != StreamIncomplete || sink.calls != 0 ||
		out.Sequence != 0 ||
		out.ReleasedBytes != 0 {
		t.Fatal(err, again, out)
	}
}

type invalidLineCount struct {
	calls, n int
	cause    error
}

func (w *invalidLineCount) Write([]byte) (int, error) {
	w.calls++
	return w.n, w.cause
}

func TestLineFallbackInvalidCount(t *testing.T) {
	t.Parallel()
	for _, n := range []int{-1, 4} {
		cfg := lineConfig("ok\n", "ok\n")
		cfg.Delivery.Fallback = "ok\n"
		var events []StreamOutcome
		cfg.Observer = func(event StreamEvent) {
			if event.Outcome.Fallback {
				events = append(events, event.Outcome)
			}
		}
		sink := &invalidLineCount{n: n}
		stream, err := CompileStream(sink, cfg)
		if err != nil {
			t.Fatal("compile")
		}
		if err = writePartition(t.Context(), stream, []string{"deny\n"}); !errors.Is(err, ErrBlocked) {
			t.Fatal("primary")
		}
		primary := stream.Outcome()

		out, err := stream.DeliverFallback(t.Context())
		_, again := stream.DeliverFallback(t.Context())

		failure, ok := errors.AsType[*ReleaseError](err)
		if !ok || failure.Outcome != out || !out.Terminal || !out.Fallback || out.Category != StreamTransport ||
			out.Sequence != 1 || out.ReleasedBytes != 0 || sink.calls != 1 || len(events) != 1 || events[0] != out ||
			again == nil || primary.Category != StreamBlocked || stream.Outcome() != primary {
			t.Errorf("count=%d attempts=%d writes=%d events=%d", n, out.Sequence, sink.calls, len(events))
		}
	}
}

func TestLineWriterCause(t *testing.T) {
	t.Parallel()
	for _, n := range []int{-1, 0, 1, 3, 4} {
		for _, fallback := range []bool{false, true} {
			checkLineWriterCause(t, n, fallback, io.ErrClosedPipe)
			checkLineWriterCause(
				t,
				n,
				fallback,
				&PolicyFailure{Decision: Decision{Disposition: DispositionTerminalDeny}},
			)
			checkLineWriterCause(t, n, fallback, (*PolicyFailure)(nil))
			checkLineWriterCause(t, n, fallback, (*ValidatorPanicError)(nil))
		}
	}
}

func checkLineWriterCause(t *testing.T, n int, fallback bool, cause error) {
	t.Helper()
	cfg := lineConfig("ok\n", "ok\n")
	cfg.Delivery.Fallback = "ok\n"
	sink := &invalidLineCount{n: n, cause: cause}
	stream, err := CompileStream(sink, cfg)
	if err != nil {
		t.Fatal("compile")
	}
	var out StreamOutcome
	if fallback {
		if _, err = stream.Write([]byte("deny\n")); !errors.Is(err, ErrBlocked) {
			t.Fatal("primary")
		}
		out, err = stream.DeliverFallback(t.Context())
	} else {
		_, err = stream.Write([]byte("ok\n"))
		out = stream.Outcome()
	}
	_, again := stream.DeliverFallback(t.Context())
	want := int64(n)
	if n < 0 || n > 3 {
		want = 0
	}
	if out.Decision.IsTerminal() || !errors.Is(err, cause) || out.Category != StreamTransport || out.Sequence != 1 ||
		out.ReleasedBytes != want || out.Fallback != fallback || again == nil || sink.calls != 1 {
		t.Errorf("count=%d fallback=%v cause=%v attempts=%d", n, fallback, errors.Is(err, cause), out.Sequence)
	}
}
