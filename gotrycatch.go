package gotrycatch

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"reflect"
	"runtime"
	"sync/atomic"
)

// Version is the current version of the gotrycatch library.
const Version = "3.0.0"

// Global debug mode flag (atomic: SetDebug may be called concurrently with Try/Catch).
// The switch and the output writer are process-wide. Library callers should not toggle
// them on a request path; use a Scope for request- or test-local diagnostics.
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

// debugLog outputs debug messages when global debug mode is enabled.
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
	scope   *Scope    // nil means the process-wide debug settings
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
//	thenCallersSkip, from the defer inside captureResult (Then / ThenErr):
//	  1 callers, 2 defer closure, 3 runtime.gopanic, 4 panic site
const (
	tryCallersSkip          = 4
	runCallersSkip          = 5
	cleanupCallersSkip      = 4
	handlerPanicCallersSkip = 4
	thenCallersSkip         = 4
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

// debugEnabled reports whether diagnostics are on for this block. A block
// bound to a Scope follows that scope; otherwise the process-wide flag applies.
func (c *blockCore) debugEnabled() bool {
	if c == nil {
		return false
	}
	if c.scope != nil {
		return c.scope.debug
	}
	return debugMode.Load()
}

// logf writes one diagnostic line through the block's Scope, or through the
// process-wide logger when the block is not scoped.
func (c *blockCore) logf(format string, args ...interface{}) {
	if c == nil {
		return
	}
	c.scope.logf(format, args...)
}

// dispatch is the shared heart of the Catch family: when an unhandled error is
// present and matches type T, it runs the handler, marks the error handled, and
// reports whether it matched.
// If the handler itself panics, the panic propagates and the error stays
// unhandled (same as the pre-1.4 behavior).
func (c *blockCore) dispatch[T any](label string, handler func(T)) bool {
	if c == nil || c.err == nil || c.handled {
		return false
	}
	err, ok := c.err.(T)
	if !ok {
		if c.debugEnabled() {
			var zero T
			c.logf("%s: type %T does not match target type %T", label, c.err, zero)
		}
		return false
	}
	if c.debugEnabled() {
		c.logf("%s: type %T matched, calling handler", label, c.err)
	}
	handler(err)
	c.handled = true
	return true
}

// dispatchAs is dispatch with errors.As semantics, penetrating %w wrappers.
// E and *E are distinct targets.
func (c *blockCore) dispatchAs[E error](label string, handler func(E)) bool {
	if c == nil || c.err == nil || c.handled {
		return false
	}
	e, ok := asMatch[E](c.err)
	if !ok {
		if c.debugEnabled() {
			var zero E
			c.logf("%s: no %T in error chain of %T", label, zero, c.err)
		}
		return false
	}
	if c.debugEnabled() {
		c.logf("%s: matched %T via errors.As", label, e)
	}
	handler(e)
	c.handled = true
	return true
}

// catchAny dispatches an unhandled error to a type-agnostic handler (CatchAny family).
func (c *blockCore) catchAny(label string, handler func(interface{})) {
	if c == nil || c.err == nil || c.handled {
		return
	}
	if c.debugEnabled() {
		c.logf("%s: handling error of type %T", label, c.err)
	}
	handler(c.err)
	c.handled = true
}

// rethrow panics with the unhandled error, if any (Finally family).
func (c *blockCore) rethrow(label string) {
	if c != nil && c.err != nil && !c.handled {
		if c.debugEnabled() {
			c.logf("%s: re-throwing unhandled error of type %T: %v", label, c.err, c.err)
		}
		panic(c.err)
	}
}

// errorAs extracts an error of type E from v using errors.As semantics.
func errorAs[E error](v interface{}) (E, bool) {
	var zero E
	err, ok := v.(error)
	if !ok {
		return zero, false
	}
	var target E
	if errors.As(err, &target) {
		return target, true
	}
	return zero, false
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

// ErrorAs extracts the captured panic as an error of type E, penetrating
// fmt.Errorf("%w", ...) wrappers. It mirrors errors.As; a non-error panic
// never matches.
func (tb *TryBlock) ErrorAs[E error]() (E, bool) {
	if tb == nil {
		var zero E
		return zero, false
	}
	return errorAs[E](tb.err)
}

// ValueAs extracts the captured panic value as type T using an exact type
// assertion, mirroring Catch. Returns false when nothing panicked or the
// value has another type.
func (tb *TryBlock) ValueAs[T any]() (T, bool) {
	var zero T
	if tb == nil || tb.err == nil {
		return zero, false
	}
	v, ok := tb.err.(T)
	return v, ok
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
// A nil fn is a no-op returning an empty TryBlock, consistent with Run(nil).
// It returns a TryBlock that can be used with Catch and Finally methods.
func Try(fn func()) *TryBlock {
	return try(nil, fn)
}

func try(scope *Scope, fn func()) *TryBlock {
	tb := &TryBlock{}
	tb.scope = scope
	if fn == nil {
		return tb
	}

	func() {
		defer func() {
			if r := recover(); r != nil {
				tb.err = r
				if _, isErr := r.(error); !isErr {
					tb.pcs = callers(tryCallersSkip)
				}
				if tb.debugEnabled() {
					tb.logf("Try: captured panic of type %T: %v", r, r)
				}
			}
		}()

		fn()
	}()

	return tb
}

// Catch handles panics of the specified type E.
// If the panic value can be cast to type E, the handler function is called.
// Returns the same TryBlock to allow chaining multiple Catch calls.
//
// Note: Catch is an exact type assertion. To match through error wrapping
// (fmt.Errorf("%w", ...)) or value/pointer variants, use CatchAs.
func (tb *TryBlock) Catch[E any](handler func(E)) *TryBlock {
	if tb == nil {
		debugLog("Catch: TryBlock is nil, returning empty TryBlock")
		return &TryBlock{}
	}

	if handler == nil {
		tb.logf("Catch: handler is nil, returning TryBlock unchanged")
		return tb
	}

	tb.dispatch("Catch", handler)
	return tb
}

// CatchAs handles panics of error type E using errors.As semantics,
// penetrating fmt.Errorf("%w", ...) wrappers.
// E and *E are distinct targets: a value does not match *E, and a pointer
// does not match E. errtypes constructors return values.
func (tb *TryBlock) CatchAs[E error](handler func(E)) *TryBlock {
	if tb == nil {
		debugLog("CatchAs: TryBlock is nil, returning empty TryBlock")
		return &TryBlock{}
	}

	if handler == nil {
		tb.logf("CatchAs: handler is nil, returning TryBlock unchanged")
		return tb
	}

	tb.dispatchAs("CatchAs", handler)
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
		tb.logf("CatchAny: handler is nil, returning TryBlock unchanged")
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
		if tb != nil {
			tb.logf("Finally: handler is nil, returning without action")
		}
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
// Note: Err returns the captured error even if a Catch handler consumed it;
// use Result() or Run1 when handled errors should yield a nil error.
// Error panics are returned as-is; non-error panics are wrapped in *PanicError.
func (tb *TryBlockWithResult[T]) Err() error {
	if tb == nil {
		return nil
	}
	return tb.blockCore.asError()
}

// ErrorAs extracts the captured panic as an error of type E, penetrating
// fmt.Errorf("%w", ...) wrappers. It mirrors errors.As; a non-error panic
// never matches.
func (tb *TryBlockWithResult[T]) ErrorAs[E error]() (E, bool) {
	if tb == nil {
		var zero E
		return zero, false
	}
	return errorAs[E](tb.err)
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
// A nil fn is a no-op returning an empty TryBlockWithResult (zero value, no error),
// consistent with Run1(nil).
func TryWithResult[T any](fn func() T) *TryBlockWithResult[T] {
	return tryWithResult(nil, fn)
}

func tryWithResult[T any](scope *Scope, fn func() T) *TryBlockWithResult[T] {
	tb := &TryBlockWithResult[T]{}
	tb.scope = scope
	if fn == nil {
		return tb
	}

	func() {
		defer func() {
			if r := recover(); r != nil {
				tb.err = r
				if _, isErr := r.(error); !isErr {
					tb.pcs = callers(tryCallersSkip)
				}
				if tb.debugEnabled() {
					tb.logf("TryWithResult: captured panic of type %T: %v", r, r)
				}
			}
		}()

		tb.result = fn()
	}()

	return tb
}

// Catch handles panics of type E in a TryBlockWithResult[T].
// If the panic value can be cast to type E, the handler is called.
// Catch is an exact type assertion; use CatchAs to unwrap error chains.
func (tb *TryBlockWithResult[T]) Catch[E any](handler func(E)) *TryBlockWithResult[T] {
	if tb == nil {
		debugLog("Catch: TryBlockWithResult is nil")
		return &TryBlockWithResult[T]{}
	}

	if handler == nil {
		tb.logf("Catch: handler is nil, returning TryBlockWithResult unchanged")
		return tb
	}

	tb.dispatch("Catch", handler)
	return tb
}

// CatchAs handles panics of error type E in a TryBlockWithResult[T] using
// errors.As semantics, penetrating fmt.Errorf("%w", ...) wrappers.
// E and *E are distinct targets, same as TryBlock.CatchAs.
func (tb *TryBlockWithResult[T]) CatchAs[E error](handler func(E)) *TryBlockWithResult[T] {
	if tb == nil {
		debugLog("CatchAs: TryBlockWithResult is nil")
		return &TryBlockWithResult[T]{}
	}

	if handler == nil {
		tb.logf("CatchAs: handler is nil, returning TryBlockWithResult unchanged")
		return tb
	}

	tb.dispatchAs("CatchAs", handler)
	return tb
}

// CatchAny handles any unhandled panic in a TryBlockWithResult[T].
// This should typically be called last in a chain of Catch calls.
func (tb *TryBlockWithResult[T]) CatchAny(handler func(interface{})) *TryBlockWithResult[T] {
	if tb == nil {
		debugLog("CatchAny: TryBlockWithResult is nil")
		return &TryBlockWithResult[T]{}
	}

	if handler == nil {
		tb.logf("CatchAny: handler is nil, returning TryBlockWithResult unchanged")
		return tb
	}

	tb.catchAny("CatchAny", handler)
	return tb
}

// Then transforms a successful result T into U, keeping the value flowing
// through the chain. An unhandled panic short-circuits: the error is carried
// over unchanged and fn does not run. A handled (recovered) error also flows
// on, so Recover followed by Then works as expected. A panic raised by fn
// becomes the new block's error.
func (tb *TryBlockWithResult[T]) Then[U any](fn func(T) U) *TryBlockWithResult[U] {
	if tb == nil {
		return &TryBlockWithResult[U]{}
	}
	if tb.err != nil && !tb.handled {
		next := &TryBlockWithResult[U]{}
		next.blockCore = tb.blockCore
		return next
	}
	if fn == nil {
		return &TryBlockWithResult[U]{blockCore: blockCore{scope: tb.scope}}
	}
	next := &TryBlockWithResult[U]{blockCore: blockCore{scope: tb.scope}}
	captureResult(next, func() (U, error) { return fn(tb.result), nil })
	return next
}

// ThenErr is Then for a function that can also fail. A non-nil error becomes
// the new block's error, so Result reports it; the value is dropped.
func (tb *TryBlockWithResult[T]) ThenErr[U any](fn func(T) (U, error)) *TryBlockWithResult[U] {
	if tb == nil {
		return &TryBlockWithResult[U]{}
	}
	if tb.err != nil && !tb.handled {
		next := &TryBlockWithResult[U]{}
		next.blockCore = tb.blockCore
		return next
	}
	if fn == nil {
		return &TryBlockWithResult[U]{blockCore: blockCore{scope: tb.scope}}
	}
	next := &TryBlockWithResult[U]{blockCore: blockCore{scope: tb.scope}}
	captureResult(next, func() (U, error) { return fn(tb.result) })
	return next
}

// captureResult runs fn and stores its result or error in tb, turning a panic
// into the block's error with a captured stack.
func captureResult[U any](tb *TryBlockWithResult[U], fn func() (U, error)) {
	defer func() {
		if r := recover(); r != nil {
			tb.err = r
			if _, isErr := r.(error); !isErr {
				tb.pcs = callers(thenCallersSkip)
			}
			if tb.debugEnabled() {
				tb.logf("Then: captured panic of type %T: %v", r, r)
			}
		}
	}()
	v, err := fn()
	if err != nil {
		tb.err = err
		return
	}
	tb.result = v
}

// Recover restores the pipeline with a replacement value when an unhandled
// panic of exactly type E is present. The error becomes handled, and Result
// returns fallback as the result.
func (tb *TryBlockWithResult[T]) Recover[E any](fn func(E) T) *TryBlockWithResult[T] {
	if tb == nil || fn == nil || tb.err == nil || tb.handled {
		return tb
	}
	err, ok := tb.err.(E)
	if !ok {
		if tb.debugEnabled() {
			var zero E
			tb.logf("Recover: type %T does not match target type %T", tb.err, zero)
		}
		return tb
	}
	if tb.debugEnabled() {
		tb.logf("Recover: type %T matched, producing a replacement value", tb.err)
	}
	tb.result = fn(err)
	tb.handled = true
	return tb
}

// RecoverAs is Recover with errors.As matching, penetrating %w wrappers.
// E and *E are distinct targets.
func (tb *TryBlockWithResult[T]) RecoverAs[E error](fn func(E) T) *TryBlockWithResult[T] {
	if tb == nil || fn == nil || tb.err == nil || tb.handled {
		return tb
	}
	e, ok := asMatch[E](tb.err)
	if !ok {
		if tb.debugEnabled() {
			var zero E
			tb.logf("RecoverAs: no %T in error chain of %T", zero, tb.err)
		}
		return tb
	}
	if tb.debugEnabled() {
		tb.logf("RecoverAs: matched %T via errors.As, producing a replacement value", e)
	}
	tb.result = fn(e)
	tb.handled = true
	return tb
}

// Finally executes the cleanup function regardless of whether a panic occurred.
// If there was an unhandled panic, it will be re-thrown after fn executes.
// The re-thrown value is the original panic value, so its stack starts at Finally.
// Call Err before Finally when the recovered stack is needed.
// Returns the result value (or zero value if nil).
func (tb *TryBlockWithResult[T]) Finally(fn func()) T {
	if fn == nil {
		if tb != nil {
			tb.logf("Finally: handler is nil, returning without action")
		}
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
// A panic already handled by Catch, OnError or Recover returns the current
// result and a nil error.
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
