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

func TestGenericMethods_Chain(t *testing.T) {
	var caughtValidation bool
	var caughtString bool

	Try(func() { panic(errtypes.NewValidationError("email", "invalid", 1001)) }).
		CatchAs(func(e errtypes.ValidationError) {
			caughtValidation = e.Field == "email"
		}).
		Catch(func(s string) { caughtString = true }).
		Finally(func() {})

	if !caughtValidation {
		t.Error("expected CatchAs to handle ValidationError through errors.As")
	}
	if caughtString {
		t.Error("second handler must not run after the error is handled")
	}
}

func TestGenericMethods_WithResultChain(t *testing.T) {
	var handled bool
	_, err := TryWithResult(func() int { panic("boom") }).
		Catch(func(s string) { handled = s == "boom" }).
		Result()

	if !handled {
		t.Error("expected Catch handler to run")
	}
	if err != nil {
		t.Errorf("expected handled error to yield nil, got %v", err)
	}
}

func TestThen_Transforms(t *testing.T) {
	got, err := TryWithResult(func() []byte { return []byte("abcd") }).
		Then(func(raw []byte) int { return len(raw) }).
		Then(func(n int) string { return strings.Repeat("x", n) }).
		Result()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "xxxx" {
		t.Errorf("expected xxxx, got %q", got)
	}
}

func TestThen_ShortCircuitsAfterPanic(t *testing.T) {
	called := false
	_, err := TryWithResult(func() int { panic("early") }).
		Then(func(int) int { called = true; return 1 }).
		Result()

	if called {
		t.Error("Then must not run after an unhandled panic")
	}
	if err == nil || err.Error() != "panic: early" {
		t.Errorf("expected the original panic to be carried, got %v", err)
	}
}

func TestThen_CapturesPanic(t *testing.T) {
	tb := TryWithResult(func() int { return 1 }).
		Then(func(int) int { panic("in-then") })

	if tb.HasError() != true {
		t.Fatal("expected the panic from Then to be captured")
	}
	if tb.GetError() != "in-then" {
		t.Errorf("expected in-then, got %v", tb.GetError())
	}
}

func TestThenErr(t *testing.T) {
	sentinel := errors.New("bad")
	_, err := TryWithResult(func() int { return 1 }).
		ThenErr(func(int) (string, error) { return "", sentinel }).
		Result()

	if !errors.Is(err, sentinel) {
		t.Errorf("expected sentinel error, got %v", err)
	}
}

func TestThen_AfterRecoverKeepsFlowing(t *testing.T) {
	got, err := TryWithResult(func() int { panic("boom") }).
		Recover(func(string) int { return 2 }).
		Then(func(n int) int { return n * 3 }).
		Result()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 6 {
		t.Errorf("expected 6, got %d", got)
	}
}

func TestRecover_ExactType(t *testing.T) {
	got, err := TryWithResult(func() int {
		panic(errtypes.NewConfigError("port", "0", "missing"))
	}).Recover(func(e errtypes.ConfigError) int {
		return 8080
	}).Result()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 8080 {
		t.Errorf("expected fallback 8080, got %d", got)
	}
}

func TestRecover_NoMatchPassesThrough(t *testing.T) {
	_, err := TryWithResult(func() int { panic("boom") }).
		Recover(func(e errtypes.ConfigError) int { return 1 }).
		Result()

	if err == nil {
		t.Error("expected the unmatched panic to stay unhandled")
	}
}

func TestRecoverAs_Unwraps(t *testing.T) {
	got, err := TryWithResult(func() int {
		panic(fmt.Errorf("load: %w", errtypes.NewConfigError("port", "0", "missing")))
	}).RecoverAs(func(e errtypes.ConfigError) int {
		return 1
	}).Result()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 1 {
		t.Errorf("expected 1, got %d", got)
	}
}

func TestErrorAs(t *testing.T) {
	tb := Try(func() {
		panic(fmt.Errorf("save: %w", errtypes.NewValidationError("email", "invalid", 1001)))
	})

	ve, ok := tb.ErrorAs[errtypes.ValidationError]()
	if !ok {
		t.Fatal("expected ErrorAs to find ValidationError")
	}
	if ve.Field != "email" || ve.Code != 1001 {
		t.Errorf("unexpected error contents: %+v", ve)
	}
}

func TestErrorAs_MissAndNonError(t *testing.T) {
	if _, ok := Try(func() { panic("s") }).ErrorAs[error](); ok {
		t.Error("non-error panic must not match ErrorAs")
	}
	if _, ok := Try(nil).ErrorAs[error](); ok {
		t.Error("empty block must not match ErrorAs")
	}
	var nilTb *TryBlock
	if _, ok := nilTb.ErrorAs[error](); ok {
		t.Error("nil block must not match ErrorAs")
	}
}

func TestValueAs(t *testing.T) {
	if v, ok := Try(func() { panic("s") }).ValueAs[string](); !ok || v != "s" {
		t.Errorf("expected s, got %q, %v", v, ok)
	}
	if _, ok := Try(func() { panic(1) }).ValueAs[string](); ok {
		t.Error("string target must not match an int panic")
	}
	if _, ok := Try(nil).ValueAs[string](); ok {
		t.Error("empty block must not match ValueAs")
	}
}

func TestPolicy_ReusableMapping(t *testing.T) {
	policy := NewPolicy().
		MapAs(func(e errtypes.ValidationError) error { return fmt.Errorf("400: %w", e) }).
		MapAs(func(e errtypes.AuthError) error { return fmt.Errorf("401: %w", e) })

	_, err := policy.Run1(func() int { panic(errtypes.NewValidationError("email", "invalid", 1001)) })
	if err == nil || !strings.Contains(err.Error(), "400:") {
		t.Errorf("expected mapped validation error, got %v", err)
	}

	_, err = policy.Run1(func() int { panic("other") })
	if err == nil || !strings.Contains(err.Error(), "panic: other") {
		t.Errorf("expected unmapped panic to surface, got %v", err)
	}
}

func TestPolicy_NilSafe(t *testing.T) {
	var p *Policy
	if _, err := p.Run1(func() int { return 3 }); err != nil {
		t.Errorf("nil policy should just run fn, got %v", err)
	}
	if err := p.Run(nil); err != nil {
		t.Errorf("nil policy should be a no-op, got %v", err)
	}
}

func TestPolicy_ChainAndRun(t *testing.T) {
	var caught bool
	p := NewPolicy().On(func(e int) { caught = true }).Cleanup(func() {})
	if err := p.Run(func() { panic(7) }); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !caught {
		t.Error("expected policy handler to run")
	}
}

func TestScope_DebugIsolation(t *testing.T) {
	var scoped bytes.Buffer
	scope := NewScope(
		WithDebug(true),
		WithLogger(slog.New(slog.NewTextHandler(&scoped, nil))),
	)

	scope.Try(func() { panic("boom") }).Catch(func(e string) {})

	if !strings.Contains(scoped.String(), "matched") {
		t.Errorf("expected scoped debug output, got %q", scoped.String())
	}
	if IsDebug() {
		t.Error("scope debug must not flip the process-wide flag")
	}
}

func TestScope_DebugOffStaysQuiet(t *testing.T) {
	var buf bytes.Buffer
	scope := NewScope(WithDebug(false), WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))

	scope.Try(func() { panic("boom") }).Catch(func(e errtypes.ConfigError) {})
	scope.logf("hidden")

	if buf.Len() != 0 {
		t.Errorf("expected no output when scope debug is off, got %q", buf.String())
	}
}

func TestScope_ConcurrentCleanupAndRun(t *testing.T) {
	var mu sync.Mutex
	cleaned := 0
	scope := NewScope(WithCleanup(func() {
		mu.Lock()
		cleaned++
		mu.Unlock()
	}))

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := scope.Run1(func() int { return 1 }); err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()

	if cleaned != 8 {
		t.Errorf("expected 8 scope cleanups, got %d", cleaned)
	}
}

func TestTryBlockWithResult_ErrorAs(t *testing.T) {
	tb := TryWithResult(func() int {
		panic(fmt.Errorf("wrap: %w", errtypes.NewDatabaseError("SELECT", "users", errors.New("down"))))
	})
	de, ok := tb.ErrorAs[errtypes.DatabaseError]()
	if !ok || de.Table != "users" {
		t.Errorf("expected DatabaseError, got %+v, %v", de, ok)
	}
	if _, ok := tb.ErrorAs[errtypes.AuthError](); ok {
		t.Error("expected AuthError to miss")
	}
	var nilTb *TryBlockWithResult[int]
	if _, ok := nilTb.ErrorAs[error](); ok {
		t.Error("nil block must not match ErrorAs")
	}
}

func TestThen_NilPaths(t *testing.T) {
	var nilTb *TryBlockWithResult[int]
	if out := nilTb.Then(func(int) string { return "" }); out == nil {
		t.Error("nil receiver Then must return a non-nil block")
	}
	if out := TryWithResult(func() int { return 1 }).Then[int](nil); out == nil || out.HasError() {
		t.Error("nil fn must yield an empty block")
	}
}

func TestThen_UsesScope(t *testing.T) {
	var buf bytes.Buffer
	scope := NewScope(WithDebug(true), WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))
	tb := scope.TryWithResult(func() int { return 1 }).
		Then(func(int) int { panic("then-boom") })
	if tb.Err() == nil {
		t.Error("expected the Then panic to be captured")
	}
	if !strings.Contains(buf.String(), "Then: captured panic") {
		t.Errorf("expected scoped debug output, got %q", buf.String())
	}
}

func TestThenErr_NilAndShortCircuit(t *testing.T) {
	var nilTb *TryBlockWithResult[int]
	if out := nilTb.ThenErr(func(int) (string, error) { return "", nil }); out == nil {
		t.Error("nil receiver ThenErr must return a non-nil block")
	}

	short := TryWithResult(func() int { panic("early") }).
		ThenErr(func(int) (string, error) { t.Fatal("must not run"); return "", nil })
	if short.Err() == nil {
		t.Error("expected the error to short-circuit")
	}

	if out := TryWithResult(func() int { return 1 }).ThenErr[string](nil); out == nil {
		t.Error("nil fn must yield a non-nil block")
	}

	if tb := TryWithResult(func() int { return 1 }).ThenErr(func(int) (string, error) {
		panic("thenErr-boom")
	}); tb.Err() == nil {
		t.Error("expected the ThenErr panic to be captured")
	}
}

func TestRecover_Branches(t *testing.T) {
	var nilTb *TryBlockWithResult[int]
	if nilTb.Recover(func(int) int { return 0 }) != nil {
		t.Error("nil receiver must stay nil")
	}

	if tb := TryWithResult(func() int { return 1 }).Recover[int](nil); !tb.IsHandled() && tb.Err() != nil {
		t.Error("nil fn must not change a healthy block")
	}

	handled := TryWithResult(func() int { panic(1) }).Catch(func(int) {})
	if out := handled.Recover(func(int) int { t.Error("must not run"); return 0 }); out != handled {
		t.Error("handled block must not recover twice")
	}
}

func TestRecoverAs_Branches(t *testing.T) {
	var nilTb *TryBlockWithResult[int]
	if nilTb.RecoverAs(func(error) int { return 0 }) != nil {
		t.Error("nil receiver must stay nil")
	}

	if tb := TryWithResult(func() int { return 1 }).RecoverAs[error](nil); tb.HasError() {
		t.Error("nil fn must not change a healthy block")
	}

	missed := TryWithResult(func() int { panic("s") }).RecoverAs(func(error) int { t.Error("must not run"); return 0 })
	if missed.IsHandled() {
		t.Error("non-error panic must not match RecoverAs")
	}
}

func TestPolicy_AllRuleBuilders(t *testing.T) {
	sentinel := errors.New("sentinel")
	var onAs, onIs, mapped, anyHit bool
	p := NewPolicy(Clause{}).
		OnAs(func(e errtypes.AuthError) { onAs = true }).
		OnIs(sentinel, func(error) { onIs = true }).
		Map(func(s string) error { mapped = true; return nil }).
		MapIs(sentinel, func(error) error { return nil }).
		Any(func(interface{}) { anyHit = true })

	if err := p.Run(func() { panic(errtypes.NewAuthError("login", "u", "bad")) }); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !onAs {
		t.Error("expected OnAs rule")
	}

	if err := p.Run(func() { panic(sentinel) }); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !onIs {
		t.Error("expected OnIs rule")
	}

	if err := p.Run(func() { panic("mapped") }); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !mapped {
		t.Error("expected Map rule")
	}

	if err := p.Run(func() { panic(99) }); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	if !anyHit {
		t.Error("expected Any rule")
	}
}

func TestPolicy_NilReceiversAndInertRules(t *testing.T) {
	var p *Policy
	if out := p.On(func(int) {}); out != nil {
		t.Error("nil policy chain must stay nil")
	}
	if out := p.Cleanup(nil); out != nil {
		t.Error("nil policy chain must stay nil")
	}

	// nil handlers produce inert clauses and must not panic
	empty := NewPolicy().
		On[string](nil).
		OnAs[error](nil).
		OnIs(nil, nil).
		Map[string](nil).
		MapAs[error](nil).
		MapIs(nil, nil).
		Any(nil).
		Cleanup(nil)
	if err := empty.Run(func() {}); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestScope_TryWithResultAndLogf(t *testing.T) {
	var buf bytes.Buffer
	SetDebugOutput(&buf)
	defer SetDebugOutput(nil)

	scope := NewScope(WithDebug(true))
	tb := scope.TryWithResult(func() int { panic("boom") })
	tb.Catch(func(e errtypes.ConfigError) {})
	if !strings.Contains(buf.String(), "Catch: type string does not match") {
		t.Errorf("expected scope debug on the process writer, got %q", buf.String())
	}

	var nilScope *Scope
	if nilScope.debugOn() {
		t.Error("nil scope without global debug must be quiet")
	}
	nilScope.logf("quiet")
}

func TestBlockCore_NilHelpers(t *testing.T) {
	var c *blockCore
	if c.debugEnabled() {
		t.Error("nil core must not report debug")
	}
	c.logf("no-op")

	var buf bytes.Buffer
	SetDebugOutput(&buf)
	defer SetDebugOutput(nil)
	SetDebug(true)
	defer SetDebug(false)

	var s *Scope
	if !s.debugOn() {
		t.Error("nil scope must follow the global debug flag")
	}
	s.logf("global-debug")
	if !strings.Contains(buf.String(), "global-debug") {
		t.Errorf("expected the global writer to receive the line, got %q", buf.String())
	}
}

func TestRecover_DebugMiss(t *testing.T) {
	var buf bytes.Buffer
	scope := NewScope(WithDebug(true), WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))
	tb := scope.TryWithResult(func() int { panic("s") })
	tb.Recover(func(e errtypes.ConfigError) int { return 0 })
	tb.RecoverAs(func(e errtypes.ConfigError) int { return 0 })

	if !strings.Contains(buf.String(), "Recover: type string does not match") {
		t.Errorf("expected Recover mismatch log, got %q", buf.String())
	}
	if !strings.Contains(buf.String(), "RecoverAs: no") {
		t.Errorf("expected RecoverAs miss log, got %q", buf.String())
	}
}

func TestScope_Run1Error(t *testing.T) {
	scope := NewScope()
	if _, err := scope.Run1(func() int { panic("boom") }); err == nil {
		t.Error("expected the unhandled panic to surface as an error")
	}
}

func TestScope_Run1NilFn(t *testing.T) {
	scope := NewScope(WithCleanup(func() {}))
	if _, err := scope.Run1[int](nil); err != nil {
		t.Errorf("nil fn must be a no-op, got %v", err)
	}
}

func TestScope_MustAndNilSafe(t *testing.T) {
	scope := NewScope()
	if got := scope.Must(42, nil); got != 42 {
		t.Errorf("expected 42, got %d", got)
	}

	var nilScope *Scope
	if got := nilScope.Must("x", nil); got != "x" {
		t.Errorf("expected x, got %q", got)
	}
	tb := nilScope.Try(func() { panic("boom") })
	if tb.Err() == nil {
		t.Error("expected nil-scope Try to still capture the panic")
	}
	if err := nilScope.Run(nil); err != nil {
		t.Errorf("nil scope Run should be a no-op, got %v", err)
	}
}
