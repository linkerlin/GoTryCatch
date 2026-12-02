// Package errtypes provides common error types that can be used with the gotrycatch library.
//
// This package includes pre-defined error types for common scenarios like validation,
// database operations, network operations, and business logic violations.
//
// All error types support:
//   - Call stack tracing
//   - Error chains (Unwrap/Is/As)
//   - Structured output (ToMap/ToJSON)
//   - Timestamp recording
//
// To define your own error type, embed BaseError, implement Error/Is/ToMap,
// call NewBase in your constructor, and start ToMap from BaseMap.
// See USAGE.md for a complete example.
package errtypes

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"runtime"
	"time"
)

// ============================================
// Base error infrastructure
// ============================================

// BaseError carries the location and stack information shared by all error
// types in this package. Embed it in your own error types to get File/Line/
// Function/Timestamp/Stack fields for free.
type BaseError struct {
	File      string    `json:"file"`      // Source file name
	Line      int       `json:"line"`      // Line number
	Function  string    `json:"function"`  // Function name
	Timestamp time.Time `json:"timestamp"` // When error occurred
	Stack     []string  `json:"stack"`     // Call stack trace
}

// newBase captures the caller context in a single stack walk.
// skip follows runtime.Caller semantics: newBase(1) attributes the error to
// the caller of the constructor that calls newBase.
//
//go:noinline
func newBase(skip int) BaseError {
	const maxDepth = 32
	var pcs [maxDepth]uintptr
	n := runtime.Callers(skip+2, pcs[:])
	if n == 0 {
		return BaseError{
			File:      "unknown",
			Line:      0,
			Function:  "unknown",
			Timestamp: time.Now(),
		}
	}

	file := "unknown"
	line := 0
	fn := "unknown"
	stack := make([]string, 0, n)

	frames := runtime.CallersFrames(pcs[:n])
	first := true
	for {
		frame, more := frames.Next()
		frameFn := frame.Function
		if frameFn == "" {
			frameFn = "unknown"
		}
		if first {
			file = frame.File
			line = frame.Line
			fn = frameFn
			first = false
		}
		stack = append(stack, fmt.Sprintf("%s:%d %s", frame.File, frame.Line, frameFn))
		if !more {
			break
		}
	}

	return BaseError{
		File:      file,
		Line:      line,
		Function:  fn,
		Timestamp: time.Now(),
		Stack:     stack,
	}
}

// NewBase captures the caller's location and stack. Use it in custom error
// constructors outside this package so File/Line/Stack are attributed to the
// user's call site (the caller of your constructor):
//
//	type PaymentError struct {
//		errtypes.BaseError
//		OrderID string `json:"orderId"`
//	}
//
//	func NewPaymentError(orderID string) PaymentError {
//		return PaymentError{BaseError: errtypes.NewBase(), OrderID: orderID}
//	}
func NewBase() BaseError {
	return newBase(2)
}

// Unwrap returns nil; BaseError has no underlying error. Types with a cause
// (e.g. DatabaseError) shadow this with their own implementation.
func (e BaseError) Unwrap() error {
	return nil
}

// BaseMap returns the map keys shared by all error types' ToMap output:
// file, line, function, timestamp (RFC3339), and stack.
// Stack entries are absolute paths; trim them before shipping logs.
func (e BaseError) BaseMap() map[string]interface{} {
	return map[string]interface{}{
		"file":      e.File,
		"line":      e.Line,
		"function":  e.Function,
		"timestamp": e.Timestamp.Format(time.RFC3339),
		"stack":     e.Stack,
	}
}

func (e BaseError) logValue(errType string, cause error, extra ...slog.Attr) slog.Value {
	attrs := make([]slog.Attr, 0, 7+len(extra))
	attrs = append(attrs, slog.String("type", errType))
	attrs = append(attrs, extra...)
	if cause != nil {
		attrs = append(attrs, slog.String("cause", cause.Error()))
	}
	attrs = append(attrs,
		slog.String("file", e.File),
		slog.Int("line", e.Line),
		slog.String("function", e.Function),
		slog.Time("timestamp", e.Timestamp),
	)
	if len(e.Stack) > 0 {
		attrs = append(attrs, slog.Any("stack", e.Stack))
	}
	return slog.GroupValue(attrs...)
}

// matchIs compares target as T or *T using eq. A nil pointer does not match.
// A type switch cannot name *T when T is a type parameter, so the pointer
// form is unwrapped with reflect before the same comparison.
func matchIs[T any](e T, target error, eq func(T, T) bool) bool {
	if target == nil {
		return false
	}
	if t, ok := target.(T); ok {
		return eq(e, t)
	}
	rv := reflect.ValueOf(target)
	if rv.Kind() == reflect.Ptr && !rv.IsNil() {
		if t, ok := rv.Elem().Interface().(T); ok {
			return eq(e, t)
		}
	}
	return false
}

// ============================================
// ValidationError - Data validation errors
// ============================================

// ValidationError represents an error that occurs during data validation.
// Fields:
//   - Field: the field name that failed validation
//   - Message: human-readable error message
//   - Code: error code for programmatic handling
//   - BaseError: File, Line, Function, Timestamp, Stack
type ValidationError struct {
	BaseError
	Field   string `json:"field"`   // Field that failed validation
	Message string `json:"message"` // Human-readable error message
	Code    int    `json:"code"`    // Error code for programmatic handling
}

func (e ValidationError) Error() string {
	return fmt.Sprintf("validation error [%d] on field '%s': %s (at %s:%d)", e.Code, e.Field, e.Message, e.File, e.Line)
}

// Is reports whether target is a ValidationError, or a pointer to one, with the
// same non-zero Code. Field and Message are ignored. A Code of 0 never matches,
// so unset codes do not compare equal.
func (e ValidationError) Is(target error) bool {
	return matchIs(e, target, func(a, b ValidationError) bool {
		return a.Code != 0 && a.Code == b.Code
	})
}

// ToMap returns structured error information for Agent parsing.
func (e ValidationError) ToMap() map[string]interface{} {
	m := e.BaseMap()
	m["type"] = "ValidationError"
	m["field"] = e.Field
	m["message"] = e.Message
	m["code"] = e.Code
	return m
}

// ToJSON returns JSON-formatted error information.
func (e ValidationError) ToJSON() ([]byte, error) {
	return json.Marshal(e.ToMap())
}

// MarshalJSON implements json.Marshaler so encoding/json produces the same
// structured output as ToJSON.
func (e ValidationError) MarshalJSON() ([]byte, error) {
	return e.ToJSON()
}

// LogValue implements slog.LogValuer for structured zero-dependency logging.
func (e ValidationError) LogValue() slog.Value {
	return e.logValue("ValidationError", nil,
		slog.String("field", e.Field),
		slog.String("message", e.Message),
		slog.Int("code", e.Code),
	)
}

// NewValidationError creates a new ValidationError with automatic stack capture.
func NewValidationError(field, message string, code int) ValidationError {
	return ValidationError{
		BaseError: newBase(1),
		Field:     field,
		Message:   message,
		Code:      code,
	}
}

// ============================================
// DatabaseError - Database operation errors
// ============================================

// DatabaseError represents an error that occurs during database operations.
// Fields:
//   - Operation: the database operation that failed (SELECT, INSERT, UPDATE, DELETE)
//   - Table: the table involved in the operation
//   - Cause: the underlying error
//   - BaseError: File, Line, Function, Timestamp, Stack
type DatabaseError struct {
	BaseError
	Operation string `json:"operation"` // Database operation (SELECT, INSERT, UPDATE, DELETE)
	Table     string `json:"table"`     // Table name involved
	Cause     error  `json:"cause"`     // Underlying error
}

func (e DatabaseError) Error() string {
	return fmt.Sprintf("database error during %s on table '%s': %v (at %s:%d)", e.Operation, e.Table, e.Cause, e.File, e.Line)
}

// Unwrap returns the underlying cause error.
func (e DatabaseError) Unwrap() error {
	return e.Cause
}

// Is reports whether target is a DatabaseError, or a pointer to one, with the
// same non-empty Operation and Table. Cause is ignored. Empty Operation or Table
// never matches so zero values do not compare equal.
func (e DatabaseError) Is(target error) bool {
	return matchIs(e, target, func(a, b DatabaseError) bool {
		return a.Operation != "" && a.Table != "" && a.Operation == b.Operation && a.Table == b.Table
	})
}

// ToMap returns structured error information.
func (e DatabaseError) ToMap() map[string]interface{} {
	causeStr := ""
	if e.Cause != nil {
		causeStr = e.Cause.Error()
	}
	m := e.BaseMap()
	m["type"] = "DatabaseError"
	m["operation"] = e.Operation
	m["table"] = e.Table
	m["cause"] = causeStr
	return m
}

// ToJSON returns JSON-formatted error information.
func (e DatabaseError) ToJSON() ([]byte, error) {
	return json.Marshal(e.ToMap())
}

// MarshalJSON implements json.Marshaler so encoding/json emits the string cause
// and type metadata rather than an empty struct for Cause.
func (e DatabaseError) MarshalJSON() ([]byte, error) {
	return e.ToJSON()
}

// LogValue implements slog.LogValuer for structured zero-dependency logging.
func (e DatabaseError) LogValue() slog.Value {
	return e.logValue("DatabaseError", e.Cause,
		slog.String("operation", e.Operation),
		slog.String("table", e.Table),
	)
}

// NewDatabaseError creates a new DatabaseError with automatic stack capture.
func NewDatabaseError(operation, table string, cause error) DatabaseError {
	return DatabaseError{
		BaseError: newBase(1),
		Operation: operation,
		Table:     table,
		Cause:     cause,
	}
}

// ============================================
// NetworkError - Network operation errors
// ============================================

// NetworkError represents an error that occurs during network operations.
// Fields:
//   - URL: the requested URL
//   - StatusCode: HTTP status code (if applicable)
//   - Timeout: whether the error was caused by a timeout
//   - BaseError: File, Line, Function, Timestamp, Stack
type NetworkError struct {
	BaseError
	URL        string `json:"url"`        // Requested URL
	StatusCode int    `json:"statusCode"` // HTTP status code (if applicable)
	Timeout    bool   `json:"timeout"`    // Whether caused by timeout
	Cause      error  `json:"-"`          // Optional underlying cause (e.g. net.OpError)
}

func (e NetworkError) Error() string {
	if e.Timeout {
		if e.Cause != nil {
			return fmt.Sprintf("network timeout when accessing %s: %v (at %s:%d)", e.URL, e.Cause, e.File, e.Line)
		}
		return fmt.Sprintf("network timeout when accessing %s (at %s:%d)", e.URL, e.File, e.Line)
	}
	if e.Cause != nil {
		return fmt.Sprintf("network error %d when accessing %s: %v (at %s:%d)", e.StatusCode, e.URL, e.Cause, e.File, e.Line)
	}
	return fmt.Sprintf("network error %d when accessing %s (at %s:%d)", e.StatusCode, e.URL, e.File, e.Line)
}

// Unwrap returns the optional underlying cause error attached via WithCause.
func (e NetworkError) Unwrap() error {
	return e.Cause
}

// WithCause returns a copy of e with Cause set so errors.Is and errors.As
// can traverse underlying transport errors.
func (e NetworkError) WithCause(cause error) NetworkError {
	e.Cause = cause
	return e
}

// Is reports whether target is a NetworkError, or a pointer to one, with the
// same non-empty URL, Timeout, and StatusCode. A 404 and a 500 for the same URL
// do not match, and an empty URL never matches.
func (e NetworkError) Is(target error) bool {
	return matchIs(e, target, func(a, b NetworkError) bool {
		return a.URL != "" && a.URL == b.URL && a.Timeout == b.Timeout && a.StatusCode == b.StatusCode
	})
}

// ToMap returns structured error information.
func (e NetworkError) ToMap() map[string]interface{} {
	m := e.BaseMap()
	m["type"] = "NetworkError"
	m["url"] = e.URL
	m["statusCode"] = e.StatusCode
	m["timeout"] = e.Timeout
	if e.Cause != nil {
		m["cause"] = e.Cause.Error()
	}
	return m
}

// ToJSON returns JSON-formatted error information.
func (e NetworkError) ToJSON() ([]byte, error) {
	return json.Marshal(e.ToMap())
}

// MarshalJSON implements json.Marshaler so encoding/json produces the same
// structured output as ToJSON.
func (e NetworkError) MarshalJSON() ([]byte, error) {
	return e.ToJSON()
}

// LogValue implements slog.LogValuer for structured zero-dependency logging.
func (e NetworkError) LogValue() slog.Value {
	return e.logValue("NetworkError", e.Cause,
		slog.String("url", e.URL),
		slog.Int("statusCode", e.StatusCode),
		slog.Bool("timeout", e.Timeout),
	)
}

// NewNetworkError creates a new NetworkError with a status code and automatic stack capture.
func NewNetworkError(url string, statusCode int) NetworkError {
	return NetworkError{
		BaseError:  newBase(1),
		URL:        url,
		StatusCode: statusCode,
	}
}

// NewNetworkTimeoutError creates a new NetworkError for timeout scenarios with automatic stack capture.
func NewNetworkTimeoutError(url string) NetworkError {
	return NetworkError{
		BaseError: newBase(1),
		URL:       url,
		Timeout:   true,
	}
}

// ============================================
// BusinessLogicError - Business rule violations
// ============================================

// BusinessLogicError represents an error that occurs due to business rule violations.
// Fields:
//   - Rule: the name of the violated business rule
//   - Details: detailed information about the violation
//   - BaseError: File, Line, Function, Timestamp, Stack
type BusinessLogicError struct {
	BaseError
	Rule    string `json:"rule"`    // Violated business rule name
	Details string `json:"details"` // Violation details
}

func (e BusinessLogicError) Error() string {
	return fmt.Sprintf("business rule violation: %s - %s (at %s:%d)", e.Rule, e.Details, e.File, e.Line)
}

// Is reports whether target is a BusinessLogicError, or a pointer to one, with
// the same non-empty Rule. Details are ignored. Empty Rule never matches.
func (e BusinessLogicError) Is(target error) bool {
	return matchIs(e, target, func(a, b BusinessLogicError) bool {
		return a.Rule != "" && a.Rule == b.Rule
	})
}

// ToMap returns structured error information.
func (e BusinessLogicError) ToMap() map[string]interface{} {
	m := e.BaseMap()
	m["type"] = "BusinessLogicError"
	m["rule"] = e.Rule
	m["details"] = e.Details
	return m
}

// ToJSON returns JSON-formatted error information.
func (e BusinessLogicError) ToJSON() ([]byte, error) {
	return json.Marshal(e.ToMap())
}

// MarshalJSON implements json.Marshaler so encoding/json produces the same
// structured output as ToJSON.
func (e BusinessLogicError) MarshalJSON() ([]byte, error) {
	return e.ToJSON()
}

// LogValue implements slog.LogValuer for structured zero-dependency logging.
func (e BusinessLogicError) LogValue() slog.Value {
	return e.logValue("BusinessLogicError", nil,
		slog.String("rule", e.Rule),
		slog.String("details", e.Details),
	)
}

// NewBusinessLogicError creates a new BusinessLogicError with automatic stack capture.
func NewBusinessLogicError(rule, details string) BusinessLogicError {
	return BusinessLogicError{
		BaseError: newBase(1),
		Rule:      rule,
		Details:   details,
	}
}

// ============================================
// ConfigError - Configuration errors
// ============================================

// ConfigError represents an error that occurs during configuration loading or parsing.
// Security note: Value is included in Error(), ToMap(), ToJSON(), and slog output.
// Redact secrets (passwords, tokens, API keys) before passing them to NewConfigError.
// Fields:
//   - Key: the configuration key name
//   - Value: the configuration value (redact sensitive values)
//   - Reason: the error reason
//   - Cause: optional underlying error (attached via WithCause)
//   - BaseError: File, Line, Function, Timestamp, Stack
type ConfigError struct {
	BaseError
	Key    string `json:"key"`    // Configuration key name
	Value  string `json:"value"`  // Configuration value (redact sensitive secrets)
	Reason string `json:"reason"` // Error reason
	Cause  error  `json:"-"`      // Optional underlying cause
}

func (e ConfigError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("config error on key '%s': %s: %v (value: %q, at %s:%d)", e.Key, e.Reason, e.Cause, e.Value, e.File, e.Line)
	}
	return fmt.Sprintf("config error on key '%s': %s (value: %q, at %s:%d)", e.Key, e.Reason, e.Value, e.File, e.Line)
}

// Unwrap returns the optional underlying cause error attached via WithCause.
func (e ConfigError) Unwrap() error {
	return e.Cause
}

// WithCause returns a copy of e with Cause set so errors.Is and errors.As
// can traverse underlying parsing or I/O errors.
func (e ConfigError) WithCause(cause error) ConfigError {
	e.Cause = cause
	return e
}

// Is reports whether target is a ConfigError, or a pointer to one, with the
// same non-empty Key. Value and Reason are ignored. Empty Key never matches.
func (e ConfigError) Is(target error) bool {
	return matchIs(e, target, func(a, b ConfigError) bool {
		return a.Key != "" && a.Key == b.Key
	})
}

// ToMap returns structured error information.
func (e ConfigError) ToMap() map[string]interface{} {
	m := e.BaseMap()
	m["type"] = "ConfigError"
	m["key"] = e.Key
	m["value"] = e.Value
	m["reason"] = e.Reason
	if e.Cause != nil {
		m["cause"] = e.Cause.Error()
	}
	return m
}

// ToJSON returns JSON-formatted error information.
func (e ConfigError) ToJSON() ([]byte, error) {
	return json.Marshal(e.ToMap())
}

// MarshalJSON implements json.Marshaler so encoding/json produces the same
// structured output as ToJSON.
func (e ConfigError) MarshalJSON() ([]byte, error) {
	return e.ToJSON()
}

// LogValue implements slog.LogValuer for structured zero-dependency logging.
func (e ConfigError) LogValue() slog.Value {
	return e.logValue("ConfigError", e.Cause,
		slog.String("key", e.Key),
		slog.String("value", e.Value),
		slog.String("reason", e.Reason),
	)
}

// NewConfigError creates a new ConfigError with automatic stack capture.
// Pass a redacted placeholder (e.g. "***") for value when key holds credentials or tokens.
func NewConfigError(key, value, reason string) ConfigError {
	return ConfigError{
		BaseError: newBase(1),
		Key:       key,
		Value:     value,
		Reason:    reason,
	}
}

// ============================================
// AuthError - Authentication/Authorization errors
// ============================================

// AuthError represents an error that occurs during authentication or authorization.
// Fields:
//   - Operation: the auth operation type (login, token_verify, permission_check)
//   - User: the user identifier
//   - Reason: the error reason
//   - Cause: optional underlying error (attached via WithCause)
//   - BaseError: File, Line, Function, Timestamp, Stack
type AuthError struct {
	BaseError
	Operation string `json:"operation"` // Auth operation type (login, token_verify, permission_check)
	User      string `json:"user"`      // User identifier
	Reason    string `json:"reason"`    // Error reason
	Cause     error  `json:"-"`         // Optional underlying cause
}

func (e AuthError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("auth error during %s for user '%s': %s: %v (at %s:%d)", e.Operation, e.User, e.Reason, e.Cause, e.File, e.Line)
	}
	return fmt.Sprintf("auth error during %s for user '%s': %s (at %s:%d)", e.Operation, e.User, e.Reason, e.File, e.Line)
}

// Unwrap returns the optional underlying cause error attached via WithCause.
func (e AuthError) Unwrap() error {
	return e.Cause
}

// WithCause returns a copy of e with Cause set so errors.Is and errors.As
// can traverse underlying token or verification errors.
func (e AuthError) WithCause(cause error) AuthError {
	e.Cause = cause
	return e
}

// Is reports whether target is an AuthError, or a pointer to one, with the
// same non-empty Operation. User and Reason are ignored. Empty Operation never matches.
func (e AuthError) Is(target error) bool {
	return matchIs(e, target, func(a, b AuthError) bool {
		return a.Operation != "" && a.Operation == b.Operation
	})
}

// ToMap returns structured error information.
func (e AuthError) ToMap() map[string]interface{} {
	m := e.BaseMap()
	m["type"] = "AuthError"
	m["operation"] = e.Operation
	m["user"] = e.User
	m["reason"] = e.Reason
	if e.Cause != nil {
		m["cause"] = e.Cause.Error()
	}
	return m
}

// ToJSON returns JSON-formatted error information.
func (e AuthError) ToJSON() ([]byte, error) {
	return json.Marshal(e.ToMap())
}

// MarshalJSON implements json.Marshaler so encoding/json produces the same
// structured output as ToJSON.
func (e AuthError) MarshalJSON() ([]byte, error) {
	return e.ToJSON()
}

// LogValue implements slog.LogValuer for structured zero-dependency logging.
func (e AuthError) LogValue() slog.Value {
	return e.logValue("AuthError", e.Cause,
		slog.String("operation", e.Operation),
		slog.String("user", e.User),
		slog.String("reason", e.Reason),
	)
}

// NewAuthError creates a new AuthError with automatic stack capture.
func NewAuthError(operation, user, reason string) AuthError {
	return AuthError{
		BaseError: newBase(1),
		Operation: operation,
		User:      user,
		Reason:    reason,
	}
}

// ============================================
// RateLimitError - Rate limiting errors
// ============================================

// RateLimitError represents an error that occurs when rate limiting is triggered.
// Fields:
//   - Resource: the rate-limited resource
//   - Limit: the rate limit threshold
//   - Current: the current count
//   - RetryAfter: seconds to wait before retrying
//   - BaseError: File, Line, Function, Timestamp, Stack
type RateLimitError struct {
	BaseError
	Resource   string `json:"resource"`   // Rate-limited resource
	Limit      int    `json:"limit"`      // Rate limit threshold
	Current    int    `json:"current"`    // Current count
	RetryAfter int    `json:"retryAfter"` // Seconds to wait before retry
}

func (e RateLimitError) Error() string {
	return fmt.Sprintf("rate limit exceeded on '%s': %d/%d, retry after %ds (at %s:%d)", e.Resource, e.Current, e.Limit, e.RetryAfter, e.File, e.Line)
}

// Is reports whether target is a RateLimitError, or a pointer to one, with the
// same non-empty Resource. Limit, Current, and RetryAfter are ignored. Empty Resource never matches.
func (e RateLimitError) Is(target error) bool {
	return matchIs(e, target, func(a, b RateLimitError) bool {
		return a.Resource != "" && a.Resource == b.Resource
	})
}

// ToMap returns structured error information.
func (e RateLimitError) ToMap() map[string]interface{} {
	m := e.BaseMap()
	m["type"] = "RateLimitError"
	m["resource"] = e.Resource
	m["limit"] = e.Limit
	m["current"] = e.Current
	m["retryAfter"] = e.RetryAfter
	return m
}

// ToJSON returns JSON-formatted error information.
func (e RateLimitError) ToJSON() ([]byte, error) {
	return json.Marshal(e.ToMap())
}

// MarshalJSON implements json.Marshaler so encoding/json produces the same
// structured output as ToJSON.
func (e RateLimitError) MarshalJSON() ([]byte, error) {
	return e.ToJSON()
}

// LogValue implements slog.LogValuer for structured zero-dependency logging.
func (e RateLimitError) LogValue() slog.Value {
	return e.logValue("RateLimitError", nil,
		slog.String("resource", e.Resource),
		slog.Int("limit", e.Limit),
		slog.Int("current", e.Current),
		slog.Int("retryAfter", e.RetryAfter),
	)
}

// NewRateLimitError creates a new RateLimitError with automatic stack capture.
func NewRateLimitError(resource string, limit, current, retryAfter int) RateLimitError {
	return RateLimitError{
		BaseError:  newBase(1),
		Resource:   resource,
		Limit:      limit,
		Current:    current,
		RetryAfter: retryAfter,
	}
}
