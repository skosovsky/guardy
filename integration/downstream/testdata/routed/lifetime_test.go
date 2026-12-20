package downstream_test

import (
	"context"
	"errors"
	"io"
	"iter"
	"sync/atomic"
	"testing"

	d "github.com/skosovsky/guardy/integration/downstream"
	p "github.com/skosovsky/prompty"
	r "github.com/skosovsky/routery"
)

// The host and consumer compete for one handoff. Only the winner owns Close.
type lease struct {
	ctx    context.Context
	cancel context.CancelFunc
	stream *p.Stream
	taken  atomic.Bool
	done   chan struct{}
}

func (l *lease) consume(callback func(context.Context, *p.Stream) (d.TextRelease, error)) (d.TextRelease, error) {
	if !l.taken.CompareAndSwap(false, true) {
		return d.TextRelease{}, p.ErrStreamConsumed
	}
	defer close(l.done)
	return callback(l.ctx, l.stream)
}

// Called outside the synchronous callback, never from a sink or observer.
func (l *lease) close() error {
	l.cancel()
	if l.taken.CompareAndSwap(false, true) {
		return l.stream.Close()
	}
	<-l.done
	return nil
}

type source func(context.Context) iter.Seq2[*p.ResponseChunk, error]
type route = r.RouteHandler[source, string, string, *lease]

func bounded(opens *atomic.Int32, options ...p.StreamOption) route {
	leaf := func(call r.RouteCall[source]) (r.RouteResult[string, string, *lease], error) {
		opens.Add(1)
		ctx, cancel := context.WithCancel(call.Context)
		owner := &lease{ctx: ctx, cancel: cancel, stream: p.NewStream(ctx, p.StreamNative, call.Request, options...), done: make(chan struct{})}
		result := r.Handled("model", "selected", owner)
		result.Lifetime = r.NewLifetime(owner.close)
		return result, nil
	}
	return r.Bulkhead[source, string, string, *lease](1)(leaf)
}

func read(l *lease, sink io.Writer) (d.TextRelease, error) {
	return readProfile(l, sink, false)
}
func readProfile(l *lease, sink io.Writer, needsPhases bool) (d.TextRelease, error) {
	if needsPhases {
		return d.TextRelease{}, errPhasesUnavailable
	}
	return l.consume(func(ctx context.Context, stream *p.Stream) (d.TextRelease, error) {
		return d.ConsumeTextStream(ctx, stream, sink, answerConfig())
	})
}

func answer(reads *atomic.Int32) source {
	return func(context.Context) iter.Seq2[*p.ResponseChunk, error] {
		return func(yield func(*p.ResponseChunk, error) bool) {
			reads.Add(1)
			if yield(&p.ResponseChunk{Kind: p.StreamDelta, Identity: p.StreamIdentity{PartIDs: []string{"p"}}, Content: []p.ContentPart{p.TextPart{Text: "secret"}}}, nil) {
				yield(&p.ResponseChunk{Kind: p.StreamFinish, Outcome: p.OutcomeCompleted}, nil)
			}
		}
	}
}

func TestAwaitedCleanup(t *testing.T) {
	var opens, reads atomic.Int32
	route := bounded(&opens)
	entered, unwind, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	wait := source(func(ctx context.Context) iter.Seq2[*p.ResponseChunk, error] {
		return func(yield func(*p.ResponseChunk, error) bool) {
			reads.Add(1)
			close(entered)
			<-ctx.Done()
			close(unwind)
			<-release
			yield(nil, ctx.Err())
		}
	})
	first, err := r.InvokeRouteHandler(t.Context(), wait, route)
	if err != nil {
		t.Fatal(err)
	}
	var sink records
	returned, closed := make(chan error, 1), make(chan error, 1)
	go func() {
		result, err := read(first.Payload, &sink)
		if result.Route != d.TextCanceled || result.Outcome.ReleasedBytes != 0 {
			err = errors.New("unexpected cancellation route")
		}
		returned <- err
	}()
	<-entered

	go func() { closed <- first.Lifetime.Close() }()
	<-unwind
	_, busy := r.InvokeRouteHandler(t.Context(), answer(&reads), route)

	if !errors.Is(busy, r.ErrBulkheadFull) || opens.Load() != 1 {
		t.Errorf("released too early %v", busy)
	}
	select {
	case <-closed:
		close(release)
		t.Fatal("lifetime returned during unwind")
	default:
	}
	close(release)
	if err = <-returned; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err = <-closed; err != nil || sink.writes != 0 {
		t.Fatal("unexpected release", err)
	}
	verifyNext(t, route, &reads)
	if opens.Load() != 2 || reads.Load() != 2 {
		t.Fatal("repeated stream")
	}
}

func verifyNext(t *testing.T, route route, reads *atomic.Int32) {
	t.Helper()
	next, err := r.InvokeRouteHandler(t.Context(), answer(reads), route)
	if err != nil {
		t.Fatal(err)
	}
	var sink records

	result, err := read(next.Payload, &sink)
	closeErr := next.Lifetime.Close()

	if err != nil || closeErr != nil || result.Route != d.TextCompleted || sink.writes != 1 || sink.data.String() != "safe" {
		t.Fatal("permit reuse", err, closeErr)
	}
}

type failedSink struct {
	cause error
	calls int
}

func (s *failedSink) Write([]byte) (int, error) { s.calls++; return 0, s.cause }

func TestOwnedStreamFailures(t *testing.T) {
	for _, mode := range []string{"unread", "phases", "sink", "observer"} {
		t.Run(mode, func(t *testing.T) {
			var opens, reads, observed atomic.Int32
			cause := errors.New("stopped")
			sink := &failedSink{cause: cause}
			route := bounded(&opens, p.WithStreamFrameObserver(func(context.Context, *p.ResponseChunk) error {
				if mode == "observer" && observed.Add(1) == 1 {
					return cause
				}
				return nil
			}))
			result, err := r.InvokeRouteHandler(t.Context(), answer(&reads), route)
			if err != nil {
				t.Fatal(err)
			}
			var release d.TextRelease
			if mode != "unread" {
				release, err = readProfile(result.Payload, sink, mode == "phases")
			}
			if mode == "phases" && !errors.Is(err, errPhasesUnavailable) {
				t.Fatal("unsupported profile accepted")
			}
			closeErr := result.Lifetime.Close()
			_, repeat := read(result.Payload, sink)

			if closeErr != nil || !errors.Is(repeat, p.ErrStreamConsumed) || opens.Load() != 1 || release.Outcome.ReleasedBytes != 0 {
				t.Fatal("ownership", closeErr, repeat)
			}
			switch mode {
			case "unread", "phases":
				if reads.Load() != 0 || result.Payload.stream.Status().State != p.StreamCanceled || sink.calls != 0 {
					t.Fatal("read unused stream")
				}
			case "sink":
				if !errors.Is(err, cause) || reads.Load() != 1 || sink.calls != 1 || release.Route != d.TextDelivery {
					t.Fatal("sink", err)
				}
			case "observer":
				if !errors.Is(err, cause) || reads.Load() != 1 || sink.calls != 0 || release.Route != d.TextProducer {
					t.Fatal("observer", err)
				}
			}
			verifyNext(t, route, &reads)
			if opens.Load() != 2 {
				t.Fatal("unexpected opens")
			}
		})
	}
}
