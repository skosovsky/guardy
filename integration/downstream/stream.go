package downstream

import (
	"context"
	"errors"
	"io"

	"github.com/skosovsky/prompty"

	"github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/internal/streamlimit"
)

// TextRoute tells the host why this operation ended. It grants no retry or resume.
type TextRoute string

const (
	TextCompleted   TextRoute = "completed"
	TextIncomplete  TextRoute = "incomplete"
	TextRefusal     TextRoute = "refusal"
	TextPaused      TextRoute = "paused"
	TextToolCalls   TextRoute = "tool_calls"
	TextCanceled    TextRoute = "canceled"
	TextProducer    TextRoute = "producer_failure"
	TextUnsupported TextRoute = "unsupported"
	TextDelivery    TextRoute = "delivery_failure"
)

// TextRelease contains only route and safe processor counters, never raw frames.
type TextRelease struct {
	Route   TextRoute
	Outcome guardy.StreamOutcome
}

// ConsumeTextStream consumes one real producer handle into a fresh guardy release
// processor. Only a successful completed terminal lifecycle calls Complete.
// Non-text content is unsupported. Progressive profiles are explicit in cfg and
// can leave irreversible prefixes. No sink error or terminal state causes replay.
func ConsumeTextStream(
	ctx context.Context,
	stream *prompty.Stream,
	sink io.Writer,
	cfg guardy.StreamConfig,
) (TextRelease, error) {
	if stream != nil {
		defer stream.Close() // Close ownership includes invalid configuration and early stop.
	}
	processor, err := guardy.CompileStream(sink, cfg)
	if err != nil {
		var zero guardy.StreamOutcome
		return TextRelease{Route: TextDelivery, Outcome: zero}, err
	}
	if stream == nil {
		return abortText(processor, TextUnsupported, errors.New("downstream: nil producer"))
	}
	whole := cfg.Profile == guardy.ReleaseWholeResponse
	var received int64
	terminal := false
	for chunk, sourceErr := range stream.Events() {
		if sourceErr != nil {
			return abortText(processor, producerRoute(sourceErr), sourceErr)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return abortText(processor, TextCanceled, ctxErr)
		}
		if chunk == nil {
			return abortText(processor, TextUnsupported, prompty.ErrStreamProtocol)
		}
		if chunk.Kind == prompty.StreamTerminal {
			terminal = true
			continue
		}
		if failure, err := acceptChunk(ctx, processor, cfg, chunk, &received); err != nil {
			return failure, err
		}
	}
	return completeText(ctx, processor, stream, terminal, whole)
}

func acceptChunk(
	ctx context.Context,
	processor *guardy.StreamProcessor,
	cfg guardy.StreamConfig,
	chunk *prompty.ResponseChunk,
	received *int64,
) (TextRelease, error) {
	if cfg.Profile == guardy.ReleaseWholeResponse {
		if err := admitFragments(chunk, cfg, received); err != nil {
			if errors.Is(err, prompty.ErrNonTextResponse) {
				return abortText(processor, TextUnsupported, err)
			}
			return abortText(processor, TextDelivery, &streamlimit.Error{Cause: err})
		}
		return TextRelease{}, nil
	}
	if len(chunk.Finalizations) > 0 {
		return abortText(
			processor,
			TextUnsupported,
			errors.New("downstream: part finalization requires whole-response delivery"),
		)
	}
	for _, part := range chunk.Content {
		text, ok := textFragment(part)
		if !ok {
			return abortText(processor, TextUnsupported, prompty.ErrNonTextResponse)
		}
		if _, writeErr := processor.WriteContext(ctx, []byte(text)); writeErr != nil {
			return deliveryFailure(ctx, processor.Outcome(), writeErr)
		}
	}
	return TextRelease{}, nil
}

// Prompty can regroup interleaved fragments at finish. Check bounds
// without buffering or validating a second copy in arrival order.
func admitFragments(chunk *prompty.ResponseChunk, cfg guardy.StreamConfig, received *int64) error {
	for _, part := range chunk.Content {
		text, ok := textFragment(part)
		if !ok {
			return prompty.ErrNonTextResponse
		}
		if int64(len(text)) > cfg.MaxInputBytes-*received {
			return errors.New("downstream: input limit")
		}
		*received += int64(len(text))
		if *received > int64(cfg.MaxPendingBytes) {
			return errors.New("downstream: pending limit")
		}
		if *received > int64(cfg.MaxUnitBytes) {
			return guardy.ErrStreamUnitLimit
		}
	}
	return nil
}

func textFragment(part prompty.ContentPart) (string, bool) {
	switch text := part.(type) {
	case prompty.TextPart:
		return text.Text, true
	case *prompty.TextPart:
		if text != nil {
			return text.Text, true
		}
	}
	return "", false
}

func completeText(
	ctx context.Context,
	processor *guardy.StreamProcessor,
	stream *prompty.Stream,
	terminal, whole bool,
) (TextRelease, error) {
	status := stream.Status()
	if !terminal || status.State != prompty.StreamCompleted || status.Err != nil || status.Result == nil {
		return abortText(processor, producerRoute(status.Err), errors.Join(prompty.ErrStreamProtocol, status.Err))
	}
	route := outcomeRoute(status.Result.Outcome)
	if route != TextCompleted {
		return abortText(processor, route, &prompty.OutcomeError{Outcome: status.Result.Outcome, FinishReason: ""})
	}
	if whole {
		text, err := status.Result.StrictText()
		if err != nil {
			return abortText(processor, TextUnsupported, err)
		}
		if _, writeErr := processor.WriteContext(ctx, []byte(text)); writeErr != nil {
			return deliveryFailure(ctx, processor.Outcome(), writeErr)
		}
	}
	outcome, err := processor.Complete(ctx)
	if err != nil {
		return deliveryFailure(ctx, outcome, err)
	}
	return TextRelease{Route: TextCompleted, Outcome: outcome}, nil
}

// Keep a transport error distinct even if its cause is a context error.
func deliveryFailure(ctx context.Context, outcome guardy.StreamOutcome, err error) (TextRelease, error) {
	route := TextDelivery
	if interrupted := ctx.Err(); interrupted != nil && outcome.Category != guardy.StreamTransport &&
		errors.Is(err, interrupted) {
		route = TextCanceled
	}
	return TextRelease{Route: route, Outcome: outcome}, err
}

func abortText(processor *guardy.StreamProcessor, route TextRoute, cause error) (TextRelease, error) {
	outcome, err := processor.Abort(cause)
	return TextRelease{Route: route, Outcome: outcome}, err
}

func producerRoute(err error) TextRoute {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return TextCanceled
	}
	return TextProducer
}

func outcomeRoute(outcome prompty.Outcome) TextRoute {
	switch outcome {
	case prompty.OutcomeCompleted:
		return TextCompleted
	case prompty.OutcomeIncomplete:
		return TextIncomplete
	case prompty.OutcomeRefusal:
		return TextRefusal
	case prompty.OutcomePaused:
		return TextPaused
	case prompty.OutcomeToolCalls:
		return TextToolCalls
	default:
		return TextUnsupported
	}
}
