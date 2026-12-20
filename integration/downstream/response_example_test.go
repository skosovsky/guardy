package downstream_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/skosovsky/prompty"

	g "github.com/skosovsky/guardy"
)

var errPhasesUnavailable = errors.New("this endpoint cannot distinguish commentary from final text")

// The host selects this profile from trusted endpoint configuration.
func checkedText(ctx context.Context, model prompty.Invoker, prompt string, needsPhases bool) (string, error) {
	if needsPhases {
		return "", errPhasesUnavailable
	}
	resp, err := model.Execute(ctx, prompty.SimplePrompt(prompt))
	if err != nil {
		return "", err
	}
	if resp == nil {
		return "", prompty.ErrResponseOutcome
	}
	if resp.Outcome != prompty.OutcomeCompleted {
		return "", &prompty.OutcomeError{Outcome: resp.Outcome, FinishReason: resp.FinishReason}
	}
	return resp.StrictText()
}

func answerConfig() g.StreamConfig {
	redact := g.ValidatorFunc[string](func(_ context.Context, s string) (string, *g.Report, error) {
		return strings.ReplaceAll(s, "secret", "safe"), &g.Report{Action: g.ActionRedact}, nil
	})
	return g.StreamConfig{
		Identity:          "answer",
		Profile:           g.ReleaseWholeResponse,
		Pipeline:          g.MustNewPipeline(g.WithSequential(redact)),
		Delivery:          g.NewUserTextPolicy("reader"),
		MaxInputBytes:     4096,
		MaxPendingBytes:   4096,
		MaxUnitBytes:      4096,
		MaxOutputBytes:    4096,
		ValidationTimeout: time.Second,
	}
}

func deliverAnswer(ctx context.Context, sink io.Writer, text string) error {
	processor, err := g.CompileStream(sink, answerConfig())
	if err != nil {
		return err
	}
	defer processor.Close()
	if _, err = processor.WriteContext(ctx, []byte(text)); err != nil {
		return err
	}
	_, err = processor.Complete(ctx)
	return err
}

type responseModel struct {
	response *prompty.Response
	err      error
}

func (m responseModel) Execute(context.Context, *prompty.PromptExecution) (*prompty.Response, error) {
	return m.response, m.err
}

func (responseModel) ExecuteStream(
	ctx context.Context,
	_ *prompty.PromptExecution,
	mode prompty.StreamMode,
) *prompty.Stream {
	return prompty.ErrorStream(ctx, mode, errors.New("unexpected stream request"))
}

func Example_checkedResponse() {
	ctx := context.Background()
	model := responseModel{
		response: &prompty.Response{
			Outcome: prompty.OutcomeCompleted,
			Content: []prompty.ContentPart{prompty.TextPart{Text: "secret"}},
		},
	}
	var sink bytes.Buffer

	text, err := checkedText(ctx, model, "example", false)
	if err != nil {
		panic(err)
	}
	if err = deliverAnswer(ctx, &sink, text); err != nil {
		panic(err)
	}

	fmt.Println(sink.String())
	// Output: safe
}
