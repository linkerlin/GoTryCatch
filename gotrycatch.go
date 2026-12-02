package gotrycatch

import (
	"fmt"
	"io"
	"log"
	"os"
	"reflect"
	"runtime"
	"sync/atomic"
)

// Version is the current version of the gotrycatch library.
const Version = "2.4.0"

// Global debug mode flag (atomic: SetDebug may be called concurrently with Try/Catch).
// The switch and the output writer are process-wide. Library callers should not toggle
// them on a request path; turn them on temporarily while diagnosing a match miss.
var debugMode atomic.Bool
var debugLogger atomic.Pointer[log.Logger]

// SetDebug enables or disables debug mode. When enabled, type matching and exception handling details are logged.
// This flag applies to every user of the package in the process.
func SetDebug(enabled bool) {
	debugMode.Store(enabled)
}

// IsDebug returns whether debug mode is currently enabled.
func IsDebug() bool {
	return debugMode.Load()
}

// SetDebugOutput sets the writer used by debug logs. A nil writer restores stderr.
// The setting applies to every user of the package in the process.
func SetDebugOutput(w io.Writer) {
	if w == nil {
		w = os.Stderr
	}
	debugLogger.Store(log.New(w, "[gotrycatch] ", log.LstdFlags))
}

func currentDebugLogger() *log.Logger {
	if l := debugLogger.Load(); l != nil {
		return l
	}
	l := log.New(os.Stderr, "[gotrycatch] ", log.LstdFlags)
	if debugLogger.CompareAndSwap(nil, l) {
		return l
	}
	return debugLogger.Load()
}

// debugLog outputs debug messages when debug mode is enabled.
func debugLog(format string, args ...interface{}) {
	if debugMode.Load() {
		currentDebugLogger().Printf(format, args...)
	}
}

// ============================================
// Shared dispatch core (embedded by both TryBlock types)
// ============================================

// blockCore carries the err/handled state and the dispatch logic shared by
// TryBlock and TryBlockWithResult. Unexported; both public types embed it.
type blockCore struct {
	err     interface{}
	handled bool
	pcs     []uintptr // captured at recover time; empty when nothing panicked
}

// Stack skip counts for runtime.Callers. Frame 0 is Callers itself.
//
//	tryCallersSkip, from the defer inside Try / TryWithResult:
//	  1 callers, 2 defer closure, 3 runtime.gopanic, 4 panic site
//	runCallersSkip, from dispatchClauses (called by Run's recover defer):
//	  1 callers, 2 dispatchClauses, 3 Run defer, 4 runtime.gopanic, 5 panic site
//	cleanupCallersSkip, from the per-cleanup defer inside runCleanups:
//	  1 callers, 2 that defer, 3 runtime.gopanic, 4 the cleanup function
//	handlerPanicCallersSkip, from Run's outer defer when a clause handler panics:
//	  1 callers, 2 outer defer, 3 runtime.gopanic, 4 handler panic site
const (
	tryCallersSkip          = 4
	runCallersSkip          = 5
	cleanupCallersSkip      = 4
	handlerPanicCallersSkip = 4
)

// callers captures the calling stack as program counters, for lazy
// formatting by PanicError.Stack and HandlerPanic.Stack.
// skip follows runtime.Callers: 0 is Callers itself.
func callers(skip int) []uintptr {
	var buf [32]uintptr
	n := runtime.Callers(skip, buf[:])
	if n == 0 {
		return nil
	}
	pcs := make([]uintptr, n)
	copy(pcs, buf[:n])
	return pcs
}

// formatStack formats program counters into "file:line function" frames.
func formatStack(pcs []uintptr) []string {
	if len(pcs) == 0 {
		return nil
	}
	var stack []string
	frames := runtime.CallersFrames(pcs)
	for {
		f, more := frames.Next()
		stack = append(stack, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.Function))
		if !more {
			break
		}
	}
	return stack
}

// asError bridges the captured panic value to the error world:
// error panics are returned as-is, other values are wrapped in *PanicError
// carrying the stack captured when the panic was recovered.
func (c *blockCore) asError() error {
	if c == nil || c.err == nil {
		return nil
	}
	return toError(c.err, c.pcs)
}

// dispatch is the shared heart of the Catch family: when an unhandled error is
// present and matches type T, it runs the handler, marks the error handled, and
// reports whether it matched.
// If the handler itself panics, the panic propagates and the error stays
// unhandled (same as the pre-1.4 behavior).
func dispatch[T any](label string, c *blockCore, handler func(T)) bool {
	if c == nil || c.err == nil || c.handled {
		return false
	}
	err, ok := c.err.(T)
	if !ok {
		if debugMode.Load() {
			var zero T
			debugLog("%s: type %T does not match target type %T", label, c.err, zero)
		}
		return false
	}
	if debugMode.Load() {
		debugLog("%s: type %T matched, calling handler", label, c.err)
	}
	handler(err)
	c.handled = true
	return true
}

// catchAny dispatches an unhandled error to a type-agnostic handler (CatchAny family).
func (c *blockCore) catchAny(label string, handler func(interface{})) {
	if c == nil || c.err == nil || c.handled {
		return
	}
	if debugMode.Load() {
		debugLog("%s: handling error of type %T", label, c.err)
	}
	handler(c.err)
	c.handled = true
}

// rethrow panics with the unhandled error, if any (Finally family).
func (c *blockCore) rethrow(label string) {
	if c != nil && c.err != nil && !c.handled {
		if debugMode.Load() {
			debugLog("%s: re-throwing unhandled error of type %T: %v", label, c.err, c.err)
		}
		panic(c.err)
	}
}

// ============================================
// TryBlock - basic try/catch without return value
// ============================================

// TryBlock represents a try block that can catch and handle panics
type TryBlock struct {
	blockCore
}

// GetError returns the captured error, or nil if no error occurred.
// Returns nil if the TryBlock itself is nil.
func (tb *TryBlock) GetError() interface{} {
	if tb == nil {
		return nil
	}
	return tb.err
}

// HasError returns true if a panic was captured.
// Returns false if the TryBlock itself is nil.
func (tb *TryBlock) HasError() bool {
	if tb == nil {
		return false
	}
	return tb.err != nil
}

// IsHandled returns true if the error has been handled by a Catch handler.
// Returns false if the TryBlock itself is nil.
func (tb *TryBlock) IsHandled() bool {
	if tb == nil {
		return false
	}
	return tb.handled
}

// String returns a friendly string representation of the TryBlock for debugging and logging.
func (tb *TryBlock) String() string {
	if tb == nil {
		return "TryBlock{nil}"
	}
	if tb.err == nil {
		return "TryBlock{err: nil, handled: false}"
	}
	return fmt.Sprintf("TryBlock{err: %T(%v), handled: %v}", tb.err, tb.err, tb.handled)
}

// GetErrorType returns the type name of the captured error (e.g., "errtypes.ValidationError").
// Returns an empty string if the TryBlock is nil or no error was captured.
// Useful for Agent-based error type determination.
func (tb *TryBlock) GetErrorType() string {
	if tb == nil || tb.err == nil {
		return ""
	}
	return fmt.Sprintf("%T", tb.err)
}

// Err returns the captured panic as an error, or nil if none occurred.
// Note: Err returns the captured error regardless of whether Catch marked it
// handled; use Run when you only want unhandled errors returned.
// Error panics are returned as-is (zero overhead, wrapping preserved);
// non-error panics are wrapped in *PanicError. This is the bridge that lets
// a TryBlock flow through idiomatic `if err != nil` code and errors.Is/errors.As.
func (tb *TryBlock) Err() error {
	if tb == nil {
		return nil
	}
	return tb.blockCore.asError()
}

// CanonicalErrorType returns a normalized, pointer-free short type name of
// the captured error (e.g. "ValidationError" for both ValidationError and
// *ValidationError). Returns "" if there is no error. Aimed at Agent-side
// error-type dispatch.
func (tb *TryBlock) CanonicalErrorType() string {
	if tb == nil || tb.err == nil {
		return ""
	}
	return canonicalType(tb.err)
}

func canonicalType(v interface{}) string {
	t := reflect.TypeOf(v)
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t == nil {
		return fmt.Sprintf("%T", v)
	}
	if name := t.Name(); name != "" {
		return name
	}
	return t.String()
}

// Try executes the given function and captures any panic that occurs.
// fn must be non-nil; passing nil results in a captured nil-pointer runtime error
// (use Run if nil functions should be treated as a no-op).
// It returns a TryBlock that can be used with Catch and Finally methods.
func Try(fn func()) *TryBlock {
	tb := &TryBlock{}

	func() {
		defer func() {
			if r := recover(); r != nil {
				tb.err = r
				if _, isErr := r.(error); !isErr {
					tb.pcs = callers(tryCallersSkip)
				}
				if debugMode.Load() {
					debugLog("Try: captured panic of type %T: %v", r, r)
				}
			}
		}()

		fn()
	}()

	return tb
}

// Catch handles panics of the specified type T.
// If the panic value can be cast to type T, the handler function is called.
// Returns the same TryBlock to allow chaining multiple Catch calls.
//
// Note: Catch is an exact type assertion. To match through error wrapping
// (fmt.Errorf("%w", ...)) or value/pointer variants, use CatchAs.
func Catch[T any](tb *TryBlock, handler func(T)) *TryBlock {
	if tb == nil {
		debugLog("Catch: TryBlock is nil, returning empty TryBlock")
		return &TryBlock{}
	}

	if handler == nil {
		debugLog("Catch: handler is nil, returning TryBlock unchanged")
		return tb
	}

	dispatch("Catch", &tb.blockCore, handler)
	return tb
}

// CatchAny handles any unhandled panic, regardless of type.
// This method should typically be called last in a chain of Catch calls.
func (tb *TryBlock) CatchAny(handler func(interface{})) *TryBlock {
	if tb == nil {
		debugLog("CatchAny: TryBlock is nil, returning empty TryBlock")
		return &TryBlock{}
	}

	if handler == nil {
		debugLog("CatchAny: handler is nil, returning TryBlock unchanged")
		return tb
	}

	tb.catchAny("CatchAny", handler)
	return tb
}

// Finally executes the given function regardless of whether a panic occurred.
// If there was an unhandled panic, it will be re-thrown after the finally block executes.
// The re-thrown value is the original panic value, so its stack starts at Finally.
// Call Err before Finally when the recovered stack is needed.
func (tb *TryBlock) Finally(fn func()) {
	if fn == nil {
		debugLog("Finally: handler is nil, returning without action")
		return
	}

	if tb == nil {
		fn()
		return
	}

	defer fn()
	tb.rethrow("Finally")
}

// Throw creates a panic with the given value.
// This is a convenience function to make code more readable.
func Throw(err interface{}) {
	panic(err)
}

// Assert throws the given error if the condition is false.
func Assert(condition bool, err interface{}) {
	if !condition {
		Throw(err)
	}
}

// AssertNoError throws a wrapped error if err is not nil.
// The error message includes the provided msg prefix.
func AssertNoError(err error, msg string) {
	if err != nil {
		Throw(fmt.Errorf("%s: %w", msg, err))
	}
}

// Must returns v when err is nil, otherwise panics with err via Throw.
// It bridges standard (T, error) calls cleanly into Run / Run1 blocks.
func Must[T any](v T, err error) T {
	if err != nil {
		Throw(err)
	}
	return v
}

// MustMsg returns v when err is nil, otherwise panics with fmt.Errorf("%s: %w", msg, err)
// (or err directly when msg is empty).
func MustMsg[T any](v T, err error, msg string) T {
	if err != nil {
		if msg == "" {
			Throw(err)
		}
		Throw(fmt.Errorf("%s: %w", msg, err))
	}
	return v
}

// ============================================
// TryWithResult - Try with return value support
// ============================================

// TryBlockWithResult represents a try block that captures both a return value and any panic.
type TryBlockWithResult[T any] struct {
	result T
	blockCore
}

// GetResult returns the result of the executed function.
// Returns the zero value of T if the TryBlockWithResult is nil.
func (tb *TryBlockWithResult[T]) GetResult() T {
	if tb == nil {
		var zero T
		return zero
	}
	return tb.result
}

// GetError returns the captured error, or nil if no error occurred.
// Returns nil if the TryBlockWithResult itself is nil.
func (tb *TryBlockWithResult[T]) GetError() interface{} {
	if tb == nil {
		return nil
	}
	return tb.err
}

// HasError returns true if a panic was captured.
// Returns false if the TryBlockWithResult itself is nil.
func (tb *TryBlockWithResult[T]) HasError() bool {
	if tb == nil {
		return false
	}
	return tb.err != nil
}

// IsHandled returns true if the error has been handled by a Catch handler.
// Returns false if the TryBlockWithResult itself is nil.
func (tb *TryBlockWithResult[T]) IsHandled() bool {
	if tb == nil {
		return false
	}
	return tb.handled
}

// String returns a friendly string representation for debugging.
func (tb *TryBlockWithResult[T]) String() string {
	if tb == nil {
		return "TryBlockWithResult{nil}"
	}
	return fmt.Sprintf("TryBlockWithResult{result: %v, err: %T(%v), handled: %v}", tb.result, tb.err, tb.err, tb.handled)
}

// GetErrorType returns the type name of the captured error (e.g., "errtypes.ValidationError").
// Returns an empty string if the TryBlockWithResult is nil or no error was captured.
func (tb *TryBlockWithResult[T]) GetErrorType() string {
	if tb == nil || tb.err == nil {
		return ""
	}
	return fmt.Sprintf("%T", tb.err)
}

// Err returns the captured panic as an error, or nil if none occurred.
// Note: Err returns the captured error even if CatchWithResult handled it;
// use Result() or Run1 when handled errors should yield a nil error.
// Error panics are returned as-is; non-error panics are wrapped in *PanicError.
func (tb *TryBlockWithResult[T]) Err() error {
	if tb == nil {
		return nil
	}
	return tb.blockCore.asError()
}

// CanonicalErrorType returns a normalized, pointer-free short type name of
// the captured error (e.g. "ValidationError"). Returns "" if there is no error.
func (tb *TryBlockWithResult[T]) CanonicalErrorType() string {
	if tb == nil || tb.err == nil {
		return ""
	}
	return canonicalType(tb.err)
}

// TryWithResult executes the given function and captures both the return value and any panic.
// fn must be non-nil; passing nil results in a captured nil-pointer runtime error
// (use Run1 if nil functions should return the zero value).
func TryWithResult[T any](fn func() T) *TryBlockWithResult[T] {
	tb := &TryBlockWithResult[T]{}

	func() {
		defer func() {
			if r := recover(); r != nil {
				tb.err = r
				if _, isErr := r.(error); !isErr {
					tb.pcs = callers(tryCallersSkip)
				}
				if debugMode.Load() {
					debugLog("TryWithResult: captured panic of type %T: %v", r, r)
				}
			}
		}()

		tb.result = fn()
	}()

	return tb
}

// CatchWithResult handles panics of type E in a TryBlockWithResult[T].
// If the panic value can be cast to type E, the handler is called.
func CatchWithResult[T any, E any](tb *TryBlockWithResult[T], handler func(E)) *TryBlockWithResult[T] {
	if tb == nil {
		debugLog("CatchWithResult: TryBlockWithResult is nil")
		return &TryBlockWithResult[T]{}
	}

	if handler == nil {
		debugLog("CatchWithResult: handler is nil, returning TryBlockWithResult unchanged")
		return tb
	}

	dispatch("CatchWithResult", &tb.blockCore, handler)
	return tb
}

// CatchAnyWithResult handles any unhandled panic in a TryBlockWithResult[T].
// This should typically be called last in a chain of CatchWithResult calls.
func CatchAnyWithResult[T any](tb *TryBlockWithResult[T], handler func(interface{})) *TryBlockWithResult[T] {
	if tb == nil {
		debugLog("CatchAnyWithResult: TryBlockWithResult is nil")
		return &TryBlockWithResult[T]{}
	}

	if handler == nil {
		debugLog("CatchAnyWithResult: handler is nil, returning TryBlockWithResult unchanged")
		return tb
	}

	tb.catchAny("CatchAnyWithResult", handler)
	return tb
}

// Finally executes the cleanup function regardless of whether a panic occurred.
// If there was an unhandled panic, it will be re-thrown after fn executes.
// The re-thrown value is the original panic value, so its stack starts at Finally.
// Call Err before Finally when the recovered stack is needed.
// Returns the result value (or zero value if nil).
func (tb *TryBlockWithResult[T]) Finally(fn func()) T {
	if fn == nil {
		debugLog("Finally: handler is nil, returning without action")
		var zero T
		if tb != nil {
			return tb.result
		}
		return zero
	}

	if tb == nil {
		fn()
		var zero T
		return zero
	}

	defer fn()
	tb.rethrow("Finally")
	return tb.result
}

// OnSuccess executes the callback when no error occurred.
// Returns the TryBlockWithResult for method chaining.
func (tb *TryBlockWithResult[T]) OnSuccess(fn func(T)) *TryBlockWithResult[T] {
	if tb != nil && tb.err == nil && fn != nil {
		fn(tb.result)
	}
	return tb
}

// OnError executes the callback when an error occurred and marks the error as handled.
// Returns the TryBlockWithResult for method chaining.
func (tb *TryBlockWithResult[T]) OnError(fn func(interface{})) *TryBlockWithResult[T] {
	if tb != nil && tb.err != nil && !tb.handled && fn != nil {
		fn(tb.err)
		tb.handled = true
	}
	return tb
}

// OrElse returns the result when no panic occurred, and defaultValue when one did,
// including a panic that no Catch handler has handled. The error is discarded.
// Use Result or Run1 when the caller needs to see that error.
// Also returns defaultValue if the TryBlockWithResult is nil.
func (tb *TryBlockWithResult[T]) OrElse(defaultValue T) T {
	if tb == nil || tb.err != nil {
		return defaultValue
	}
	return tb.result
}

// OrElseGet returns the result when no panic occurred, or calls supplier when one did,
// including a panic that no Catch handler has handled. The error is discarded.
// Use Result or Run1 when the caller needs to see that error.
// Also calls supplier if the TryBlockWithResult is nil.
// If supplier is nil, returns the zero value of T.
func (tb *TryBlockWithResult[T]) OrElseGet(supplier func() T) T {
	if tb == nil || tb.err != nil {
		if supplier == nil {
			var zero T
			return zero
		}
		return supplier()
	}
	return tb.result
}

// Result returns the value and a nil error when nothing panicked.
// An unhandled panic returns the zero value and Err.
// A panic already handled by Catch or OnError returns the current result and a nil error;
// the result is often still the zero value, because the handler did not produce a replacement.
// A nil receiver returns the zero value and a nil error.
func (tb *TryBlockWithResult[T]) Result() (T, error) {
	if tb == nil {
		var zero T
		return zero, nil
	}
	if tb.err != nil && !tb.handled {
		var zero T
		return zero, tb.asError()
	}
	return tb.result, nil
}
