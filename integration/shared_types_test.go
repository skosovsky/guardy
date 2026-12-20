package integration_test

import (
	"testing"

	"github.com/skosovsky/guardy"
	"github.com/skosovsky/guardy/ext"
	"github.com/skosovsky/guardy/ext/jsonredact"
	"github.com/skosovsky/guardy/ext/jsonschema"
)

func TestSharedValidatorTypes(t *testing.T) {
	t.Parallel()
	opts := []ext.Option{jsonschema.WithJSONSchemaName("leaf")}
	var leaf guardy.Validator[string]
	var err error
	leaf, err = jsonschema.NewJSONSchemaValidator(`{"type":"integer"}`, opts...)
	if err != nil {
		t.Fatal(err)
	}
	validator := jsonredact.NewJSONRedactValidator(leaf, "nested")

	_, report, err := validator.Validate(t.Context(), `{"count":"wrong"}`)

	if err != nil || report == nil || report.Action != guardy.ActionRetry {
		t.Fatalf("report=%+v err=%v", report, err)
	}
}

func TestGeneratedFormatIsAnnotation(t *testing.T) {
	t.Parallel()
	type contact struct {
		Email string `json:"email" jsonschema:"format=email"`
	}
	opts := []ext.Option{jsonschema.WithJSONSchemaName("contact")}
	validator, err := jsonschema.NewJSONSchemaValidatorFromStruct(contact{}, opts...)
	if err != nil {
		t.Fatal(err)
	}

	for input, want := range map[string]guardy.Action{`{"email":"bad"}`: guardy.ActionPass, `{"email":"a@example.org"}`: guardy.ActionPass, `{"email":42}`: guardy.ActionRetry} {
		_, report, runErr := validator.Validate(t.Context(), input)
		if runErr != nil || report == nil || report.Action != want {
			t.Fatalf("%s report=%+v err=%v", input, report, runErr)
		}
	}
}
