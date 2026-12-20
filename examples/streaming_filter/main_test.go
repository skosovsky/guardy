package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/skosovsky/guardy"
)

// Only independent records may be released before the whole response is approved.
func Example_lines() {
	// Arrange. Edit the content in place so LF and CRLF survive.
	rule := guardy.WithStreamingCapabilities(
		guardy.ValidatorFunc[string](func(_ context.Context, line string) (string, *guardy.Report, error) {
			return strings.ReplaceAll(line, "secret", "[hidden]"), &guardy.Report{Action: guardy.ActionRedact}, nil
		}),
		guardy.StreamCapabilities{Unit: true},
	)
	var out bytes.Buffer
	stream, err := guardy.CompileStream(&out, guardy.StreamConfig{
		Identity:          "lines",
		Profile:           guardy.ReleaseValidatedUnits,
		Pipeline:          guardy.MustNewPipeline(guardy.WithSequential(rule)),
		Delivery:          guardy.NewUserTextPolicy("external"),
		MaxInputBytes:     streamLimitBytes,
		MaxUnitBytes:      streamLimitBytes,
		MaxPendingBytes:   streamLimitBytes,
		MaxOutputBytes:    streamLimitBytes,
		ValidationTimeout: time.Second,
	})
	if err != nil {
		panic(err)
	}
	// Act.
	if _, err = stream.Write([]byte("secret\r\nsecret\ntail")); err != nil {
		panic(err)
	}
	fmt.Printf("%q\n", out.String())
	if _, err = stream.Complete(context.Background()); err != nil {
		panic(err)
	}
	// Assert.
	fmt.Printf("%q\n", out.String())
	// Output:
	// "[hidden]\r\n[hidden]\n"
	// "[hidden]\r\n[hidden]\ntail"
}
