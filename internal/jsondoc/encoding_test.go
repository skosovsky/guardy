package jsondoc

import (
	"encoding/json"
	"reflect"
	"testing"
	"unicode/utf8"
)

func TestInvalidUTF8BeforeBinding(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"\"\xff\"", "{\"\xff\":1}", "{\"x\":\"\xe2\x82\"}", "{\"a\":1,\"a\":2}\xff", "[\xff"} {
		// Arrange.
		target := bindingCallback{raw: "unchanged"}
		// Act.
		_, decodeErr := Decode(raw)
		bindErr := Bind(raw, &target)
		// Assert.
		if decodeErr == nil || bindErr == nil || decodeErr.Error() != "invalid UTF-8 in JSON document" ||
			bindErr.Error() != decodeErr.Error() ||
			target.calls != 0 ||
			target.raw != "unchanged" {
			t.Errorf("%x: decode=%v bind=%v calls=%d", raw, decodeErr, bindErr, target.calls)
		}
	}
}

func FuzzDecodeBindUTF8(f *testing.F) {
	for _, raw := range []string{"\"\xff\"", "{\"\xff\":1}", "{\"x\":\"\xe2\x82\"}", `"�"`, `"\ufffd"`, `{"�":1,"\ufffd":2}`, `{} []`, `9007199254740993`, `null`, `false`, `[{"x":1}]`} {
		f.Add(raw)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		// Arrange.
		var target any = "unchanged"
		// Act.
		decoded, de := Decode(raw)
		be := Bind(raw, &target)
		// Assert.
		if !utf8.ValidString(raw) && (de == nil || be == nil) {
			t.Fatal("accepted malformed UTF-8")
		}
		if (de == nil) != (be == nil) {
			t.Fatalf("decode=%v bind=%v", de, be)
		}
		if de != nil {
			if target != "unchanged" || decoded != nil {
				t.Fatal("invalid input changed target")
			}
			return
		}
		if !reflect.DeepEqual(decoded, target) {
			t.Fatal("decode/bind mismatch")
		}
	})
}

func TestJSONByteControls(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]any{`"�"`: "�", `"\ufffd"`: "�", `9007199254740993`: json.Number("9007199254740993"), `null`: nil, `false`: false} {
		// Arrange.
		var target any
		// Act.
		v, err := Decode(raw)
		bindErr := Bind(raw, &target)
		// Assert.
		if err != nil || bindErr != nil || target != want || v != want {
			t.Fatal(raw, v, target, err, bindErr)
		}
	}
}
