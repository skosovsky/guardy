package guardy_test

import (
	"context"
	"fmt"

	"github.com/skosovsky/guardy"
)

func ExampleArgsPipeline_Validate() {
	type Command struct {
		Name string `json:"name"`
	}

	argsPipeline := guardy.MustCompileArgs[Command](guardy.MustNewPipeline[string]())
	payload, err := argsPipeline.Validate(context.Background(), nil, `{"name":"Ada"}`)
	if err != nil || payload.Decision.Disposition != guardy.DispositionNone {
		return
	}

	fmt.Println(payload.Value.Name)
	fmt.Println(payload.Decision.Disposition)
	// Output:
	// Ada
	// none
}

func ExampleJSONArgsPipeline_Validate() {
	argsPipeline := guardy.MustCompileJSONArgs(
		guardy.MustNewPipeline[string](),
		nil,
		guardy.WithJSONArgsMetadata(guardy.JSONArgsMetadata{ID: "command.schema"}),
	)

	args, err := argsPipeline.Validate(context.Background(), nil, `{"name":"Ada"}`)
	if err != nil || args.Decision.Disposition != guardy.DispositionNone {
		return
	}

	fmt.Println(args.SchemaID)
	fmt.Println(args.Object["name"])
	fmt.Println(args.Decision.Disposition)
	// Output:
	// command.schema
	// Ada
	// none
}

func ExampleWrapGuardedJSONArgs() {
	argsPipeline := guardy.MustCompileJSONArgs(
		guardy.MustNewPipeline[string](),
		nil,
		guardy.WithJSONArgsMetadata(guardy.JSONArgsMetadata{ID: "command.schema"}),
	)
	handler := guardy.WrapGuardedJSONArgs(
		argsPipeline,
		nil,
		func(_ context.Context, args guardy.GuardedJSONArgs) (string, error) {
			return args.SchemaID + ":" + args.Object["name"].(string), nil
		},
	)

	result, args, err := handler(context.Background(), `{"name":"Ada"}`)
	if err != nil || args.Decision.Disposition != guardy.DispositionNone {
		return
	}

	fmt.Println(result)
	fmt.Println(args.Decision.Disposition)
	// Output:
	// command.schema:Ada
	// none
}

func ExamplePipeline_GuardOutput() {
	outputPipeline := guardy.MustNewPipeline(guardy.WithSequential(guardy.ValidatorFunc[string](
		func(_ context.Context, input string) (string, *guardy.Report, error) {
			return input, guardy.FinishReport(&guardy.Report{
				Action:      guardy.ActionPass,
				Validator:   "classifier",
				PayloadKind: guardy.PayloadSafeUserText,
			}, guardy.ControlSpec{Action: guardy.ActionPass}), nil
		},
	)))

	guarded, err := outputPipeline.GuardOutput(context.Background(), nil, "hello")
	if err != nil {
		panic(err)
	}
	value, ok := guarded.DeliverableValue()

	fmt.Println(value, ok)
	fmt.Println(guarded.Decision.Action)
	// Output:
	// hello true
	// pass
}

func ExamplePipeline_GuardDelivery() {
	outputPipeline := guardy.MustNewPipeline[string]()
	guarded, _ := outputPipeline.GuardDelivery(
		context.Background(),
		nil,
		guardy.NewUserTextPolicy("external", guardy.WithDeliveryFallback("Blocked.")),
		`{"internal":true}`,
	)
	value, ok := guarded.DeliverableValue()

	fmt.Println(value, ok)
	fmt.Println(guarded.Kind)
	fmt.Println(guarded.Fallback)
	// Output:
	// Blocked. true
	// safe_user_text
	// true
}

func ExampleDecision_Route() {
	decision := guardy.DecisionFromReport(guardy.FinishReport(&guardy.Report{
		Action:   guardy.ActionRetry,
		Feedback: "fix the payload",
	}, guardy.ControlSpec{Action: guardy.ActionRetry}))

	route, err := decision.Route(guardy.RemediationPolicy{RetryAttempt: 1, MaxRetries: 3})

	if err != nil {
		panic(err)
	}
	fmt.Println(route.Outcome)
	fmt.Println(route.Retryable)
	fmt.Println(route.RetryFeedback)
	// Output:
	// retry_correction
	// true
	// fix the payload
}
