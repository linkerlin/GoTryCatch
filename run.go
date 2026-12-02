package gotrycatch

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// ============================================
// PanicError - bridging panic values into the error world
// ============================================

// PanicError wraps a non-error panic value so it can flow through
// error-returning APIs (Run, Err). If the panic value itself implements
// error, it is returned unwrapped instead (see toError), so wrapping
// chains and errors.Is/As comparisons keep working.
type PanicError struct {
	Value interface{} // the original panic value
	pcs   []uintptr   // call stack captured at recover time
}

// Error implements the error interface.
func (e *PanicError) Error() string {
	if err, ok := e.Value.(error); ok {
		return err.Error()
	}
	return fmt.Sprintf("panic: %v", e.Value)
}

// Unwrap exposes the wrapped error when the panic value is an error,
// enabling errors.Is/errors.As through a *PanicError.
func (e *PanicError) Unwrap() error {
	if err, ok := e.Value.(error); ok {
		return err
	}
	return nil
}

// Stack formats and returns the call stack captured when the panic was
// recovered. Because the capture happens inside the recovering defer, the
// stack starts at the panic site and includes everything up to the Run/Try
// caller. It is rebuilt on every call and safe for concurrent use.
func (e *PanicError) Stack() []string {
	return formatStack(e.pcs)
}

// HandlerPanic is a panic raised inside a Run handler clause.
// Value is what the handler panicked with. Original is the panic the handler
// was given. Cleanup is set when a Cleanup clause also panicked; it is joined
// with Original (when Original is an error) by Unwrap.
type HandlerPanic struct {
	Value    interface{}
	Original interface{}
	Cleanup  error
	pcs      []uintptr // call stack captured at handler panic recovery
}

// Error describes the handler panic, the original value it was handling, and any
// cleanup failure that occurred while unwinding.
func (e *HandlerPanic) Error() string {
	if e.Cleanup != nil {
		return fmt.Sprintf("handler panic: %v (while handling %v; cleanup also failed: %v)", e.Value, e.Original, e.Cleanup)
	}
	return fmt.Sprintf("handler panic: %v (while handling %v)", e.Value, e.Original)
}

// Stack formats and returns the call stack captured when the handler panicked.
// Returns nil when the HandlerPanic was constructed directly without a captured stack.
func (e *HandlerPanic) Stack() []string {
	return formatStack(e.pcs)
}

// Unwrap returns the original error when it implements error, the cleanup
// error when only that is present, or errors.Join of both.
// Value is intentionally excluded so errors.Is/As queries against business or
// cleanup errors are not confused with a secondary failure inside a handler.
func (e *HandlerPanic) Unwrap() error {
	orig, _ := e.Original.(error)
	switch {
	case orig != nil && e.Cleanup != nil:
		return errors.Join(orig, e.Cleanup)
	case orig != nil:
		return orig
	default:
		return e.Cleanup
	}
}

// NearMissError wraps an unhandled panic when a clause named the same type
// but with a different pointer depth. errors.Is and errors.As walk through
// to the original error via Unwrap.
type NearMissError struct {
	Err  error
	Hint string
}

// Error returns the original error text plus the match hint.
func (e *NearMissError) Error() string {
	if e.Err == nil {
		return e.Hint
	}
	return e.Err.Error() + ": " + e.Hint
}

// Unwrap returns the unhandled error before the hint was attached.
func (e *NearMissError) Unwrap() error { return e.Err }

// toError converts a recovered panic value into an error:
// error panics pass through unchanged; everything else becomes *PanicError.
func toError(v interface{}, pcs []uintptr) error {
	if err, ok := v.(error); ok {
		return err
	}
	return &PanicError{Value: v, pcs: pcs}
}

// asMatch matches v against error type E using errors.As semantics:
// it unwraps wrapping chains. E and *E are distinct targets; a value panic
// does not match a pointer clause, and the reverse is also true.
func asMatch[E error](v interface{}) (E, bool) {
	var target E
	if err, ok := v.(error); ok {
		if errors.As(err, &target) {
			return target, true
		}
	}
	return target, false
}

// ============================================
// Clause - declarative handler clauses for Run
// ============================================

// Clause is a single handler declaration for Run. Build clauses with
// On, OnAs, OnIs, Map, MapAs, MapIs, Any and Cleanup; do not construct Clause directly.
type Clause struct {
	match     func(interface{}) bool // nil means match anything (Any)
	run       func(interface{})
	translate func(interface{}) error // non-nil: handler return becomes Run's error
	cleanup   bool                    // Cleanup clause: always runs, in LIFO order
	elemType  reflect.Type            // dereferenced target type for typed clauses
	ptrDepth  int                     // pointer indirection count on target type
	kind      string                  // On, OnAs, Map, MapAs — used in near-miss hints
}

func stripPtr(t reflect.Type) (reflect.Type, int) {
	depth := 0
	for t != nil && t.Kind() == reflect.Ptr {
		depth++
		t = t.Elem()
	}
	return t, depth
}

func clauseType[E any]() (reflect.Type, int) {
	return stripPtr(reflect.TypeOf((*E)(nil)).Elem())
}

func shortTypeName(t reflect.Type) string {
	if t == nil {
		return "<nil>"
	}
	if name := t.Name(); name != "" {
		return name
	}
	return t.String()
}

func formatType(elem reflect.Type, depth int) string {
	if depth <= 0 {
		return shortTypeName(elem)
	}
	return strings.Repeat("*", depth) + shortTypeName(elem)
}

func typedClause[E any](kind string, match func(interface{}) bool, run func(interface{}), translate func(interface{}) error) Clause {
	elem, depth := clauseType[E]()
	return Clause{
		match:     match,
		run:       run,
		translate: translate,
		elemType:  elem,
		ptrDepth:  depth,
		kind:      kind,
	}
}

// On matches panics whose value has exactly type E (same semantics as Catch).
// Order matters: the first matching clause handles the panic and the rest
// are skipped. A nil handler yields an inert clause.
// On[error] matches every error value and consumes it.
func On[E any](handler func(E)) Clause {
	if handler == nil {
		return Clause{}
	}
	return typedClause[E]("On",
		func(v interface{}) bool { _, ok := v.(E); return ok },
		func(v interface{}) { handler(v.(E)) },
		nil,
	)
}

// OnAs matches panics using errors.As semantics: it penetrates
// fmt.Errorf("%w", ...) wrapping chains.
// E and *E are different targets. errtypes constructors return values, so
// write OnAs(func(e errtypes.ValidationError)) for those. Use the pointer
// form only when the panicked value is a pointer.
// A nil handler yields an inert clause.
// OnAs[error] matches every error and consumes it; put OnIs ahead of it
// when a sentinel should be handled on its own.
func OnAs[E error](handler func(E)) Clause {
	if handler == nil {
		return Clause{}
	}
	return typedClause[E]("OnAs",
		func(v interface{}) bool { _, ok := asMatch[E](v); return ok },
		func(v interface{}) {
			e, _ := asMatch[E](v)
			handler(e)
		},
		nil,
	)
}

// OnIs matches when the panic value is an error and errors.Is(err, target)
// is true. Other panics fall through to later clauses.
// A nil target or nil handler yields an inert clause.
// errtypes errors match by category (for example ValidationError matches on
// a non-zero Code), which is the same rule as their Is methods.
func OnIs(target error, handler func(error)) Clause {
	if target == nil || handler == nil {
		return Clause{}
	}
	return Clause{
		match: func(v interface{}) bool {
			err, ok := v.(error)
			return ok && errors.Is(err, target)
		},
		run: func(v interface{}) { handler(v.(error)) },
	}
}

// Map matches panics of exactly type E (same as On). The handler's non-nil
// return becomes Run's result; a nil return means the panic was handled.
// A nil handler yields an inert clause.
func Map[E any](handler func(E) error) Clause {
	if handler == nil {
		return Clause{}
	}
	return typedClause[E]("Map",
		func(v interface{}) bool { _, ok := v.(E); return ok },
		nil,
		func(v interface{}) error { return handler(v.(E)) },
	)
}

// MapAs matches with errors.As semantics (same as OnAs). The handler's
// non-nil return becomes Run's result; a nil return means the panic was handled.
// E and *E are distinct targets. A nil handler yields an inert clause.
func MapAs[E error](handler func(E) error) Clause {
	if handler == nil {
		return Clause{}
	}
	return typedClause[E]("MapAs",
		func(v interface{}) bool { _, ok := asMatch[E](v); return ok },
		nil,
		func(v interface{}) error {
			e, _ := asMatch[E](v)
			return handler(e)
		},
	)
}

// MapIs matches when the panic value is an error and errors.Is(err, target)
// is true (same as OnIs). A non-nil return from handler becomes Run's result;
// a nil return means the panic was handled. A nil target or nil handler yields
// an inert clause.
func MapIs(target error, handler func(error) error) Clause {
	if target == nil || handler == nil {
		return Clause{}
	}
	return Clause{
		match: func(v interface{}) bool {
			err, ok := v.(error)
			return ok && errors.Is(err, target)
		},
		translate: func(v interface{}) error { return handler(v.(error)) },
	}
}

// Any matches any remaining unhandled panic. Place it last.
// Any hides a value/pointer near miss: with SetDebug(true) that miss is logged.
// A nil handler yields an inert clause.
func Any(handler func(interface{})) Clause {
	if handler == nil {
		return Clause{}
	}
	return Clause{run: func(v interface{}) { handler(v) }}
}

// Cleanup registers a function that always runs after dispatch, regardless
// of success, handled or unhandled panic, and even if a handler or another
// Cleanup panics. Multiple cleanups run in reverse registration order.
// A panic inside Cleanup becomes part of Run's returned error (joined with
// an unhandled business error when both exist) instead of escaping as a
// bare panic. A nil function yields an inert clause.
func Cleanup(fn func()) Clause {
	if fn == nil {
		return Clause{}
	}
	return Clause{
		run:     func(interface{}) { fn() },
		cleanup: true,
	}
}

// ============================================
// Run / Run1
// ============================================

// Run executes fn and dispatches any panic to the clauses in declaration
// order. It returns nil when fn succeeded or the panic was handled, and a
// non-nil error for unhandled panics (see PanicError for value wrapping)
// and for panics raised by Cleanup clauses.
//
// Guarantees:
//   - Cleanup clauses always run, LIFO, even when a handler or another cleanup panics;
//   - a nil Cleanup is ignored;
//   - a panic inside a handler propagates as *HandlerPanic after cleanups;
//   - a panic inside Cleanup is returned as an error, joined with an unhandled
//     business error when both exist;
//   - the returned error unwraps to the original error on error panics,
//     so errors.Is/errors.As work end-to-end.
//
// A nil fn is a no-op returning nil. Cleanups still run.
func Run(fn func(), clauses ...Clause) (unhandled error) {
	var cleanups []func(interface{})
	for _, c := range clauses {
		if c.cleanup && c.run != nil {
			cleanups = append(cleanups, c.run)
		}
	}

	// origin is the panic value being handled. A handler panic unwinds out of
	// dispatchClauses, so the value has to live in this frame for HandlerPanic.
	var origin interface{}

	// Registered first so it runs after the recover defer below: cleanups see
	// a handler panic that escaped dispatch, and a business panic that was
	// already turned into unhandled.
	defer func() {
		handlerPanic := recover()
		var hpcs []uintptr
		if handlerPanic != nil {
			hpcs = callers(handlerPanicCallersSkip)
		}
		var cerr error
		if len(cleanups) > 0 {
			cerr = runCleanups(cleanups)
		}
		if handlerPanic != nil {
			panic(&HandlerPanic{Value: handlerPanic, Original: origin, Cleanup: cerr, pcs: hpcs})
		}
		if cerr != nil {
			if unhandled != nil {
				unhandled = errors.Join(unhandled, cerr)
				return
			}
			unhandled = cerr
		}
	}()

	defer func() {
		if r := recover(); r != nil {
			origin = r
			unhandled = dispatchClauses(r, clauses)
		}
	}()

	if fn != nil {
		fn()
	}
	return nil
}

// Run1 is Run for functions with a return value. On success it returns the
// result and nil; on an unhandled panic it returns the zero value of T and
// the error. A nil fn returns the zero value and nil, same as Run(nil),
// and still runs Cleanup clauses.
func Run1[T any](fn func() T, clauses ...Clause) (T, error) {
	var zero T
	if fn == nil {
		return zero, Run(nil, clauses...)
	}
	var result T
	err := Run(func() { result = fn() }, clauses...)
	if err != nil {
		return zero, err
	}
	return result, nil
}

// dispatchClauses runs the first matching non-cleanup clause against r.
// Returns nil when handled, the handler's error for a translate clause,
// or the unhandled panic bridged to error. A same-name pointer mismatch
// that nothing handled is wrapped in *NearMissError.
func dispatchClauses(r interface{}, clauses []Clause) error {
	for i, c := range clauses {
		if c.cleanup || (c.run == nil && c.translate == nil) {
			continue
		}
		if c.match != nil && !c.match(r) {
			continue
		}
		if c.match == nil && debugMode.Load() {
			if hint := nearMissHint(r, clauses[:i]); hint != "" {
				debugLog("Run: %s", hint)
			}
		}
		if c.translate != nil {
			if err := c.translate(r); err != nil {
				return err
			}
			return nil
		}
		c.run(r)
		return nil
	}
	var err error
	if e, ok := r.(error); ok {
		err = e
	} else {
		err = &PanicError{Value: r, pcs: callers(runCallersSkip)}
	}
	return attachNearMiss(err, r, clauses)
}

func runCleanups(fns []func(interface{})) error {
	var joined error
	for i := len(fns) - 1; i >= 0; i-- {
		fn := fns[i]
		func() {
			defer func() {
				if r := recover(); r != nil {
					var cerr error
					if e, ok := r.(error); ok {
						cerr = e
					} else {
						cerr = &PanicError{Value: r, pcs: callers(cleanupCallersSkip)}
					}
					joined = errors.Join(joined, cerr)
				}
			}()
			fn(nil)
		}()
	}
	return joined
}

func attachNearMiss(err error, v interface{}, clauses []Clause) error {
	hint := nearMissHint(v, clauses)
	if hint == "" {
		return err
	}
	return &NearMissError{Err: err, Hint: hint}
}

func nearMissHint(v interface{}, clauses []Clause) string {
	if v == nil || len(clauses) == 0 {
		return ""
	}
	topElem, topDepth := stripPtr(reflect.TypeOf(v))

	for _, c := range clauses {
		if c.elemType == nil {
			continue
		}
		if c.kind == "On" || c.kind == "Map" {
			if topElem == c.elemType && topDepth != c.ptrDepth {
				return fmt.Sprintf("%s[%s] did not match %s", c.kind, formatType(c.elemType, c.ptrDepth), formatType(topElem, topDepth))
			}
			continue
		}
		// OnAs / MapAs: scan the full Unwrap tree (single %w chains and errors.Join).
		var hint string
		walkErrorTypes(v, func(t reflect.Type) bool {
			elem, depth := stripPtr(t)
			if elem == c.elemType && depth != c.ptrDepth {
				hint = fmt.Sprintf("%s[%s] did not match %s", c.kind, formatType(c.elemType, c.ptrDepth), formatType(elem, depth))
				return true
			}
			return false
		})
		if hint != "" {
			return hint
		}
	}
	return ""
}

// walkErrorTypes visits the dynamic type of v and any wrapped errors reachable
// via Unwrap() error or Unwrap() []error. It bounds recursion depth and tracks
// pointer addresses to stay safe against cyclic Unwrap implementations.
func walkErrorTypes(v interface{}, visit func(reflect.Type) bool) {
	const maxWalkDepth = 64
	var visited map[uintptr]struct{}

	var walk func(cur interface{}, depth int) bool
	walk = func(cur interface{}, depth int) bool {
		if cur == nil || depth >= maxWalkDepth {
			return false
		}
		t := reflect.TypeOf(cur)
		if t == nil {
			return false
		}
		if t.Kind() == reflect.Ptr {
			rv := reflect.ValueOf(cur)
			if rv.IsNil() {
				return visit(t)
			}
			ptr := rv.Pointer()
			if visited == nil {
				visited = make(map[uintptr]struct{}, 4)
			}
			if _, seen := visited[ptr]; seen {
				return false
			}
			visited[ptr] = struct{}{}
		}
		if visit(t) {
			return true
		}
		err, ok := cur.(error)
		if !ok {
			return false
		}
		switch u := err.(type) {
		case interface{ Unwrap() error }:
			if next := u.Unwrap(); next != nil {
				return walk(next, depth+1)
			}
		case interface{ Unwrap() []error }:
			for _, child := range u.Unwrap() {
				if child != nil && walk(child, depth+1) {
					return true
				}
			}
		}
		return false
	}

	walk(v, 0)
}

// ============================================
// CatchAs - errors.As semantics for the Try/TryWithResult chains
// ============================================

// CatchAs handles panics of error type E using errors.As semantics,
// penetrating fmt.Errorf("%w", ...) wrappers.
// E and *E are distinct targets: a value does not match *E, and a pointer
// does not match E. errtypes constructors return values.
// Use it exactly like Catch; the v1 exact-assertion behavior of Catch
// is unchanged.
func CatchAs[E error](tb *TryBlock, handler func(E)) *TryBlock {
	if tb == nil {
		debugLog("CatchAs: TryBlock is nil, returning empty TryBlock")
		return &TryBlock{}
	}
	if handler == nil {
		debugLog("CatchAs: handler is nil, returning TryBlock unchanged")
		return tb
	}
	if tb.err != nil && !tb.handled {
		if e, ok := asMatch[E](tb.err); ok {
			if debugMode.Load() {
				debugLog("CatchAs: matched %T via errors.As", e)
			}
			handler(e)
			tb.handled = true
		} else if debugMode.Load() {
			var zero E
			debugLog("CatchAs: no %T in error chain of %T", zero, tb.err)
		}
	}
	return tb
}

// CatchAsWithResult is CatchAs for TryBlockWithResult chains.
// E and *E are distinct targets, same as CatchAs.
func CatchAsWithResult[T any, E error](tb *TryBlockWithResult[T], handler func(E)) *TryBlockWithResult[T] {
	if tb == nil {
		debugLog("CatchAsWithResult: TryBlockWithResult is nil")
		return &TryBlockWithResult[T]{}
	}
	if handler == nil {
		debugLog("CatchAsWithResult: handler is nil, returning TryBlockWithResult unchanged")
		return tb
	}
	if tb.err != nil && !tb.handled {
		if e, ok := asMatch[E](tb.err); ok {
			if debugMode.Load() {
				debugLog("CatchAsWithResult: matched %T via errors.As", e)
			}
			handler(e)
			tb.handled = true
		} else if debugMode.Load() {
			var zero E
			debugLog("CatchAsWithResult: no %T in error chain of %T", zero, tb.err)
		}
	}
	return tb
}
