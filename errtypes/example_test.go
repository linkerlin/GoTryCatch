package errtypes_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/linkerlin/gotrycatch/v3/errtypes"
)

// Mirrors the custom-error example in USAGE.md. It must compile outside errtypes.
type PaymentError struct {
	errtypes.BaseError
	OrderID string `json:"orderId"`
}

func (e PaymentError) Error() string {
	return fmt.Sprintf("payment failed for order %s (at %s:%d)", e.OrderID, e.File, e.Line)
}

func (e PaymentError) ToMap() map[string]interface{} {
	m := e.BaseMap()
	m["type"] = "PaymentError"
	m["orderId"] = e.OrderID
	return m
}

func NewPaymentError(orderID string) PaymentError {
	return PaymentError{BaseError: errtypes.NewBase(), OrderID: orderID}
}

func TestUsageExample_CustomError(t *testing.T) {
	e := NewPaymentError("o1")
	if e.OrderID != "o1" {
		t.Fatalf("OrderID = %s", e.OrderID)
	}
	m := e.ToMap()
	if m["type"] != "PaymentError" || m["orderId"] != "o1" {
		t.Fatalf("ToMap = %v", m)
	}
	if m["file"] == "" || m["line"] == 0 {
		t.Fatalf("BaseMap keys missing: %v", m)
	}
	if !strings.Contains(e.Function, "TestUsageExample_CustomError") {
		t.Fatalf("Function = %s, want the caller of NewPaymentError", e.Function)
	}
	if !strings.Contains(e.Error(), "o1") {
		t.Fatalf("Error() = %s", e.Error())
	}
}
