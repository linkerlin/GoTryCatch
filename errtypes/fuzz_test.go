package errtypes

import (
	"encoding/json"
	"testing"
)

func FuzzErrorToJSON(f *testing.F) {
	f.Add("email", "invalid\x00\n\"quote\"", 1001)
	f.Add("", "", 0)

	f.Fuzz(func(t *testing.T, field, msg string, code int) {
		err := NewValidationError(field, msg, code)
		data, jsonErr := err.ToJSON()
		if jsonErr != nil {
			t.Fatalf("ToJSON failed: %v", jsonErr)
		}
		var m map[string]interface{}
		if uerr := json.Unmarshal(data, &m); uerr != nil {
			t.Fatalf("ToJSON produced invalid JSON: %v (raw: %q)", uerr, string(data))
		}
		if m["type"] != "ValidationError" {
			t.Fatalf("unexpected type field: %v", m["type"])
		}
	})
}
