// Streaming filter: validate the whole producer response before any delivery.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/ext"
)

const streamLimitBytes = 4096

func main() {
	wordlistV := ext.MustWordlistValidator([]string{"forbidden", "blocked"}, ext.Blocklist, ext.WithCode("FORBIDDEN"))
	pipeline := guardy.MustNewPipeline(guardy.WithSequential(wordlistV))

	mockStream := "Hello world this is forbidden content here."
	var out bytes.Buffer
	gw, err := guardy.CompileStream(&out, guardy.StreamConfig{
		Identity:          "response",
		Profile:           guardy.ReleaseWholeResponse,
		Pipeline:          pipeline,
		Delivery:          guardy.NewUserTextPolicy("external"),
		MaxInputBytes:     streamLimitBytes,
		MaxPendingBytes:   streamLimitBytes,
		MaxUnitBytes:      streamLimitBytes,
		MaxOutputBytes:    streamLimitBytes,
		ValidationTimeout: time.Second,
	})
	if err != nil {
		panic(err)
	}

	// Preserve the producer's exact bytes. Joining fields would discard LF.
	// Line-local editors can use strings.ReplaceAll on the original record.
	// ReleaseValidatedUnits cannot enforce a rule spanning several lines.
	// Use ReleaseWholeResponse with room for the full document when a prefix
	// must stay private until all checks pass.
	if _, err = io.Copy(gw, strings.NewReader(mockStream)); err != nil {
		fmt.Println("Stream input error:", err)
		return
	}
	if _, err := gw.Complete(context.Background()); err != nil {
		if failure, ok := errors.AsType[*guardy.PolicyFailure](err); ok {
			fmt.Println("Stream blocked on completion:", failure.Decision.Code)
			return
		}
		if errors.Is(err, guardy.ErrBlocked) {
			fmt.Println("Stream blocked on completion")
			return
		}
		fmt.Println("Completion error:", err)
		return
	}
	fmt.Println("Stream OK:", out.String())
}
