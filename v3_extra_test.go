package gotrycatch

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/linkerlin/gotrycatch/v3/errtypes"
)

// ============================================
// Generic methods on both block types: nil and inert paths
// ============================================

func TestTryBlock_GenericMethodNilPaths(t *testing.T) {
	var nilTb *TryBlock
	if out := nilTb.Catch(func(string) {}); out == nil {
		t.Error("nil receiver Catch must return a fresh block")
	}
	if out := nilTb.CatchAs(func(error) {}); out == nil {
		t.Error("nil receiver CatchAs must return a fresh block")
	}
	if out := nilTb.CatchAny(func(interface{}) {}); out == nil {
		t.Error("nil receiver CatchAny must return a fresh block")
	}

	tb := Try(func() { panic("boom") })
	if out := tb.Catch[any](nil); out != tb {
		t.Error("nil handler must leave the block unchanged")
	}
	if out := tb.CatchAs[error](nil); out != tb {
		t.Error("nil handler must leave the block unchanged")
	}
	if out := tb.CatchAny(nil); out != tb {
		t.Error("nil handler must leave the block unchanged")
	}
	if tb.IsHandled() {
		t.Error("nil handlers must not mark the error handled")
	}
}

func TestTryBlockWithResult_GenericMethodNilPaths(t *testing.T) {
	var nilTb *TryBlockWithResult[int]
	if out := nilTb.Catch(func(string) {}); out == nil {
		t.Error("nil receiver Catch must return a fresh block")
	}
	if out := nilTb.CatchAs(func(error) {}); out == nil {
		t.Error("nil receiver CatchAs must return a fresh block")
	}
	if out := nilTb.CatchAny(func(interface{}) {}); out == nil {
		t.Error("nil receiver CatchAny must return a fresh block")
	}

	tb := TryWithResult(func() int { panic("boom") })
	if out := tb.Catch[any](nil); out != tb {
		t.Error("nil handler must leave the block unchanged")
	}
	if out := tb.CatchAs[error](nil); out != tb {
		t.Error("nil handler must leave the block unchanged")
	}
	if out := tb.CatchAny(nil); out != tb {
		t.Error("nil handler must leave the block unchanged")
	}
}

func TestGenericMethods_ExactVsAs(t *testing.T) {
	wrapped := fmt.Errorf("save: %w", errtypes.NewValidationError("email", "bad", 1))

	exact := Try(func() { panic(wrapped) })
	exact.Catch(func(e errtypes.ValidationError) {
		t.Error("exact Catch must not unwrap")
	})
	if exact.IsHandled() {
		t.Error("exact Catch must not handle a wrapped panic")
	}

	as := Try(func() { panic(wrapped) })
	as.CatchAs(func(e errtypes.ValidationError) {
		if e.Code != 1 {
			t.Errorf("unexpected code %d", e.Code)
		}
	})
	if !as.IsHandled() {
		t.Error("CatchAs must handle a wrapped panic")
	}
}

func TestGenericMethods_WithResultCatchAs(t *testing.T) {
	got, err := TryWithResult(func() int {
		panic(fmt.Errorf("query: %w", errtypes.NewDatabaseError("SELECT", "users", errors.New("down"))))
	}).CatchAs(func(e errtypes.DatabaseError) {
		if e.Table != "users" {
			t.Errorf("unexpected table %q", e.Table)
		}
	}).Result()

	if err != nil {
		t.Errorf("handled error must yield nil, got %v", err)
	}
	if got != 0 {
		t.Errorf("Catch does not invent a value, got %d", got)
	}
}

// ============================================
// Then / ThenErr
// ============================================

func TestThen_ReceivesRecoveredValue(t *testing.T) {
	got, err := TryWithResult(func() int { panic("boom") }).
		Catch(func(string) {}).
		Then(func(n int) int { return n + 1 }).
		Result()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 1 {
		t.Errorf("expected the handled path to continue with the zero value, got %d", got)
	}
}

func TestThen_CarriesPanicStack(t *testing.T) {
	tb := TryWithResult(func() int { return 1 }).
		Then(func(int) int { panic("stacked") })

	pe, ok := tb.GetError().(string)
	if !ok || pe != "stacked" {
		t.Fatalf("expected string panic, got %#v", tb.GetError())
	}
	stack := tb.Err().(*PanicError).Stack()
	if len(stack) == 0 {
		t.Error("a non-error panic captured by Then must keep its stack")
	}
}

func TestThenErr_ChainContinues(t *testing.T) {
	got, err := TryWithResult(func() int { return 2 }).
		ThenErr(func(n int) (int, error) { return n * 3, nil }).
		Then(func(n int) string { return fmt.Sprintf("n=%d", n) }).
		Result()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "n=6" {
		t.Errorf("expected n=6, got %q", got)
	}
}

func TestThenErr_WrappedErrorKeepsChain(t *testing.T) {
	sentinel := errors.New("sentinel")
	_, err := TryWithResult(func() int { return 1 }).
		ThenErr(func(int) (int, error) { return 0, fmt.Errorf("outer: %w", sentinel) }).
		Result()

	if !errors.Is(err, sentinel) {
		t.Errorf("expected errors.Is through ThenErr, got %v", err)
	}
}

// ============================================
// Recover / RecoverAs
// ============================================

func TestRecover_ExactDoesNotUnwrap(t *testing.T) {
	_, err := TryWithResult(func() int {
		panic(fmt.Errorf("load: %w", errtypes.NewConfigError("k", "v", "bad")))
	}).Recover(func(e errtypes.ConfigError) int {
		t.Error("Recover must not unwrap")
		return 0
	}).Result()

	if err == nil {
		t.Error("wrapped panic must stay unhandled for exact Recover")
	}
}

func TestRecoverAs_ErrorsJoin(t *testing.T) {
	joined := errors.Join(
		errtypes.NewConfigError("port", "0", "missing"),
		errors.New("secondary"),
	)
	got, err := TryWithResult(func() int { panic(joined) }).
		RecoverAs(func(e errtypes.ConfigError) int { return 9 }).
		Result()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 9 {
		t.Errorf("expected 9, got %d", got)
	}
}

func TestRecover_HandlerPanicPropagates(t *testing.T) {
	var recovered interface{}
	func() {
		defer func() { recovered = recover() }()
		TryWithResult(func() int { panic(1) }).
			Recover(func(int) int { panic("recover-handler") })
	}()

	if recovered != "recover-handler" {
		t.Errorf("expected the handler panic to propagate, got %v", recovered)
	}
}

func TestRecover_ResultKeepsOriginalError(t *testing.T) {
	tb := TryWithResult(func() int { panic("boom") }).
		Recover(func(string) int { return 5 })

	if got, err := tb.Result(); err != nil || got != 5 {
		t.Errorf("expected (5, nil), got (%d, %v)", got, err)
	}
	if tb.Err() == nil {
		t.Error("Err() still reports the captured panic after Recover")
	}
	if !tb.IsHandled() {
		t.Error("Recover must mark the error handled")
	}
}

// ============================================
// ErrorAs / ValueAs
// ============================================

func TestErrorAs_HandledAndJoin(t *testing.T) {
	tb := Try(func() {
		panic(errors.Join(
			errtypes.NewAuthError("login", "alice", "bad"),
			errors.New("secondary"),
		))
	})
	ae, ok := tb.ErrorAs[errtypes.AuthError]()
	if !ok || ae.User != "alice" {
		t.Errorf("expected AuthError from errors.Join, got %+v, %v", ae, ok)
	}

	tb.Catch(func(e errtypes.AuthError) {})
	if _, ok := tb.ErrorAs[errtypes.AuthError](); !ok {
		t.Error("ErrorAs still reports the error after it is handled")
	}
}

func TestValueAs_ErrorAndInt(t *testing.T) {
	sentinel := errors.New("sentinel")
	if v, ok := Try(func() { panic(sentinel) }).ValueAs[error](); !ok || !errors.Is(v, sentinel) {
		t.Errorf("expected ErrorAs value, got %v, %v", v, ok)
	}
	if v, ok := Try(func() { panic(42) }).ValueAs[int](); !ok || v != 42 {
		t.Errorf("expected 42, got %d, %v", v, ok)
	}
	var nilTb *TryBlock
	if _, ok := nilTb.ValueAs[int](); ok {
		t.Error("nil block must not match ValueAs")
	}
}

// ============================================
// Policy
// ============================================

func TestPolicy_PrebuiltClauses(t *testing.T) {
	var caught bool
	p := NewPolicy(On(func(s string) { caught = true }))
	if err := p.Run(func() { panic("x") }); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !caught {
		t.Error("NewPolicy must keep prebuilt clauses")
	}
}

func TestPolicy_CleanupRunsLIFO(t *testing.T) {
	var order []string
	p := NewPolicy().
		Cleanup(func() { order = append(order, "first") }).
		Cleanup(func() { order = append(order, "second") })

	if err := p.Run(func() {}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Join(order, ",") != "second,first" {
		t.Errorf("expected LIFO cleanup order, got %v", order)
	}
}

func TestPolicy_Run1InfersResultType(t *testing.T) {
	type user struct{ Name string }
	p := NewPolicy(On(func(int) {}))
	got, err := p.Run1(func() user { return user{Name: "alice"} })
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Name != "alice" {
		t.Errorf("expected alice, got %+v", got)
	}
}

func TestPolicy_ConcurrentReuse(t *testing.T) {
	p := NewPolicy().
		MapAs(func(e errtypes.ValidationError) error { return fmt.Errorf("400: %w", e) }).
		Any(func(interface{}) {})

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := p.Run1(func() int {
				if i%2 == 0 {
					panic(errtypes.NewValidationError("f", "m", 1))
				}
				panic("fallback")
			})
			if i%2 == 0 && (err == nil || !strings.Contains(err.Error(), "400:")) {
				t.Errorf("expected mapped error, got %v", err)
			}
			if i%2 == 1 && err != nil {
				t.Errorf("expected Any to handle, got %v", err)
			}
		}(i)
	}
	wg.Wait()
}

// ============================================
// Scope
// ============================================

func TestScope_CleanupOrderAndPanic(t *testing.T) {
	var order []string
	scope := NewScope(WithCleanup(func() { order = append(order, "scope") }))

	err := scope.Run(func() {}, Cleanup(func() { order = append(order, "clause") }))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Join(order, ",") != "clause,scope" {
		t.Errorf("scope cleanup must run after clause cleanups, got %v", order)
	}

	panicky := NewScope(WithCleanup(func() { panic("cleanup-boom") }))
	err = panicky.Run(func() {})
	if err == nil {
		t.Fatal("expected a cleanup panic to surface as an error")
	}
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Errorf("expected a *PanicError in the chain, got %T", err)
	}
}

func TestScope_CleanupNilIgnored(t *testing.T) {
	scope := NewScope(WithCleanup(nil))
	if err := scope.Run(func() {}); err != nil {
		t.Errorf("nil cleanup must be ignored, got %v", err)
	}
}

func TestScope_RunNearMissLog(t *testing.T) {
	var buf bytes.Buffer
	scope := NewScope(
		WithDebug(true),
		WithLogger(slog.New(slog.NewTextHandler(&buf, nil))),
	)

	// value panic vs pointer clause: same base type, different pointer depth
	scope.Run(func() { panic(errtypes.NewValidationError("f", "m", 1)) },
		On(func(*errtypes.ValidationError) {}),
		Any(func(interface{}) {}),
	)

	if !strings.Contains(buf.String(), "Run: On[*ValidationError] did not match ValidationError") {
		t.Errorf("expected scope near-miss log, got %q", buf.String())
	}
}

func TestScope_LoggerNilUsesGlobalWriter(t *testing.T) {
	var buf bytes.Buffer
	SetDebugOutput(&buf)
	t.Cleanup(func() { SetDebugOutput(nil) })

	scope := NewScope(WithDebug(true), WithLogger(nil))
	scope.Try(func() { panic("boom") }).Catch(func(e errtypes.ConfigError) {})
	if !strings.Contains(buf.String(), "does not match") {
		t.Errorf("expected the global writer, got %q", buf.String())
	}
}

func TestScope_TryWithResultInheritsScope(t *testing.T) {
	var buf bytes.Buffer
	scope := NewScope(WithDebug(true), WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))

	tb := scope.TryWithResult(func() int { panic("boom") })
	if tb.scope != scope {
		t.Error("TryWithResult must bind the block to the scope")
	}
	tb.CatchAs(func(e errtypes.ConfigError) {})
	if !strings.Contains(buf.String(), "CatchAs: no") {
		t.Errorf("expected scoped CatchAs miss log, got %q", buf.String())
	}
}

func TestScope_ParallelIsolation(t *testing.T) {
	var buf1, buf2 bytes.Buffer
	s1 := NewScope(WithDebug(true), WithLogger(slog.New(slog.NewTextHandler(&buf1, nil))))
	s2 := NewScope(WithDebug(false), WithLogger(slog.New(slog.NewTextHandler(&buf2, nil))))

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		s1.Try(func() { panic("one") }).Catch(func(e string) {})
	}()
	go func() {
		defer wg.Done()
		s2.Try(func() { panic("two") }).Catch(func(e string) {})
	}()
	wg.Wait()

	if !strings.Contains(buf1.String(), "matched") {
		t.Errorf("s1 should log, got %q", buf1.String())
	}
	if buf2.Len() != 0 {
		t.Errorf("s2 debug is off and must stay quiet, got %q", buf2.String())
	}
}

func TestScope_MustPanicIsCatchable(t *testing.T) {
	scope := NewScope()
	sentinel := errors.New("config missing")
	_, err := scope.Run1(func() int {
		return scope.Must(0, sentinel)
	})
	if !errors.Is(err, sentinel) {
		t.Errorf("expected the Must panic to surface, got %v", err)
	}
}

func TestScope_BlockDebugHelpers(t *testing.T) {
	var buf bytes.Buffer
	scope := NewScope(WithDebug(true), WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))
	tb := scope.Try(func() { panic("boom") })

	if !tb.debugEnabled() {
		t.Error("scoped block must report debug enabled")
	}
	tb.logf("manual-line")
	if !strings.Contains(buf.String(), "manual-line") {
		t.Errorf("expected manual log line, got %q", buf.String())
	}
}

func TestRecover_DebugMatch(t *testing.T) {
	var buf bytes.Buffer
	scope := NewScope(WithDebug(true), WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))

	exact := scope.TryWithResult(func() int {
		panic(errtypes.NewConfigError("k", "v", "bad"))
	})
	if got := exact.Recover(func(e errtypes.ConfigError) int { return 3 }); got.GetResult() != 3 {
		t.Errorf("expected 3, got %d", got.GetResult())
	}
	if !strings.Contains(buf.String(), "Recover: type errtypes.ConfigError matched") {
		t.Errorf("expected Recover match log, got %q", buf.String())
	}

	buf.Reset()
	unwrapped := scope.TryWithResult(func() int {
		panic(fmt.Errorf("w: %w", errtypes.NewConfigError("k", "v", "bad")))
	})
	if got := unwrapped.RecoverAs(func(e errtypes.ConfigError) int { return 4 }); got.GetResult() != 4 {
		t.Errorf("expected 4, got %d", got.GetResult())
	}
	if !strings.Contains(buf.String(), "RecoverAs: matched errtypes.ConfigError") {
		t.Errorf("expected RecoverAs match log, got %q", buf.String())
	}
}

func TestBlockCore_DispatchNil(t *testing.T) {
	var c *blockCore
	if c.dispatch("Catch", func(string) {}) {
		t.Error("nil core dispatch must miss")
	}
	if c.dispatchAs("CatchAs", func(error) {}) {
		t.Error("nil core dispatchAs must miss")
	}
	c.catchAny("CatchAny", func(interface{}) {})
	c.rethrow("Finally")
	if c.asError() != nil {
		t.Error("nil core must not produce an error")
	}
}
