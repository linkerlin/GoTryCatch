package errors

import (
	"errors"
	"strings"
	"testing"

	"github.com/linkerlin/gotrycatch/v2/errtypes"
)

// Verifies the compatibility layer forwards to errtypes with identical behavior.

func TestForward_AllTypes(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"ValidationError", NewValidationError("f", "m", 1)},
		{"DatabaseError", NewDatabaseError("SELECT", "t", errors.New("cause"))},
		{"NetworkError", NewNetworkError("http://x", 404)},
		{"NetworkTimeoutError", NewNetworkTimeoutError("http://x")},
		{"BusinessLogicError", NewBusinessLogicError("r", "d")},
		{"ConfigError", NewConfigError("k", "v", "r")},
		{"AuthError", NewAuthError("login", "u", "r")},
		{"RateLimitError", NewRateLimitError("res", 1, 2, 3)},
	}
	for _, c := range cases {
		if c.err.Error() == "" {
			t.Errorf("%s: empty Error()", c.name)
		}
	}
}

func TestForward_IdentityWithErrtypes(t *testing.T) {
	// aliases must be the same types so errors.As works across packages
	err := NewDatabaseError("INSERT", "logs", nil)
	var target errtypes.DatabaseError
	if !errors.As(error(err), &target) {
		t.Error("alias types must be identical to errtypes types")
	}
}

type forwardPay struct {
	BaseError
	ID string
}

func newForwardPay(id string) forwardPay {
	return forwardPay{BaseError: NewBase(), ID: id}
}

func TestForward_NewBaseAttribution(t *testing.T) {
	e := newForwardPay("1")
	if !strings.Contains(e.File, "forward_test.go") {
		t.Fatalf("File = %s, want forward_test.go", e.File)
	}
	if !strings.Contains(e.Function, "TestForward_NewBaseAttribution") {
		t.Fatalf("Function = %s, want the test call site", e.Function)
	}
	if len(e.Stack) == 0 || !strings.Contains(e.Stack[0], "TestForward_NewBaseAttribution") {
		t.Fatalf("Stack[0] = %v", e.Stack)
	}
	m := e.BaseMap()
	if m["file"] != e.File {
		t.Fatalf("BaseMap file = %v", m["file"])
	}
}
