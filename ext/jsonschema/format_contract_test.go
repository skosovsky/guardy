package jsonschema

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/skosovsky/guardy"
)

func TestFormatDialectAudit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, prefix string
		bad          guardy.Action
	}{
		{"default", "", guardy.ActionPass},
		{"4", `"$schema":"http://json-schema.org/draft-04/schema#",`, guardy.ActionRetry},
		{"6", `"$schema":"http://json-schema.org/draft-06/schema#",`, guardy.ActionRetry},
		{"7", `"$schema":"http://json-schema.org/draft-07/schema#",`, guardy.ActionRetry},
		{"2019", `"$schema":"https://json-schema.org/draft/2019-09/schema",`, guardy.ActionPass},
		{"2020", `"$schema":"https://json-schema.org/draft/2020-12/schema",`, guardy.ActionPass},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			schema := `{` + tc.prefix + `"type":"string","format":"email"}`
			checkFormatAction(t, schema, `"bad"`, tc.bad)
			checkFormatAction(t, schema, `"a@example.org"`, guardy.ActionPass)
		})
	}
	checkFormatAction(t, `{"type":"string","pattern":"@"}`, `"bad"`, guardy.ActionRetry)
	checkFormatAction(t, `{"type":"object"}`, `{"a":1,"a":2}`, guardy.ActionRetry)
	checkFormatAction(t, `{}`, `null`, guardy.ActionPass)
	checkFormatAction(t, `{}`, `broken`, guardy.ActionRetry)
}

func checkFormatAction(t *testing.T, schema, input string, want guardy.Action) {
	t.Helper()
	validator, err := NewJSONSchemaValidator(schema)
	if err != nil {
		t.Fatal(err)
	}

	_, report, err := validator.Validate(t.Context(), input)

	if err != nil || report == nil || report.Action != want {
		t.Fatalf("%s %s want %v got %+v err %v", schema, input, want, report, err)
	}
	t.Logf("%s %s -> %v", schema, input, report.Action)
}

func TestInvalidSchemaSource(t *testing.T) {
	t.Parallel()
	for name, schema := range map[string]string{"empty": "", "null": "null"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			validator, err := NewJSONSchemaValidator(schema)
			if err == nil || validator != nil {
				t.Errorf("validator=%v err=%v", validator, err)
			}
		})
	}
}

func TestFormatResourceIsolation(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	schema := fmt.Sprintf(`{"$ref":%q}`, server.URL+"/email")
	resources := map[string]string{
		server.URL + "/email": `{"$schema":"http://json-schema.org/draft-07/schema#","format":"email"}`,
	}

	missing, missingErr := NewJSONSchemaValidator(schema)
	validator, err := NewJSONSchemaValidatorWithResources(schema, resources)

	if missing != nil || missingErr == nil || err != nil || calls.Load() != 0 {
		t.Fatalf("missing=%v err=%v requests=%d", missingErr, err, calls.Load())
	}
	for input, want := range map[string]guardy.Action{`"bad"`: guardy.ActionRetry, `"a@example.org"`: guardy.ActionPass} {
		_, report, validateErr := validator.Validate(t.Context(), input)
		if validateErr != nil || report == nil || report.Action != want {
			t.Fatalf("input=%s report=%+v err=%v", input, report, validateErr)
		}
	}
}

func TestItemsFeedbackIndex(t *testing.T) {
	t.Parallel()
	validator, err := NewJSONSchemaValidator(`{"prefixItems":[true,true],"items":{"type":"boolean"}}`)
	if err != nil {
		t.Fatal(err)
	}

	_, report, err := validator.Validate(t.Context(), `[1,2,"wrong"]`)

	if err != nil || report == nil || report.Action != guardy.ActionRetry || !strings.Contains(report.Feedback, "/2") {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}
