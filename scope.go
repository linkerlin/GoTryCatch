package gotrycatch

import (
	"fmt"
	"log/slog"
)

// Scope carries request- or test-local diagnostics and shared cleanup logic.
// A nil *Scope behaves like the package defaults, so methods are safe on nil.
// Scopes are not safe for concurrent mutation; build one per request or test.
type Scope struct {
	debug    bool
	logger   *slog.Logger
	cleanups []func()
}

// ScopeOption configures a Scope.
type ScopeOption func(*Scope)

// WithDebug enables or disables debug diagnostics for the scope only.
func WithDebug(enabled bool) ScopeOption {
	return func(s *Scope) { s.debug = enabled }
}

// WithLogger routes scope diagnostics to logger. A nil logger keeps the
// process-wide debug writer.
func WithLogger(logger *slog.Logger) ScopeOption {
	return func(s *Scope) { s.logger = logger }
}

// WithCleanup registers a function that runs after every Run/Run1 call on the
// scope, in reverse registration order.
func WithCleanup(fn func()) ScopeOption {
	return func(s *Scope) {
		if fn != nil {
			s.cleanups = append(s.cleanups, fn)
		}
	}
}

// NewScope builds a scope from the given options.
func NewScope(opts ...ScopeOption) *Scope {
	s := &Scope{}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// debugOn reports whether diagnostics are on. A nil scope falls back to the
// process-wide debug flag.
func (s *Scope) debugOn() bool {
	if s == nil {
		return debugMode.Load()
	}
	return s.debug
}

// logf writes a diagnostic line when the scope has debug enabled.
// A nil scope falls back to the process-wide debug settings.
func (s *Scope) logf(format string, args ...interface{}) {
	if s == nil {
		debugLog(format, args...)
		return
	}
	if !s.debug {
		return
	}
	msg := fmt.Sprintf(format, args...)
	if s.logger != nil {
		s.logger.Info(msg)
		return
	}
	currentDebugLogger().Printf("%s", msg)
}

// Try is Try bound to the scope: captured panics and diagnostics stay local.
func (s *Scope) Try(fn func()) *TryBlock {
	return try(s, fn)
}

// TryWithResult is TryWithResult bound to the scope.
func (s *Scope) TryWithResult[T any](fn func() T) *TryBlockWithResult[T] {
	return tryWithResult(s, fn)
}

// Must is the package-level Must, offered on the scope so a block can use one
// entry point for its helpers.
func (s *Scope) Must[T any](v T, err error) T {
	return Must(v, err)
}

// Run is Run with clause dispatch diagnostics routed through the scope.
// Scope cleanups run after the call, after any clause cleanups.
func (s *Scope) Run(fn func(), clauses ...Clause) error {
	if s == nil {
		return run(fn, nil, clauses...)
	}
	all := make([]Clause, 0, len(s.cleanups)+len(clauses))
	for _, cleanup := range s.cleanups {
		all = append(all, Cleanup(cleanup))
	}
	all = append(all, clauses...)
	return run(fn, s, all...)
}

// Run1 is Run1 with clause dispatch diagnostics routed through the scope.
func (s *Scope) Run1[T any](fn func() T, clauses ...Clause) (T, error) {
	var zero T
	if fn == nil {
		return zero, s.Run(nil, clauses...)
	}
	var result T
	err := s.Run(func() { result = fn() }, clauses...)
	if err != nil {
		return zero, err
	}
	return result, nil
}
