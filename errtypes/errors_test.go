package errtypes

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// ============================================
// Edge Case Tests for Error Types
// ============================================

func TestNewBase_Attribution(t *testing.T) {
	// NewBase is exported for user-defined types: with one constructor layer
	// in between, the location must point at the user's call site.
	base := newCustomBase()
	if base.File == "" || base.Line == 0 {
		t.Errorf("Expected File/Line populated, got %s:%d", base.File, base.Line)
	}
	if len(base.Stack) == 0 {
		t.Error("Expected Stack populated")
	}
	if !strings.HasSuffix(base.File, "errors_test.go") {
		t.Errorf("Expected test file attribution, got %s", base.File)
	}
	if !strings.Contains(base.Stack[0], "errors_test.go") {
		t.Errorf("Expected stack to reference test file, got %q", base.Stack[0])
	}
}

type customTestErr struct{ BaseError }

func newCustomBase() BaseError {
	return NewBase()
}

func TestValidationError_EmptyFields(t *testing.T) {
	err := NewValidationError("", "", 0)

	if err.Field != "" {
		t.Errorf("Expected empty field, got %v", err.Field)
	}
	if err.Message != "" {
		t.Errorf("Expected empty message, got %v", err.Message)
	}
	if err.Code != 0 {
		t.Errorf("Expected code 0, got %v", err.Code)
	}

	// Should still have location info
	if err.File == "" {
		t.Error("Expected File to be populated even with empty fields")
	}
}

func TestValidationError_SpecialCharacters(t *testing.T) {
	specialChars := "field\x00with\x01null\x02bytes\n\t\"quotes\""
	err := NewValidationError(specialChars, "message with 中文 and emoji 🎉", 1001)

	// ToJSON should handle special characters
	jsonBytes, jsonErr := err.ToJSON()
	if jsonErr != nil {
		t.Errorf("ToJSON failed with special characters: %v", jsonErr)
	}

	// Verify JSON is valid
	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Errorf("Failed to parse JSON: %v", unmarshalErr)
	}

	// Check that field contains the special chars
	if field, ok := parsed["field"].(string); !ok || !strings.Contains(field, "null") {
		t.Errorf("Field not properly encoded in JSON: %v", parsed["field"])
	}
}

func TestValidationError_VeryLongMessage(t *testing.T) {
	longMessage := strings.Repeat("x", 10000)
	err := NewValidationError("field", longMessage, 1001)

	if err.Message != longMessage {
		t.Errorf("Expected long message to be preserved")
	}

	// ToJSON should handle long messages
	jsonBytes, jsonErr := err.ToJSON()
	if jsonErr != nil {
		t.Errorf("ToJSON failed with long message: %v", jsonErr)
	}
	if len(jsonBytes) < 10000 {
		t.Errorf("Expected JSON to contain full message, got length %d", len(jsonBytes))
	}
}

func TestDatabaseError_NilCause(t *testing.T) {
	err := NewDatabaseError("SELECT", "users", nil)

	if err.Cause != nil {
		t.Errorf("Expected nil cause, got %v", err.Cause)
	}

	// Unwrap should return nil
	if err.Unwrap() != nil {
		t.Error("Expected Unwrap to return nil for nil cause")
	}

	// ToMap should handle nil cause
	m := err.ToMap()
	if m["cause"] != "" {
		t.Errorf("Expected empty cause string in map, got %v", m["cause"])
	}

	// Error() should not panic
	errStr := err.Error()
	if errStr == "" {
		t.Error("Expected non-empty error string")
	}
}

func TestDatabaseError_DeepUnwrap(t *testing.T) {
	cause1 := errors.New("cause1")
	cause2 := &wrappedError{msg: "cause2", cause: cause1}
	cause3 := &wrappedError{msg: "cause3", cause: cause2}

	err := NewDatabaseError("INSERT", "table", cause3)

	// Unwrap returns the immediate cause
	unwrapped := err.Unwrap()
	if unwrapped != cause3 {
		t.Error("Expected Unwrap to return cause3")
	}
}

type wrappedError struct {
	msg   string
	cause error
}

func (e *wrappedError) Error() string { return e.msg }
func (e *wrappedError) Unwrap() error { return e.cause }

func TestNetworkError_ZeroStatusCode(t *testing.T) {
	err := NewNetworkError("http://example.com", 0)

	if err.StatusCode != 0 {
		t.Errorf("Expected status code 0, got %v", err.StatusCode)
	}

	// ToMap should include zero status code
	m := err.ToMap()
	if m["statusCode"] != 0 {
		t.Errorf("Expected statusCode 0 in map, got %v", m["statusCode"])
	}
}

func TestNetworkError_EmptyURL(t *testing.T) {
	err := NewNetworkError("", 404)

	if err.URL != "" {
		t.Errorf("Expected empty URL, got %v", err.URL)
	}

	// Error() should still work
	errStr := err.Error()
	if errStr == "" {
		t.Error("Expected non-empty error string")
	}
}

func TestNetworkTimeoutError_EmptyURL(t *testing.T) {
	err := NewNetworkTimeoutError("")

	if !err.Timeout {
		t.Error("Expected Timeout to be true")
	}
	if err.URL != "" {
		t.Errorf("Expected empty URL, got %v", err.URL)
	}
}

func TestBusinessLogicError_EmptyFields(t *testing.T) {
	err := NewBusinessLogicError("", "")

	if err.Rule != "" || err.Details != "" {
		t.Error("Expected empty fields")
	}

	// Should still have location info
	if err.File == "" {
		t.Error("Expected File to be populated")
	}
}

func TestConfigError_EmptyFields(t *testing.T) {
	err := NewConfigError("", "", "")

	if err.Key != "" || err.Value != "" || err.Reason != "" {
		t.Error("Expected empty fields")
	}

	// ToMap should work
	m := err.ToMap()
	if m["type"] != "ConfigError" {
		t.Errorf("Expected type 'ConfigError', got %v", m["type"])
	}
}

func TestAuthError_EmptyFields(t *testing.T) {
	err := NewAuthError("", "", "")

	if err.Operation != "" || err.User != "" || err.Reason != "" {
		t.Error("Expected empty fields")
	}
}

func TestRateLimitError_ZeroValues(t *testing.T) {
	err := NewRateLimitError("", 0, 0, 0)

	if err.Resource != "" {
		t.Errorf("Expected empty resource, got %v", err.Resource)
	}
	if err.Limit != 0 || err.Current != 0 || err.RetryAfter != 0 {
		t.Error("Expected zero values for limit/current/retryAfter")
	}
}

func TestRateLimitError_ExceededLimit(t *testing.T) {
	err := NewRateLimitError("api", 100, 150, 60)

	if err.Current <= err.Limit {
		t.Error("Expected current > limit for exceeded scenario")
	}

	// Error message should reflect the exceeded state
	errStr := err.Error()
	if !strings.Contains(errStr, "150/100") {
		t.Errorf("Error message should show current/limit: %s", errStr)
	}
}

func TestErrorIs_DifferentTypes(t *testing.T) {
	valErr := NewValidationError("field", "msg", 1001)
	dbErr := NewDatabaseError("SELECT", "table", nil)

	// Is should return false for different types
	if valErr.Is(dbErr) {
		t.Error("Expected Is to return false for different types")
	}
	if dbErr.Is(valErr) {
		t.Error("Expected Is to return false for different types")
	}
}

func TestErrorIs_SameCodeValidation(t *testing.T) {
	err1 := NewValidationError("field1", "msg1", 1001)
	err2 := NewValidationError("field2", "msg2", 1001)

	// Same code should match
	if !err1.Is(err2) {
		t.Error("Expected Is to return true for same error code")
	}
}

func TestErrorIs_ZeroCodeValidation(t *testing.T) {
	err1 := NewValidationError("field1", "msg1", 0)
	err2 := NewValidationError("field2", "msg2", 0)

	// Zero code should not match (per implementation)
	if err1.Is(err2) {
		t.Error("Expected Is to return false for zero error codes")
	}
}

func TestToMap_AllFields(t *testing.T) {
	err := NewValidationError("email", "invalid format", 1001)

	m := err.ToMap()

	// Check all expected fields exist
	expectedFields := []string{"type", "field", "message", "code", "file", "line", "function", "timestamp", "stack"}
	for _, field := range expectedFields {
		if _, ok := m[field]; !ok {
			t.Errorf("Expected field '%s' in ToMap output", field)
		}
	}

	// Verify type is correct
	if m["type"] != "ValidationError" {
		t.Errorf("Expected type 'ValidationError', got %v", m["type"])
	}
}

func TestToJSON_ValidJSON(t *testing.T) {
	err := NewValidationError("field", "message", 1001)

	jsonBytes, jsonErr := err.ToJSON()
	if jsonErr != nil {
		t.Fatalf("ToJSON failed: %v", jsonErr)
	}

	// Verify it's valid JSON
	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Errorf("Failed to unmarshal JSON: %v", unmarshalErr)
	}
}

func TestToJSON_UnicodeSupport(t *testing.T) {
	err := NewValidationError("字段", "错误消息：包含中文和emoji 🔥💯", 999)

	jsonBytes, jsonErr := err.ToJSON()
	if jsonErr != nil {
		t.Fatalf("ToJSON failed: %v", jsonErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Fatalf("Failed to unmarshal JSON: %v", unmarshalErr)
	}

	// Verify Chinese characters are preserved
	if field, ok := parsed["field"].(string); !ok || field != "字段" {
		t.Errorf("Field not properly encoded: %v", parsed["field"])
	}
	if msg, ok := parsed["message"].(string); !ok || !strings.Contains(msg, "emoji") {
		t.Errorf("Message not properly encoded: %v", parsed["message"])
	}
}

func TestStackCapture(t *testing.T) {
	err := NewValidationError("field", "msg", 1001)

	// Stack should not be empty
	if len(err.Stack) == 0 {
		t.Error("Expected non-empty stack trace")
	}

	// Stack should contain function names
	foundTestFunc := false
	for _, frame := range err.Stack {
		if strings.Contains(frame, "TestStackCapture") {
			foundTestFunc = true
			break
		}
	}
	if !foundTestFunc {
		t.Error("Expected stack to contain test function name")
	}
}

func TestTimestamp_Recent(t *testing.T) {
	before := time.Now()
	err := NewValidationError("field", "msg", 1001)
	after := time.Now()

	// Timestamp should be between before and after
	if err.Timestamp.Before(before) || err.Timestamp.After(after) {
		t.Errorf("Timestamp %v not in expected range [%v, %v]", err.Timestamp, before, after)
	}
}

func TestConcurrentErrorCreation(t *testing.T) {
	const goroutines = 100
	var wg sync.WaitGroup
	errs := make(chan ValidationError, goroutines)

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			err := NewValidationError("field", "message", id)
			errs <- err
		}(i)
	}

	wg.Wait()
	close(errs)

	count := 0
	for err := range errs {
		count++
		if err.File == "" {
			t.Error("Expected File to be populated in concurrent creation")
		}
	}

	if count != goroutines {
		t.Errorf("Expected %d errors, got %d", goroutines, count)
	}
}

func TestConcurrentToJSON(t *testing.T) {
	err := NewValidationError("field", "message", 1001)

	const goroutines = 100
	var wg sync.WaitGroup
	results := make(chan []byte, goroutines)

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			jsonBytes, _ := err.ToJSON()
			results <- jsonBytes
		}()
	}

	wg.Wait()
	close(results)

	for jsonBytes := range results {
		if len(jsonBytes) == 0 {
			t.Error("Expected non-empty JSON output")
		}
	}
}

func TestErrorString_Format(t *testing.T) {
	// Test that Error() strings contain key information
	testCases := []struct {
		name     string
		errStr   string
		contains string
	}{
		{"ValidationError", NewValidationError("email", "invalid", 1001).Error(), "email"},
		{"DatabaseError", NewDatabaseError("SELECT", "users", nil).Error(), "users"},
		{"NetworkError", NewNetworkError("http://example.com", 404).Error(), "404"},
		{"NetworkTimeoutError", NewNetworkTimeoutError("http://example.com").Error(), "timeout"},
		{"BusinessLogicError", NewBusinessLogicError("rule1", "details").Error(), "rule1"},
		{"ConfigError", NewConfigError("key", "value", "reason").Error(), "key"},
		{"AuthError", NewAuthError("login", "user", "reason").Error(), "login"},
		{"RateLimitError", NewRateLimitError("api", 100, 150, 60).Error(), "api"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(tc.errStr, tc.contains) {
				t.Errorf("Error string '%s' should contain '%s'", tc.errStr, tc.contains)
			}
		})
	}
}

// ============================================
// Coverage Improvement Tests for Error Types
// ============================================

func TestValidationError_Unwrap(t *testing.T) {
	err := NewValidationError("field", "message", 1001)
	if err.Unwrap() != nil {
		t.Error("ValidationError.Unwrap() should always return nil")
	}
}

func TestValidationError_Is(t *testing.T) {
	err1 := NewValidationError("field", "message", 1001)
	err2 := NewValidationError("other", "other message", 1001)
	err3 := NewValidationError("field", "message", 1002)
	err4 := NewValidationError("field", "message", 0) // zero code

	// Same code should match
	if !err1.Is(err2) {
		t.Error("Errors with same code should match")
	}

	// Different code should not match
	if err1.Is(err3) {
		t.Error("Errors with different codes should not match")
	}

	// Zero code should not match anything
	if err4.Is(err1) {
		t.Error("Error with zero code should not match")
	}

	// Non-ValidationError should not match
	if err1.Is(errors.New("standard error")) {
		t.Error("ValidationError should not match standard error")
	}
}

func TestValidationError_ToMap(t *testing.T) {
	err := NewValidationError("email", "invalid format", 1001)
	m := err.ToMap()

	if m["type"] != "ValidationError" {
		t.Errorf("Expected type ValidationError, got %v", m["type"])
	}
	if m["field"] != "email" {
		t.Errorf("Expected field email, got %v", m["field"])
	}
	if m["message"] != "invalid format" {
		t.Errorf("Expected message 'invalid format', got %v", m["message"])
	}
	if m["code"] != 1001 {
		t.Errorf("Expected code 1001, got %v", m["code"])
	}
	if m["timestamp"] == nil {
		t.Error("Expected timestamp to be set")
	}
}

func TestValidationError_ToJSON(t *testing.T) {
	err := NewValidationError("email", "invalid", 1001)
	jsonBytes, jsonErr := err.ToJSON()

	if jsonErr != nil {
		t.Errorf("ToJSON failed: %v", jsonErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Errorf("Failed to parse JSON: %v", unmarshalErr)
	}
}

func TestDatabaseError_Unwrap(t *testing.T) {
	cause := errors.New("connection failed")
	err := NewDatabaseError("SELECT", "users", cause)

	if err.Unwrap() != cause {
		t.Error("Unwrap should return the cause")
	}
}

func TestDatabaseError_Is(t *testing.T) {
	err1 := NewDatabaseError("SELECT", "users", nil)
	err2 := NewDatabaseError("SELECT", "users", errors.New("different cause"))
	err3 := NewDatabaseError("INSERT", "users", nil)
	err4 := NewDatabaseError("SELECT", "orders", nil)

	// Same operation and table should match
	if !err1.Is(err2) {
		t.Error("Errors with same operation and table should match")
	}

	// Different operation should not match
	if err1.Is(err3) {
		t.Error("Errors with different operations should not match")
	}

	// Different table should not match
	if err1.Is(err4) {
		t.Error("Errors with different tables should not match")
	}

	// Non-DatabaseError should not match
	if err1.Is(errors.New("standard error")) {
		t.Error("DatabaseError should not match standard error")
	}
}

func TestDatabaseError_ToMap(t *testing.T) {
	cause := errors.New("connection failed")
	err := NewDatabaseError("SELECT", "users", cause)
	m := err.ToMap()

	if m["type"] != "DatabaseError" {
		t.Errorf("Expected type DatabaseError, got %v", m["type"])
	}
	if m["operation"] != "SELECT" {
		t.Errorf("Expected operation SELECT, got %v", m["operation"])
	}
	if m["table"] != "users" {
		t.Errorf("Expected table users, got %v", m["table"])
	}
	if m["cause"] != "connection failed" {
		t.Errorf("Expected cause 'connection failed', got %v", m["cause"])
	}
}

func TestDatabaseError_ToJSON(t *testing.T) {
	err := NewDatabaseError("SELECT", "users", errors.New("cause"))
	jsonBytes, jsonErr := err.ToJSON()

	if jsonErr != nil {
		t.Errorf("ToJSON failed: %v", jsonErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Errorf("Failed to parse JSON: %v", unmarshalErr)
	}
}

func TestNetworkError_Unwrap(t *testing.T) {
	err := NewNetworkError("http://example.com", 404)
	if err.Unwrap() != nil {
		t.Error("NetworkError.Unwrap() should always return nil")
	}
}

func TestNetworkError_Is(t *testing.T) {
	err1 := NewNetworkError("http://example.com", 404)
	err500 := NewNetworkError("http://example.com", 500)
	same := NewNetworkError("http://example.com", 404)

	if !err1.Is(same) {
		t.Error("Same URL and status code should match")
	}
	if err1.Is(err500) {
		t.Error("404 and 500 on the same URL must not match")
	}
	if !errors.Is(err1, &NetworkError{URL: "http://example.com", StatusCode: 404}) {
		t.Error("Pointer target with the same URL and status should match")
	}

	err3 := NewNetworkTimeoutError("http://example.com")
	err4 := NewNetworkTimeoutError("http://other.com")

	// Same URL and timeout status should match
	if !err3.Is(NewNetworkTimeoutError("http://example.com")) {
		t.Error("Timeout errors with same URL should match")
	}

	// Different URL should not match
	if err3.Is(err4) {
		t.Error("Timeout errors with different URLs should not match")
	}
	if err1.Is(err3) {
		t.Error("Status error and timeout for the same URL must not match")
	}
	if err1.Is(&NetworkError{URL: err1.URL, StatusCode: err1.StatusCode, Timeout: true}) {
		t.Error("Timeout is part of the match key")
	}

	// Non-NetworkError should not match
	if err1.Is(errors.New("standard error")) {
		t.Error("NetworkError should not match standard error")
	}
}

func TestNetworkError_ToMap(t *testing.T) {
	err := NewNetworkError("http://example.com", 404)
	m := err.ToMap()

	if m["type"] != "NetworkError" {
		t.Errorf("Expected type NetworkError, got %v", m["type"])
	}
	if m["url"] != "http://example.com" {
		t.Errorf("Expected url, got %v", m["url"])
	}
	if m["statusCode"] != 404 {
		t.Errorf("Expected statusCode 404, got %v", m["statusCode"])
	}
	if m["timeout"] != false {
		t.Errorf("Expected timeout false, got %v", m["timeout"])
	}
}

func TestNetworkError_ToJSON(t *testing.T) {
	err := NewNetworkError("http://example.com", 404)
	jsonBytes, jsonErr := err.ToJSON()

	if jsonErr != nil {
		t.Errorf("ToJSON failed: %v", jsonErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Errorf("Failed to parse JSON: %v", unmarshalErr)
	}
}

func TestNetworkTimeoutError_ToMap(t *testing.T) {
	err := NewNetworkTimeoutError("http://example.com")
	m := err.ToMap()

	if m["timeout"] != true {
		t.Errorf("Expected timeout true, got %v", m["timeout"])
	}
}

func TestBusinessLogicError_Unwrap(t *testing.T) {
	err := NewBusinessLogicError("rule", "details")
	if err.Unwrap() != nil {
		t.Error("BusinessLogicError.Unwrap() should always return nil")
	}
}

func TestBusinessLogicError_Is(t *testing.T) {
	err1 := NewBusinessLogicError("rule1", "details1")
	err2 := NewBusinessLogicError("rule1", "details2")
	err3 := NewBusinessLogicError("rule2", "details1")

	// Same rule should match
	if !err1.Is(err2) {
		t.Error("Errors with same rule should match")
	}

	// Different rule should not match
	if err1.Is(err3) {
		t.Error("Errors with different rules should not match")
	}

	// Non-BusinessLogicError should not match
	if err1.Is(errors.New("standard error")) {
		t.Error("BusinessLogicError should not match standard error")
	}
}

func TestBusinessLogicError_ToMap(t *testing.T) {
	err := NewBusinessLogicError("rule1", "violation details")
	m := err.ToMap()

	if m["type"] != "BusinessLogicError" {
		t.Errorf("Expected type BusinessLogicError, got %v", m["type"])
	}
	if m["rule"] != "rule1" {
		t.Errorf("Expected rule rule1, got %v", m["rule"])
	}
	if m["details"] != "violation details" {
		t.Errorf("Expected details, got %v", m["details"])
	}
}

func TestBusinessLogicError_ToJSON(t *testing.T) {
	err := NewBusinessLogicError("rule", "details")
	jsonBytes, jsonErr := err.ToJSON()

	if jsonErr != nil {
		t.Errorf("ToJSON failed: %v", jsonErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Errorf("Failed to parse JSON: %v", unmarshalErr)
	}
}

func TestConfigError_Unwrap(t *testing.T) {
	err := NewConfigError("key", "value", "reason")
	if err.Unwrap() != nil {
		t.Error("ConfigError.Unwrap() should always return nil")
	}
}

func TestConfigError_Is(t *testing.T) {
	err1 := NewConfigError("key1", "value1", "reason1")
	err2 := NewConfigError("key1", "value2", "reason2")
	err3 := NewConfigError("key2", "value1", "reason1")

	// Same key should match
	if !err1.Is(err2) {
		t.Error("Errors with same key should match")
	}

	// Different key should not match
	if err1.Is(err3) {
		t.Error("Errors with different keys should not match")
	}

	// Non-ConfigError should not match
	if err1.Is(errors.New("standard error")) {
		t.Error("ConfigError should not match standard error")
	}
}

func TestConfigError_ToMap(t *testing.T) {
	err := NewConfigError("apiKey", "secret123", "invalid format")
	m := err.ToMap()

	if m["type"] != "ConfigError" {
		t.Errorf("Expected type ConfigError, got %v", m["type"])
	}
	if m["key"] != "apiKey" {
		t.Errorf("Expected key apiKey, got %v", m["key"])
	}
	if m["value"] != "secret123" {
		t.Errorf("Expected value, got %v", m["value"])
	}
	if m["reason"] != "invalid format" {
		t.Errorf("Expected reason, got %v", m["reason"])
	}
}

func TestConfigError_ToJSON(t *testing.T) {
	err := NewConfigError("key", "value", "reason")
	jsonBytes, jsonErr := err.ToJSON()

	if jsonErr != nil {
		t.Errorf("ToJSON failed: %v", jsonErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Errorf("Failed to parse JSON: %v", unmarshalErr)
	}
}

func TestAuthError_Unwrap(t *testing.T) {
	err := NewAuthError("login", "user", "reason")
	if err.Unwrap() != nil {
		t.Error("AuthError.Unwrap() should always return nil")
	}
}

func TestAuthError_Is(t *testing.T) {
	err1 := NewAuthError("login", "user1", "reason1")
	err2 := NewAuthError("login", "user2", "reason2")
	err3 := NewAuthError("logout", "user1", "reason1")

	// Same operation should match
	if !err1.Is(err2) {
		t.Error("Errors with same operation should match")
	}

	// Different operation should not match
	if err1.Is(err3) {
		t.Error("Errors with different operations should not match")
	}

	// Non-AuthError should not match
	if err1.Is(errors.New("standard error")) {
		t.Error("AuthError should not match standard error")
	}
}

func TestAuthError_ToMap(t *testing.T) {
	err := NewAuthError("token_verify", "john@example.com", "expired token")
	m := err.ToMap()

	if m["type"] != "AuthError" {
		t.Errorf("Expected type AuthError, got %v", m["type"])
	}
	if m["operation"] != "token_verify" {
		t.Errorf("Expected operation token_verify, got %v", m["operation"])
	}
	if m["user"] != "john@example.com" {
		t.Errorf("Expected user, got %v", m["user"])
	}
	if m["reason"] != "expired token" {
		t.Errorf("Expected reason, got %v", m["reason"])
	}
}

func TestAuthError_ToJSON(t *testing.T) {
	err := NewAuthError("login", "user", "reason")
	jsonBytes, jsonErr := err.ToJSON()

	if jsonErr != nil {
		t.Errorf("ToJSON failed: %v", jsonErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Errorf("Failed to parse JSON: %v", unmarshalErr)
	}
}

func TestRateLimitError_Unwrap(t *testing.T) {
	err := NewRateLimitError("api", 100, 150, 60)
	if err.Unwrap() != nil {
		t.Error("RateLimitError.Unwrap() should always return nil")
	}
}

func TestRateLimitError_Is(t *testing.T) {
	err1 := NewRateLimitError("api", 100, 150, 60)
	err2 := NewRateLimitError("api", 200, 250, 30)
	err3 := NewRateLimitError("other", 100, 150, 60)

	// Same resource should match
	if !err1.Is(err2) {
		t.Error("Errors with same resource should match")
	}

	// Different resource should not match
	if err1.Is(err3) {
		t.Error("Errors with different resources should not match")
	}

	// Non-RateLimitError should not match
	if err1.Is(errors.New("standard error")) {
		t.Error("RateLimitError should not match standard error")
	}
}

func TestRateLimitError_ToMap(t *testing.T) {
	err := NewRateLimitError("/api/v1/users", 100, 150, 60)
	m := err.ToMap()

	if m["type"] != "RateLimitError" {
		t.Errorf("Expected type RateLimitError, got %v", m["type"])
	}
	if m["resource"] != "/api/v1/users" {
		t.Errorf("Expected resource, got %v", m["resource"])
	}
	if m["limit"] != 100 {
		t.Errorf("Expected limit 100, got %v", m["limit"])
	}
	if m["current"] != 150 {
		t.Errorf("Expected current 150, got %v", m["current"])
	}
	if m["retryAfter"] != 60 {
		t.Errorf("Expected retryAfter 60, got %v", m["retryAfter"])
	}
}

func TestRateLimitError_ToJSON(t *testing.T) {
	err := NewRateLimitError("api", 100, 150, 60)
	jsonBytes, jsonErr := err.ToJSON()

	if jsonErr != nil {
		t.Errorf("ToJSON failed: %v", jsonErr)
	}

	var parsed map[string]interface{}
	if unmarshalErr := json.Unmarshal(jsonBytes, &parsed); unmarshalErr != nil {
		t.Errorf("Failed to parse JSON: %v", unmarshalErr)
	}
}

// ============================================
// captureCaller defensive branches
// ============================================

func TestIs_PointerTargets(t *testing.T) {
	val := NewValidationError("email", "bad", 1001)
	if !errors.Is(val, &ValidationError{Code: 1001}) {
		t.Error("pointer ValidationError with the same code should match")
	}
	if errors.Is(val, (*ValidationError)(nil)) {
		t.Error("nil pointer target must not match")
	}
	if errors.Is(NewValidationError("a", "b", 0), &ValidationError{Code: 0}) {
		t.Error("code 0 must not match, including pointer targets")
	}

	db := NewDatabaseError("SELECT", "users", errors.New("cause"))
	if !errors.Is(db, &DatabaseError{Operation: "SELECT", Table: "users"}) {
		t.Error("pointer DatabaseError should match on operation and table")
	}
	if !errors.Is(NewBusinessLogicError("rule", "one"), &BusinessLogicError{Rule: "rule"}) {
		t.Error("pointer BusinessLogicError should match on rule")
	}
	if !errors.Is(NewConfigError("k", "v", "r"), &ConfigError{Key: "k"}) {
		t.Error("pointer ConfigError should match on key")
	}
	if !errors.Is(NewAuthError("login", "u", "r"), &AuthError{Operation: "login"}) {
		t.Error("pointer AuthError should match on operation")
	}
	if !errors.Is(NewRateLimitError("api", 1, 2, 3), &RateLimitError{Resource: "api"}) {
		t.Error("pointer RateLimitError should match on resource")
	}
}

func TestIs_NilTarget(t *testing.T) {
	cases := []error{
		NewValidationError("f", "m", 1),
		NewDatabaseError("SELECT", "users", errors.New("cause")),
		NewNetworkError("http://example.com", 404),
		NewNetworkTimeoutError("http://example.com"),
		NewBusinessLogicError("rule", "details"),
		NewConfigError("k", "v", "reason"),
		NewAuthError("login", "user", "reason"),
		NewRateLimitError("api", 1, 2, 3),
	}
	for _, err := range cases {
		if errors.Is(err, nil) {
			t.Errorf("%T matched a nil target", err)
		}
		// errors.Is returns before calling Is when the target is nil.
		// Call the method so the nil-target guard inside matchIs stays locked.
		if err.(interface{ Is(error) bool }).Is(nil) {
			t.Errorf("%T.Is(nil) = true", err)
		}
	}
	val := NewValidationError("email", "bad", 1001)
	if val.Is(&DatabaseError{Operation: "SELECT", Table: "users"}) {
		t.Error("pointer of another error type must not match")
	}
	if val.Is(errors.New("plain")) {
		t.Error("plain error must not match")
	}
}

func TestCaptureCaller_DefensiveBranches(t *testing.T) {
	// 越界 skip：runtime.Callers 返回 0 帧 → "unknown" 兜底
	b := newBase(100000)
	if b.File != "unknown" || b.Line != 0 || b.Function != "unknown" || len(b.Stack) != 0 {
		t.Errorf("Expected unknown/0/unknown/empty stack for out-of-range skip, got %q:%d:%q stack=%v", b.File, b.Line, b.Function, b.Stack)
	}
}

// ============================================
// v2.4: MarshalJSON, slog.LogValuer, WithCause
// ============================================

var (
	_ json.Marshaler = ValidationError{}
	_ json.Marshaler = DatabaseError{}
	_ json.Marshaler = NetworkError{}
	_ json.Marshaler = BusinessLogicError{}
	_ json.Marshaler = ConfigError{}
	_ json.Marshaler = AuthError{}
	_ json.Marshaler = RateLimitError{}

	_ slog.LogValuer = ValidationError{}
	_ slog.LogValuer = DatabaseError{}
	_ slog.LogValuer = NetworkError{}
	_ slog.LogValuer = BusinessLogicError{}
	_ slog.LogValuer = ConfigError{}
	_ slog.LogValuer = AuthError{}
	_ slog.LogValuer = RateLimitError{}
)

func TestMarshalJSON_MatchesToJSON(t *testing.T) {
	cause := errors.New("dial tcp timeout")
	all := []struct {
		name  string
		err   interface{ ToJSON() ([]byte, error) }
		cause string
	}{
		{"ValidationError", NewValidationError("email", "bad", 1001), ""},
		{"DatabaseError", NewDatabaseError("SELECT", "users", cause), cause.Error()},
		{"NetworkError", NewNetworkError("https://api.example.com", 502).WithCause(cause), cause.Error()},
		{"BusinessLogicError", NewBusinessLogicError("quota", "exceeded"), ""},
		{"ConfigError", NewConfigError("port", "***", "invalid").WithCause(cause), cause.Error()},
		{"AuthError", NewAuthError("login", "alice", "bad token").WithCause(cause), cause.Error()},
		{"RateLimitError", NewRateLimitError("/v1", 10, 12, 30), ""},
	}

	for _, tc := range all {
		t.Run(tc.name, func(t *testing.T) {
			want, err := tc.err.ToJSON()
			if err != nil {
				t.Fatalf("ToJSON failed: %v", err)
			}
			got, err := json.Marshal(tc.err)
			if err != nil {
				t.Fatalf("json.Marshal failed: %v", err)
			}
			if string(got) != string(want) {
				t.Fatalf("json.Marshal != ToJSON:\ngot:  %s\nwant: %s", got, want)
			}
			var parsed map[string]interface{}
			if err := json.Unmarshal(got, &parsed); err != nil {
				t.Fatalf("Unmarshal failed: %v", err)
			}
			if parsed["type"] != tc.name {
				t.Errorf("type = %v, want %s", parsed["type"], tc.name)
			}
			if tc.cause != "" && parsed["cause"] != tc.cause {
				t.Errorf("cause = %v, want %q", parsed["cause"], tc.cause)
			}
		})
	}
}

func TestLogValue_SlogJSON(t *testing.T) {
	cause := errors.New("root io error")
	cases := []struct {
		name     string
		err      slog.LogValuer
		hasCause bool
		hasStack bool
	}{
		{"ValidationError", NewValidationError("field", "msg", 1), false, true},
		{"DatabaseError", NewDatabaseError("INSERT", "orders", cause), true, true},
		{"NetworkError", NewNetworkTimeoutError("https://x").WithCause(cause), true, true},
		{"BusinessLogicError", NewBusinessLogicError("rule", "details"), false, true},
		{"ConfigError", NewConfigError("key", "***", "bad").WithCause(cause), true, true},
		{"AuthError", NewAuthError("verify", "u1", "expired").WithCause(cause), true, true},
		{"RateLimitError", NewRateLimitError("api", 5, 6, 10), false, true},
		{"ValidationError", ValidationError{Field: "f"}, false, false}, // empty stack branch
	}

	for _, tc := range cases {
		var buf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&buf, nil))
		logger.Error("operation failed", "err", tc.err)

		var rec map[string]interface{}
		if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
			t.Fatalf("%s: invalid slog json %q: %v", tc.name, buf.String(), err)
		}
		errObj, ok := rec["err"].(map[string]interface{})
		if !ok {
			t.Fatalf("%s: missing err group in slog output: %v", tc.name, rec)
		}
		if errObj["type"] != tc.name {
			t.Errorf("%s: err.type = %v", tc.name, errObj["type"])
		}
		if tc.hasCause && errObj["cause"] != cause.Error() {
			t.Errorf("%s: err.cause = %v, want %q", tc.name, errObj["cause"], cause.Error())
		}
		if !tc.hasCause {
			if _, exists := errObj["cause"]; exists {
				t.Errorf("%s: unexpected cause field", tc.name)
			}
		}
		if tc.hasStack {
			if _, exists := errObj["stack"]; !exists {
				t.Errorf("%s: expected stack field", tc.name)
			}
		} else if _, exists := errObj["stack"]; exists {
			t.Errorf("%s: empty stack should be omitted", tc.name)
		}
	}
}

func TestWithCause_UnwrapAndError(t *testing.T) {
	sentinel := errors.New("underlying cause")

	// NetworkError HTTP + Timeout with cause
	neBase := NewNetworkError("https://svc", 503)
	ne := neBase.WithCause(sentinel)
	if neBase.Unwrap() != nil {
		t.Fatal("WithCause must not mutate original value")
	}
	if !errors.Is(ne, sentinel) || ne.Unwrap() != sentinel {
		t.Fatalf("NetworkError Unwrap failed: %v", ne.Unwrap())
	}
	if !strings.Contains(ne.Error(), "503") || !strings.Contains(ne.Error(), sentinel.Error()) {
		t.Fatalf("NetworkError.Error() = %q", ne.Error())
	}
	if ne.ToMap()["cause"] != sentinel.Error() {
		t.Fatalf("NetworkError.ToMap cause = %v", ne.ToMap()["cause"])
	}
	neTimeout := NewNetworkTimeoutError("https://svc").WithCause(sentinel)
	if !strings.Contains(neTimeout.Error(), "timeout") || !strings.Contains(neTimeout.Error(), sentinel.Error()) {
		t.Fatalf("NetworkTimeoutError.Error() = %q", neTimeout.Error())
	}

	// ConfigError with cause
	ceBase := NewConfigError("db.dsn", "***", "parse failed")
	ce := ceBase.WithCause(sentinel)
	if ceBase.Unwrap() != nil || !errors.Is(ce, sentinel) {
		t.Fatal("ConfigError WithCause failed")
	}
	if !strings.Contains(ce.Error(), sentinel.Error()) || ce.ToMap()["cause"] != sentinel.Error() {
		t.Fatalf("ConfigError text/map = %q / %v", ce.Error(), ce.ToMap())
	}

	// AuthError with cause
	aeBase := NewAuthError("token_verify", "bob", "bad sig")
	ae := aeBase.WithCause(sentinel)
	if aeBase.Unwrap() != nil || !errors.Is(ae, sentinel) {
		t.Fatal("AuthError WithCause failed")
	}
	if !strings.Contains(ae.Error(), sentinel.Error()) || ae.ToMap()["cause"] != sentinel.Error() {
		t.Fatalf("AuthError text/map = %q / %v", ae.Error(), ae.ToMap())
	}
}

func TestIs_ZeroValueGuard(t *testing.T) {
	cases := []struct {
		name string
		a    error
		b    error
	}{
		{"ValidationError", NewValidationError("a", "b", 0), &ValidationError{}},
		{"DatabaseError_both_empty", NewDatabaseError("", "", nil), &DatabaseError{}},
		{"DatabaseError_empty_op", NewDatabaseError("", "users", nil), NewDatabaseError("", "users", nil)},
		{"DatabaseError_empty_table", NewDatabaseError("SELECT", "", nil), NewDatabaseError("SELECT", "", nil)},
		{"NetworkError", NewNetworkError("", 404), &NetworkError{StatusCode: 404}},
		{"NetworkTimeoutError", NewNetworkTimeoutError(""), &NetworkError{Timeout: true}},
		{"BusinessLogicError", NewBusinessLogicError("", "d"), &BusinessLogicError{}},
		{"ConfigError", NewConfigError("", "v", "r"), &ConfigError{}},
		{"AuthError", NewAuthError("", "u", "r"), &AuthError{}},
		{"RateLimitError", NewRateLimitError("", 1, 2, 3), &RateLimitError{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if errors.Is(tc.a, tc.b) {
				t.Errorf("%s: zero/empty key must not match", tc.name)
			}
		})
	}
}
