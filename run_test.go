package gotrycatch

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	trycatcherrors "github.com/linkerlin/gotrycatch/v2/errtypes"
)

// ============================================
// Run basics
// ============================================

func TestRun_NoPanic(t *testing.T) {
	var ran bool
	err := Run(func() { ran = true })
	if err != nil {
		t.Errorf("Expected nil error, got %v", err)
	}
	if !ran {
		t.Error("Expected fn to run")
	}
}

func TestRun_NilFn(t *testing.T) {
	if err := Run(nil); err != nil {
		t.Errorf("Expected nil error for nil fn, got %v", err)
	}
}

func TestRun_OnExactMatch(t *testing.T) {
	var caught string
	err := Run(func() { panic("boom") },
		On(func(e string) { caught = e }),
	)
	if err != nil {
		t.Errorf("Expected handled (nil error), got %v", err)
	}
	if caught != "boom" {
		t.Errorf("Expected 'boom', got %q", caught)
	}
}

func TestRun_FirstMatchWins(t *testing.T) {
	var order []string
	err := Run(func() { panic("x") },
		On(func(e int) { order = append(order, "int") }),
		On(func(e string) { order = append(order, "string1") }),
		On(func(e string) { order = append(order, "string2") }),
		Any(func(v interface{}) { order = append(order, "any") }),
	)
	if err != nil {
		t.Errorf("Expected nil error, got %v", err)
	}
	if len(order) != 1 || order[0] != "string1" {
		t.Errorf("Expected only first string clause to run, got %v", order)
	}
}

func TestRun_AnyFallback(t *testing.T) {
	var anyCalled bool
	err := Run(func() { panic(42) },
		On(func(e string) { t.Error("string clause must not run") }),
		Any(func(v interface{}) { anyCalled = true }),
	)
	if err != nil {
		t.Errorf("Expected nil error, got %v", err)
	}
	if !anyCalled {
		t.Error("Expected Any fallback to run")
	}
}

// ============================================
// OnAs: errors.As penetration
// ============================================

func TestRun_OnAs_PenetratesWrapping(t *testing.T) {
	var caught trycatcherrors.DatabaseError
	err := Run(func() {
		panic(fmt.Errorf("query failed: %w", trycatcherrors.NewDatabaseError("SELECT", "users", errors.New("conn refused"))))
	},
		OnAs(func(e trycatcherrors.DatabaseError) { caught = e }),
	)
	if err != nil {
		t.Errorf("Expected handled, got %v", err)
	}
	if caught.Table != "users" {
		t.Errorf("Expected DatabaseError to be extracted, got %+v", caught)
	}
}

func TestRun_OnAs_PointerForm(t *testing.T) {
	// pointer panics match pointer clauses — E and *E are distinct As targets
	dbErr := &trycatcherrors.DatabaseError{Operation: "DELETE", Table: "rows"}
	var caught *trycatcherrors.DatabaseError
	err := Run(func() { panic(fmt.Errorf("wrap: %w", dbErr)) },
		OnAs(func(e *trycatcherrors.DatabaseError) { caught = e }),
	)
	if err != nil {
		t.Errorf("Expected handled, got %v", err)
	}
	if caught != dbErr {
		t.Errorf("Expected same pointer, got %p", caught)
	}
}

func TestRun_OnAs_ValuePanicDirect(t *testing.T) {
	// errtypes constructors return value types; OnAs must accept them without wrapping
	var caught trycatcherrors.ValidationError
	err := Run(func() {
		panic(trycatcherrors.NewValidationError("email", "bad", 1))
	},
		OnAs(func(e trycatcherrors.ValidationError) { caught = e }),
	)
	if err != nil {
		t.Errorf("Expected handled, got %v", err)
	}
	if caught.Field != "email" {
		t.Errorf("Expected field 'email', got %q", caught.Field)
	}
}

func TestRun_OnAs_DoesNotMatchUnrelated(t *testing.T) {
	var anyCalled bool
	err := Run(func() { panic("plain string") },
		OnAs(func(e *trycatcherrors.DatabaseError) { t.Error("must not match") }),
		Any(func(v interface{}) { anyCalled = true }),
	)
	if err != nil {
		t.Errorf("Expected Any to handle, got %v", err)
	}
	if !anyCalled {
		t.Error("Expected Any fallback")
	}
}

// ============================================
// Unhandled panics → error
// ============================================

func TestRun_Unhandled_ReturnsError(t *testing.T) {
	err := Run(func() { panic("nobody catches me") })
	if err == nil {
		t.Fatal("Expected non-nil error")
	}
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("Expected *PanicError, got %T", err)
	}
	if pe.Value != "nobody catches me" {
		t.Errorf("Expected Value preserved, got %v", pe.Value)
	}
	if got := err.Error(); got != "panic: nobody catches me" {
		t.Errorf("Unexpected Error(): %q", got)
	}
}

func TestRun_Unhandled_ErrorPanic_Unwraps(t *testing.T) {
	sentinel := errors.New("sentinel")
	err := Run(func() { panic(fmt.Errorf("wrap1: %w", fmt.Errorf("wrap2: %w", sentinel))) })
	if !errors.Is(err, sentinel) {
		t.Errorf("Expected errors.Is to reach sentinel, got %v", err)
	}
	// error panics pass through unwrapped
	if _, isPanicErr := err.(*PanicError); isPanicErr {
		t.Error("error panics should pass through unwrapped")
	}
}

func TestPanicError_Stack(t *testing.T) {
	err := Run(func() { panic("with stack") })
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("Expected *PanicError, got %T", err)
	}
	stack := pe.Stack()
	if len(stack) == 0 {
		t.Error("Expected non-empty stack")
	}
	if !strings.Contains(stack[0], "run_test.go") {
		t.Errorf("Expected top frame in this test file, got %q", stack[0])
	}
	// rebuilt per call, no cached mutation
	if again := pe.Stack(); len(again) != len(stack) {
		t.Error("Stack() should be deterministic per call")
	}
}

// ============================================
// Cleanup semantics
// ============================================

func TestRun_Cleanup_AlwaysRuns(t *testing.T) {
	steps := map[string]int{}
	record := func(s string) Clause { return Cleanup(func() { steps[s]++ }) }

	// success
	Run(func() {}, record("success"))
	// handled
	Run(func() { panic("x") }, On(func(e string) {}), record("handled"))
	// unhandled
	Run(func() { panic("x") }, record("unhandled"))

	for k, v := range steps {
		if v != 1 {
			t.Errorf("Cleanup %q ran %d times, want 1", k, v)
		}
	}
}

func TestRun_Cleanup_ReverseOrder(t *testing.T) {
	var order []string
	Run(func() { panic("x") },
		Cleanup(func() { order = append(order, "first") }),
		Cleanup(func() { order = append(order, "second") }),
	)
	if len(order) != 2 || order[0] != "second" || order[1] != "first" {
		t.Errorf("Expected LIFO order [second first], got %v", order)
	}
}

func TestRun_HandlerPanic_StillCleansUp(t *testing.T) {
	var cleaned bool
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("Expected handler panic to propagate")
		}
		hp, ok := r.(*HandlerPanic)
		if !ok {
			t.Fatalf("Expected *HandlerPanic, got %T (%v)", r, r)
		}
		if hp.Value != "handler panic" {
			t.Errorf("Expected handler value, got %v", hp.Value)
		}
		if hp.Original != "original" {
			t.Errorf("Expected original panic preserved, got %v", hp.Original)
		}
		if !cleaned {
			t.Error("Expected Cleanup to run despite handler panic")
		}
	}()

	Run(func() { panic("original") },
		On(func(e string) { panic("handler panic") }),
		Cleanup(func() { cleaned = true }),
	)
}

func TestRun_NilHandlers_AreInert(t *testing.T) {
	// On(nil) and Any(nil) must not match (inert clauses), panic stays unhandled
	err := Run(func() { panic("x") },
		On(func(e string) {}),
	)
	_ = err // just must not hang or blow up
	err = Run(func() { panic("x") }, Any(nil))
	if err == nil {
		t.Error("Any(nil) should be inert, leaving panic unhandled")
	}
}

// ============================================
// Run1
// ============================================

func TestRun1_Success(t *testing.T) {
	v, err := Run1(func() int { return 42 })
	if err != nil || v != 42 {
		t.Errorf("Expected (42, nil), got (%d, %v)", v, err)
	}
}

func TestRun1_Unhandled(t *testing.T) {
	v, err := Run1(func() int { panic("boom") })
	if err == nil {
		t.Error("Expected error")
	}
	if v != 0 {
		t.Errorf("Expected zero value, got %d", v)
	}
}

func TestRun1_Handled(t *testing.T) {
	var caught string
	v, err := Run1(func() int { panic("boom") },
		On(func(e string) { caught = e }),
	)
	if err != nil {
		t.Errorf("Expected nil error when handled, got %v", err)
	}
	if caught != "boom" {
		t.Errorf("Expected handler to run, got %q", caught)
	}
	if v != 0 {
		t.Errorf("Expected zero value on panic, got %d", v)
	}
}

// ============================================
// Err() bridge on TryBlock / TryBlockWithResult
// ============================================

func TestTryBlock_Err(t *testing.T) {
	// no error
	if err := Try(func() {}).Err(); err != nil {
		t.Errorf("Expected nil, got %v", err)
	}

	// nil receiver
	var nilTb *TryBlock
	if err := nilTb.Err(); err != nil {
		t.Errorf("Expected nil for nil receiver, got %v", err)
	}

	// error panic passes through as-is
	orig := errors.New("original")
	err := Try(func() { panic(orig) }).Err()
	if err != orig {
		t.Errorf("Expected original error, got %v", err)
	}

	// non-error panic wrapped
	err = Try(func() { panic("str") }).Err()
	var pe *PanicError
	if !errors.As(err, &pe) || pe.Value != "str" {
		t.Errorf("Expected *PanicError{str}, got %v", err)
	}
}

func TestTryBlockWithResult_Err(t *testing.T) {
	if err := TryWithResult(func() int { return 1 }).Err(); err != nil {
		t.Errorf("Expected nil, got %v", err)
	}
	orig := errors.New("orig")
	if err := TryWithResult(func() int { panic(orig) }).Err(); err != orig {
		t.Errorf("Expected original error, got %v", err)
	}
	var nilTb *TryBlockWithResult[int]
	if err := nilTb.Err(); err != nil {
		t.Errorf("Expected nil for nil receiver, got %v", err)
	}
}

// ============================================
// CatchAs on the classic chains
// ============================================

func TestCatchAs_WrappedPanic(t *testing.T) {
	inner := trycatcherrors.NewDatabaseError("INSERT", "logs", errors.New("disk full"))
	tb := Try(func() { panic(fmt.Errorf("job failed: %w", inner)) })

	var caught trycatcherrors.DatabaseError
	tb = CatchAs(tb, func(e trycatcherrors.DatabaseError) { caught = e })

	if !tb.IsHandled() {
		t.Error("Expected handled")
	}
	if caught.Table != "logs" {
		t.Errorf("Expected DatabaseError extracted, got %+v", caught)
	}
}

func TestCatchAs_ExactSemanticsUnchangedForCatch(t *testing.T) {
	inner := trycatcherrors.NewValidationError("f", "m", 7)
	tb := Try(func() { panic(fmt.Errorf("wrapped: %w", inner)) })

	// plain Catch must NOT match through the wrapper (v1 semantics preserved)
	tb = Catch[trycatcherrors.ValidationError](tb, func(e trycatcherrors.ValidationError) {
		t.Error("plain Catch must not penetrate wrappers")
	})
	if tb.IsHandled() {
		t.Error("Expected unhandled")
	}
}

func TestCatchAs_NilSafety(t *testing.T) {
	var nilTb *TryBlock
	out := CatchAs(nilTb, func(e *trycatcherrors.DatabaseError) {})
	if out == nil {
		t.Error("Expected non-nil TryBlock for nil input")
	}

	tb := Try(func() { panic("x") })
	if out := CatchAs[*trycatcherrors.DatabaseError](tb, nil); out != tb {
		t.Error("Expected same TryBlock for nil handler")
	}
}

func TestCatchAsWithResult_WrappedPanic(t *testing.T) {
	inner := trycatcherrors.NewRateLimitError("api", 1, 2, 3)
	tb := TryWithResult(func() string { panic(fmt.Errorf("call failed: %w", inner)) })

	var retryAfter int
	tb = CatchAsWithResult(tb, func(e trycatcherrors.RateLimitError) { retryAfter = e.RetryAfter })

	if !tb.IsHandled() {
		t.Error("Expected handled")
	}
	if retryAfter != 3 {
		t.Errorf("Expected retryAfter 3, got %d", retryAfter)
	}
}

// ============================================
// CanonicalErrorType
// ============================================

func TestCanonicalErrorType(t *testing.T) {
	cases := []struct {
		panicv interface{}
		want   string
	}{
		{trycatcherrors.NewValidationError("f", "m", 1), "ValidationError"},
		{&struct{ X int }{1}, "struct { X int }"},
		{"plain", "string"},
		{42, "int"},
	}
	for i, c := range cases {
		tb := Try(func() { panic(c.panicv) })
		if got := tb.CanonicalErrorType(); got != c.want {
			t.Errorf("case %d: got %q, want %q", i, got, c.want)
		}
	}
	if got := Try(func() {}).CanonicalErrorType(); got != "" {
		t.Errorf("Expected empty for no error, got %q", got)
	}
	var nilTb *TryBlock
	if got := nilTb.CanonicalErrorType(); got != "" {
		t.Errorf("Expected empty for nil receiver, got %q", got)
	}
}

// ============================================
// PanicError direct construction edge cases
// ============================================

func TestPanicError_WithErrorValue(t *testing.T) {
	// PanicError is exported; users may construct it directly with an error value.
	inner := errors.New("inner cause")
	pe := &PanicError{Value: inner}

	// Error() must surface the inner error's message
	if got := pe.Error(); got != "inner cause" {
		t.Errorf("Expected inner message, got %q", got)
	}

	// Unwrap must return the inner error (errors.Is/As reach through)
	if !errors.Is(pe, inner) {
		t.Error("Expected errors.Is to reach inner error via Unwrap")
	}
	var target *PanicError
	if !errors.As(pe, &target) || target != pe {
		t.Error("Expected errors.As to match the PanicError itself")
	}

	// Zero-value PanicError: no value, no stack, safe to use
	var zero *PanicError
	_ = zero
	empty := &PanicError{}
	if empty.Stack() != nil {
		t.Error("Expected nil stack for empty PanicError")
	}
}

func TestPanicError_NonErrorValue(t *testing.T) {
	pe := &PanicError{Value: "plain string"}
	if got := pe.Error(); got != "panic: plain string" {
		t.Errorf("Expected 'panic: plain string', got %q", got)
	}
	if pe.Unwrap() != nil {
		t.Error("Expected nil Unwrap for non-error value")
	}
}

// ============================================
// dispatch edge cases (via Catch/CatchWithResult)
// ============================================

func TestCatchWithResult_AllNilPaths(t *testing.T) {
	// nil TryBlockWithResult + nil handler: must not panic, returns fresh block
	var nilTb *TryBlockWithResult[int]
	out := CatchWithResult[int, string](nilTb, nil)
	if out == nil {
		t.Error("Expected non-nil TryBlockWithResult for nil input")
	}

	// nil handler with existing error: unchanged
	tb := TryWithResult(func() int { panic("e") })
	if out := CatchWithResult[int, string](tb, nil); out != tb {
		t.Error("Expected same TryBlockWithResult for nil handler")
	}
}

// ============================================
// canonicalType edge cases
// ============================================

func TestCanonicalType_NilAndTypedNil(t *testing.T) {
	// typed nil pointer: CanonicalErrorType must strip to the base name
	tb := Try(func() {
		var db *trycatcherrors.DatabaseError
		panic(db)
	})
	if got := tb.CanonicalErrorType(); got != "DatabaseError" {
		t.Errorf("Expected DatabaseError for typed nil pointer, got %q", got)
	}
}

// ============================================
// TryBlockWithResult state query gaps
// ============================================

func TestTryBlockWithResult_GetErrorType(t *testing.T) {
	tb := TryWithResult(func() int { panic(trycatcherrors.NewValidationError("f", "m", 1)) })
	if got := tb.GetErrorType(); got != "errtypes.ValidationError" {
		t.Errorf("Expected 'errtypes.ValidationError', got %q", got)
	}

	tb2 := TryWithResult(func() int { return 42 })
	if got := tb2.GetErrorType(); got != "" {
		t.Errorf("Expected empty for no error, got %q", got)
	}

	var nilTb *TryBlockWithResult[int]
	if got := nilTb.GetErrorType(); got != "" {
		t.Errorf("Expected empty for nil receiver, got %q", got)
	}
}

func TestTryBlockWithResult_CanonicalErrorType(t *testing.T) {
	tb := TryWithResult(func() int { panic(trycatcherrors.NewValidationError("f", "m", 1)) })
	if got := tb.CanonicalErrorType(); got != "ValidationError" {
		t.Errorf("Expected 'ValidationError', got %q", got)
	}

	tb2 := TryWithResult(func() int { return 42 })
	if got := tb2.CanonicalErrorType(); got != "" {
		t.Errorf("Expected empty for no error, got %q", got)
	}

	var nilTb *TryBlockWithResult[int]
	if got := nilTb.CanonicalErrorType(); got != "" {
		t.Errorf("Expected empty for nil receiver, got %q", got)
	}
}

// ============================================
// Finally nil-combination gaps
// ============================================

func TestFinally_NilTryBlock_ExecutesFn(t *testing.T) {
	var ran bool
	var nilTb *TryBlock
	nilTb.Finally(func() { ran = true })
	if !ran {
		t.Error("Expected fn to run for nil TryBlock")
	}
}

func TestTryBlockWithResult_Finally_NilHandlerNilTb(t *testing.T) {
	var nilTb *TryBlockWithResult[int]
	result := nilTb.Finally(nil)
	if result != 0 {
		t.Errorf("Expected zero value, got %d", result)
	}
}

func TestOrElseGet_NilReceiver(t *testing.T) {
	var nilTb *TryBlockWithResult[string]
	if got := nilTb.OrElseGet(func() string { return "default" }); got != "default" {
		t.Errorf("Expected 'default', got %q", got)
	}
	// nil receiver + nil supplier → zero value
	if got := nilTb.OrElseGet(nil); got != "" {
		t.Errorf("Expected zero value for nil supplier, got %q", got)
	}
}

// ============================================
// CatchAsWithResult unmatched path
// ============================================

func TestCatchAsWithResult_NonMatching(t *testing.T) {
	var handlerCalled bool
	tb := TryWithResult(func() int { panic("plain string") })
	tb = CatchAsWithResult(tb, func(e trycatcherrors.DatabaseError) { handlerCalled = true })
	if handlerCalled {
		t.Error("Handler must not be called for non-matching panic")
	}
	if tb.IsHandled() {
		t.Error("Expected unhandled")
	}
}

// ============================================
// Debug-mode branch coverage
// ============================================

func TestDispatch_DebugMismatchBranch(t *testing.T) {
	original := IsDebug()
	defer SetDebug(original)
	SetDebug(true)

	// 开启调试 + 类型不匹配 → debugLog 的 mismatch 分支（含 *new(T) 求值）
	tb := Try(func() { panic(42) })
	tb = Catch[string](tb, func(err string) {})
	if tb.IsHandled() {
		t.Error("Expected unhandled for type mismatch")
	}
}

func TestCatchAs_DebugAndMismatchBranches(t *testing.T) {
	original := IsDebug()
	defer SetDebug(original)
	SetDebug(true)

	// 未匹配 → else 分支（debug 输出 "no %T in error chain"）
	tb := Try(func() { panic("plain") })
	tb = CatchAs(tb, func(e trycatcherrors.DatabaseError) {})
	if tb.IsHandled() {
		t.Error("Expected unhandled")
	}

	// 匹配 → debug 命中分支
	tb2 := Try(func() { panic(trycatcherrors.NewValidationError("f", "m", 1)) })
	tb2 = CatchAs(tb2, func(e trycatcherrors.ValidationError) {})
	if !tb2.IsHandled() {
		t.Error("Expected handled")
	}

	// CatchAsWithResult：nil handler 分支
	var nilTb *TryBlockWithResult[int]
	if out := CatchAsWithResult[int, error](nilTb, nil); out == nil {
		t.Error("Expected non-nil TryBlockWithResult for nil input + nil handler")
	}

	// CatchAsWithResult：匹配时 debug 命中分支
	tb3 := TryWithResult(func() int { panic(trycatcherrors.NewConfigError("k", "v", "r")) })
	tb3 = CatchAsWithResult(tb3, func(e trycatcherrors.ConfigError) {})
	if !tb3.IsHandled() {
		t.Error("Expected handled")
	}
}

// ============================================
// Clause nil-handler branches + asMatch tail
// ============================================

func TestClauses_NilHandlers_Inert(t *testing.T) {
	// On(nil) / OnAs(nil)：返回空子句（run 为 nil），panic 保持未处理
	err := Run(func() { panic("x") },
		On(func(e string) {}),
		OnAs(func(e error) {}),
		On(func(e int) { t.Error("must not run") }),
	)
	if err != nil {
		t.Errorf("Expected handled by non-nil On, got %v", err)
	}
}

func TestClauses_OnAsNilAndAsTail(t *testing.T) {
	// OnAs 不匹配：asMatch 走 v.(E) 兜底并失败（非 error 值 + 目标类型不匹配）
	err := Run(func() { panic(42) },
		OnAs(func(e *trycatcherrors.DatabaseError) { t.Error("must not match") }),
	)
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Errorf("Expected unhandled PanicError, got %v", err)
	}
	if pe.Value != 42 {
		t.Errorf("Expected panic value 42 preserved, got %v", pe.Value)
	}
}

// ============================================
// canonicalType nil-type tail
// ============================================

func TestCanonicalType_UnknownTypeName(t *testing.T) {
	// 匿名结构体没有 Name()，canonicalType 回退 t.String()（非空）
	tb := Try(func() { panic(struct{ X int }{1}) })
	if got := tb.CanonicalErrorType(); got != "struct { X int }" {
		t.Errorf("Expected 'struct { X int }', got %q", got)
	}

	// 切片类型：Name() 同样为空，走 String() 回退
	tb2 := Try(func() { panic([]int{1, 2}) })
	if got := tb2.CanonicalErrorType(); got != "[]int" {
		t.Errorf("Expected '[]int', got %q", got)
	}

	// nil interface 的防御分支（reflect.TypeOf(nil) == nil → %T 兜底）
	if got := canonicalType(nil); got != "<nil>" {
		t.Errorf("Expected '<nil>', got %q", got)
	}
}

func TestCatchAsWithResult_NilHandlerNonNilTb(t *testing.T) {
	// tb 非 nil + handler nil → 原样返回（debug 分支）
	tb := TryWithResult(func() int { panic("e") })
	if out := CatchAsWithResult[int, error](tb, nil); out != tb {
		t.Error("Expected same TryBlockWithResult for nil handler")
	}
}

func TestClauses_OnAsErrorAsFail(t *testing.T) {
	// panic 值是 error 但链上不含目标类型 → asMatch 返回 (target, false)
	sentinel := errors.New("plain sentinel")
	var handlerCalled bool
	err := Run(func() { panic(sentinel) },
		OnAs(func(e *trycatcherrors.DatabaseError) { handlerCalled = true }),
	)
	if handlerCalled {
		t.Error("Handler must not be called")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("Expected sentinel to flow through, got %v", err)
	}
}

func TestClauses_OnNil_OnAsNil(t *testing.T) {
	// On(nil) / OnAs(nil) 返回空子句：不得崩溃，panic 保持未处理
	err := Run(func() { panic("x") },
		On[string](nil),
		OnAs[error](nil),
	)
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Errorf("Expected unhandled PanicError, got %v", err)
	}
}

// ============================================
// Nesting & concurrency
// ============================================

func TestRun_Nested(t *testing.T) {
	var innerRan, outerCaught bool
	err := Run(func() {
		if e := Run(func() { panic("inner") }); e != nil {
			innerRan = true
			panic(e)
		}
	},
		On(func(e *PanicError) { outerCaught = true }),
	)
	if err != nil {
		t.Errorf("Expected nil, got %v", err)
	}
	if !innerRan || !outerCaught {
		t.Errorf("innerRan=%v outerCaught=%v", innerRan, outerCaught)
	}
}

func TestRun_Concurrent(t *testing.T) {
	const goroutines = 10
	const iterations = 100
	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				switch i % 3 {
				case 0:
					_ = Run(func() {})
				case 1:
					_ = Run(func() { panic("x") }, On(func(e string) {}))
				default:
					_ = Run(func() { panic(i) }, Cleanup(func() {}))
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestRun_NilFn_RunsCleanup(t *testing.T) {
	var ran bool
	if err := Run(nil, Cleanup(func() { ran = true })); err != nil {
		t.Fatalf("Run(nil) err = %v", err)
	}
	if !ran {
		t.Fatal("Expected Cleanup to run for a nil fn")
	}
}

func TestRun1_NilFn(t *testing.T) {
	var ran bool
	v, err := Run1[int](nil, Cleanup(func() { ran = true }))
	if v != 0 || err != nil {
		t.Fatalf("Run1(nil) = (%d, %v)", v, err)
	}
	if !ran {
		t.Fatal("Expected Cleanup to run for Run1(nil)")
	}
}

func TestRun_CleanupNil_IsInert(t *testing.T) {
	var ran bool
	err := Run(func() {}, Cleanup(nil), Cleanup(func() { ran = true }))
	if err != nil {
		t.Fatalf("Cleanup(nil) returned %v", err)
	}
	if !ran {
		t.Fatal("Expected the non-nil Cleanup to run")
	}
}

func TestRun_CleanupPanic_RunsSiblingsAndReturns(t *testing.T) {
	var order []string
	err := Run(func() {},
		Cleanup(func() { order = append(order, "a") }),
		Cleanup(func() { order = append(order, "b"); panic("b") }),
		Cleanup(func() { order = append(order, "c") }),
	)
	if err == nil {
		t.Fatal("Expected cleanup panic as an error")
	}
	if len(order) != 3 || order[0] != "c" || order[1] != "b" || order[2] != "a" {
		t.Fatalf("Expected all cleanups LIFO, got %v", order)
	}
	var pe *PanicError
	if !errors.As(err, &pe) || pe.Value != "b" {
		t.Fatalf("Expected PanicError value b, got %v", err)
	}
}

func TestRun_UnhandledAndCleanup_Joined(t *testing.T) {
	sentinel := errors.New("biz")
	cleanupErr := errors.New("cl")
	err := Run(func() { panic(sentinel) },
		Cleanup(func() { panic(cleanupErr) }),
	)
	if !errors.Is(err, sentinel) {
		t.Fatalf("Expected business error preserved, got %v", err)
	}
	if !errors.Is(err, cleanupErr) {
		t.Fatalf("Expected cleanup error joined, got %v", err)
	}
}

func TestRun_HandlerPanic_CarriesCleanup(t *testing.T) {
	sentinel := errors.New("biz")
	cleanupErr := errors.New("cl")
	defer func() {
		r := recover()
		hp, ok := r.(*HandlerPanic)
		if !ok {
			t.Fatalf("Expected *HandlerPanic, got %T (%v)", r, r)
		}
		if hp.Value != "handler" {
			t.Errorf("Value = %v", hp.Value)
		}
		if !errors.Is(hp, sentinel) {
			t.Errorf("Original not reachable via Unwrap: %v", hp)
		}
		if !errors.Is(hp, cleanupErr) {
			t.Errorf("Cleanup not reachable via Unwrap: %v", hp.Cleanup)
		}
	}()

	_ = Run(func() { panic(sentinel) },
		On(func(error) { panic("handler") }),
		Cleanup(func() { panic(cleanupErr) }),
	)
}

func TestRun_OnIs(t *testing.T) {
	sentinel := errors.New("missing")
	other := errors.New("down")

	err := Run(func() { panic(other) }, OnIs(sentinel, func(error) {
		t.Error("must not match a different sentinel")
	}))
	if !errors.Is(err, other) {
		t.Fatalf("Expected other to pass through, got %v", err)
	}

	var branch string
	err = Run(func() { panic(fmt.Errorf("wrap: %w", sentinel)) },
		OnIs(sentinel, func(error) { branch = "is" }),
		OnAs(func(error) { branch = "as" }),
	)
	if err != nil || branch != "is" {
		t.Fatalf("wrapped sentinel: branch=%q err=%v", branch, err)
	}

	branch = ""
	err = Run(func() { panic(fmt.Errorf("wrap: %w", other)) },
		OnIs(sentinel, func(error) { branch = "is" }),
		OnAs(func(error) { branch = "as" }),
	)
	if err != nil || branch != "as" {
		t.Fatalf("other error: branch=%q err=%v", branch, err)
	}

	err = Run(func() { panic(sentinel) }, OnIs(nil, func(error) {}), OnIs(sentinel, nil))
	if !errors.Is(err, sentinel) {
		t.Fatalf("nil OnIs must not consume, got %v", err)
	}
}

func TestRun_MapAs(t *testing.T) {
	translated := errors.New("translated")
	var later bool
	err := Run(func() {
		panic(trycatcherrors.NewDatabaseError("SELECT", "users", errors.New("down")))
	},
		MapAs(func(e trycatcherrors.DatabaseError) error {
			if e.Table != "users" {
				t.Errorf("Table = %s", e.Table)
			}
			return fmt.Errorf("query: %w", translated)
		}),
		Any(func(interface{}) { later = true }),
	)
	if later {
		t.Fatal("Later clauses must not run after MapAs")
	}
	if !errors.Is(err, translated) {
		t.Fatalf("Expected translated error, got %v", err)
	}

	err = Run(func() { panic("nope") },
		Map(func(e string) error { return nil }),
	)
	if err != nil {
		t.Fatalf("nil translation should handle the panic, got %v", err)
	}

	err = Run(func() { panic(42) }, Map[string](nil), MapAs[error](nil))
	var pe *PanicError
	if !errors.As(err, &pe) || pe.Value != 42 {
		t.Fatalf("nil Map must not consume, got %v", err)
	}
}

func TestRun_NearMiss(t *testing.T) {
	err := Run(func() {
		panic(trycatcherrors.NewValidationError("email", "bad", 1001))
	}, OnAs(func(e *trycatcherrors.ValidationError) {}))
	var nm *NearMissError
	if !errors.As(err, &nm) {
		t.Fatalf("Expected *NearMissError, got %T %v", err, err)
	}
	if !strings.Contains(nm.Hint, "*ValidationError") || !strings.Contains(nm.Hint, "ValidationError") {
		t.Fatalf("Hint = %q", nm.Hint)
	}
	var val trycatcherrors.ValidationError
	if !errors.As(err, &val) || val.Field != "email" {
		t.Fatalf("Unwrap should still reach ValidationError, got %v", err)
	}

	err = Run(func() {
		panic(trycatcherrors.NewValidationError("email", "bad", 1001))
	}, OnAs(func(e trycatcherrors.ValidationError) {}))
	if errors.As(err, &nm) {
		t.Fatal("Exact value match must not produce NearMissError")
	}

	err = Run(func() { panic("plain") }, On(func(int) {}))
	if errors.As(err, &nm) {
		t.Fatalf("Unrelated types must not produce NearMissError, got %v", err)
	}
}

func TestRun_NearMiss_AnyLogsWhenDebug(t *testing.T) {
	prev := IsDebug()
	defer SetDebug(prev)
	defer SetDebugOutput(nil)

	var buf bytes.Buffer
	SetDebugOutput(&buf)
	SetDebug(true)
	err := Run(func() {
		panic(trycatcherrors.NewValidationError("email", "bad", 1001))
	},
		OnAs(func(e *trycatcherrors.ValidationError) { t.Error("must not match") }),
		Any(func(interface{}) {}),
	)
	if err != nil {
		t.Fatalf("Any should handle, got %v", err)
	}
	if !strings.Contains(buf.String(), "ValidationError") {
		t.Fatalf("Expected near-miss debug log, got %q", buf.String())
	}

	buf.Reset()
	SetDebug(false)
	err = Run(func() {
		panic(trycatcherrors.NewValidationError("email", "bad", 1001))
	},
		OnAs(func(e *trycatcherrors.ValidationError) {}),
		Any(func(interface{}) {}),
	)
	if err != nil {
		t.Fatalf("Any should handle with debug off, got %v", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("Debug off should not log, got %q", buf.String())
	}
}

func TestHandlerPanic_ErrorAndUnwrap(t *testing.T) {
	orig := errors.New("orig")
	cl := errors.New("cl")
	cases := []struct {
		name      string
		hp        *HandlerPanic
		wantText  string
		wantOrig  bool
		wantClean bool
		unwrapNil bool
		sameAs    error
	}{
		{
			name:      "both",
			hp:        &HandlerPanic{Value: "v", Original: orig, Cleanup: cl},
			wantText:  "handler panic: v (while handling orig; cleanup also failed: cl)",
			wantOrig:  true,
			wantClean: true,
		},
		{
			name:     "original only",
			hp:       &HandlerPanic{Value: "v", Original: orig},
			wantText: "handler panic: v (while handling orig)",
			wantOrig: true,
			sameAs:   orig,
		},
		{
			name:      "cleanup only",
			hp:        &HandlerPanic{Value: "v", Original: "plain", Cleanup: cl},
			wantText:  "handler panic: v (while handling plain; cleanup also failed: cl)",
			wantClean: true,
			sameAs:    cl,
		},
		{
			name:      "neither",
			hp:        &HandlerPanic{Value: "v", Original: "plain"},
			wantText:  "handler panic: v (while handling plain)",
			unwrapNil: true,
		},
		{
			name:      "nil fields",
			hp:        &HandlerPanic{Value: "v"},
			wantText:  "handler panic: v (while handling <nil>)",
			unwrapNil: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.hp.Error() != tc.wantText {
				t.Fatalf("Error() = %q", tc.hp.Error())
			}
			got := tc.hp.Unwrap()
			if tc.unwrapNil {
				if got != nil {
					t.Fatalf("Unwrap() = %v", got)
				}
				return
			}
			if tc.sameAs != nil && got != tc.sameAs {
				t.Fatalf("Unwrap() = %v, want the same error", got)
			}
			if errors.Is(got, orig) != tc.wantOrig {
				t.Fatalf("orig reachable = %v", errors.Is(got, orig))
			}
			if errors.Is(got, cl) != tc.wantClean {
				t.Fatalf("cleanup reachable = %v", errors.Is(got, cl))
			}
		})
	}
}

func TestRun_HandlerPanic_UnwrapBranches(t *testing.T) {
	orig := errors.New("orig")
	func() {
		defer func() {
			hp, ok := recover().(*HandlerPanic)
			if !ok {
				t.Fatalf("Expected *HandlerPanic, got %T", hp)
			}
			if hp.Unwrap() != orig {
				t.Fatalf("Unwrap() = %v", hp.Unwrap())
			}
			if !strings.Contains(hp.Error(), "boom") || !strings.Contains(hp.Error(), "orig") {
				t.Fatalf("Error() = %q", hp.Error())
			}
		}()
		Run(func() { panic(orig) }, On(func(error) { panic("boom") }))
	}()

	cl := errors.New("cl")
	func() {
		defer func() {
			hp, ok := recover().(*HandlerPanic)
			if !ok {
				t.Fatalf("Expected *HandlerPanic, got %T", hp)
			}
			if _, isErr := hp.Original.(error); isErr {
				t.Fatalf("Original = %T, want a non-error", hp.Original)
			}
			if !errors.Is(hp, cl) || !errors.Is(hp.Unwrap(), cl) {
				t.Fatalf("Unwrap() = %v", hp.Unwrap())
			}
		}()
		Run(func() { panic("plain") },
			On(func(string) { panic("boom") }),
			Cleanup(func() { panic(cl) }),
		)
	}()
}

func TestNearMissError_Error(t *testing.T) {
	inner := errors.New("inner")
	e := &NearMissError{Err: inner, Hint: "OnAs[*T] did not match T"}
	if e.Error() != "inner: OnAs[*T] did not match T" {
		t.Fatalf("Error() = %q", e.Error())
	}
	if e.Unwrap() != inner {
		t.Fatalf("Unwrap() = %v", e.Unwrap())
	}
	if (&NearMissError{Hint: "only"}).Error() != "only" {
		t.Fatal("nil Err should return the hint alone")
	}
	if (&NearMissError{}).Error() != "" {
		t.Fatal("empty NearMissError should format as an empty string")
	}
}

func TestRun_NearMiss_PointerPanicValueClause(t *testing.T) {
	e := trycatcherrors.NewValidationError("email", "bad", 1001)
	err := Run(func() { panic(&e) }, OnAs(func(trycatcherrors.ValidationError) {
		t.Error("value clause must not match a pointer panic")
	}))
	var nm *NearMissError
	if !errors.As(err, &nm) {
		t.Fatalf("Expected *NearMissError, got %T %v", err, err)
	}
	if !strings.Contains(nm.Hint, "OnAs[ValidationError]") || !strings.Contains(nm.Hint, "*ValidationError") {
		t.Fatalf("Hint = %q", nm.Hint)
	}
	if !strings.Contains(err.Error(), nm.Hint) {
		t.Fatalf("Error() = %q", err.Error())
	}
	var got *trycatcherrors.ValidationError
	if !errors.As(err, &got) || got.Field != "email" {
		t.Fatalf("Unwrap should reach the pointer error, got %v", err)
	}
}

func TestRun_AnonymousStructClause(t *testing.T) {
	var got int
	err := Run(func() { panic(struct{ X int }{X: 7}) },
		On(func(v struct{ X int }) { got = v.X }),
	)
	if err != nil || got != 7 {
		t.Fatalf("got %d, err %v", got, err)
	}

	err = Run(func() { panic(&struct{ X int }{X: 1}) },
		On(func(struct{ X int }) {}),
	)
	var nm *NearMissError
	if !errors.As(err, &nm) {
		t.Fatalf("Expected *NearMissError, got %T %v", err, err)
	}
	if !strings.Contains(nm.Error(), "struct { X int }") || !strings.Contains(nm.Hint, "*struct { X int }") {
		t.Fatalf("Error() = %q hint %q", nm.Error(), nm.Hint)
	}
}

func TestRun_MapExact(t *testing.T) {
	sentinel := errors.New("root")
	var later bool
	err := Run(func() { panic(sentinel) },
		Map(func(e error) error { return fmt.Errorf("mapped: %w", e) }),
		Any(func(interface{}) { later = true }),
	)
	if later {
		t.Fatal("Later clauses must not run after Map")
	}
	if !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "mapped:") {
		t.Fatalf("Expected mapped error, got %v", err)
	}

	err = Run(func() { panic(1) }, Map(func(string) error {
		t.Error("Map[string] must not match int")
		return nil
	}))
	var pe *PanicError
	if !errors.As(err, &pe) || pe.Value != 1 {
		t.Fatalf("Expected unhandled 1, got %v", err)
	}

	err = Run(func() {
		panic(trycatcherrors.NewValidationError("email", "bad", 1001))
	}, MapAs(func(trycatcherrors.ValidationError) error { return nil }))
	if err != nil {
		t.Fatalf("nil MapAs return should handle the panic, got %v", err)
	}
}

func TestRun_MapAndCleanupPanic_Joined(t *testing.T) {
	mapped := errors.New("mapped")
	cl := errors.New("cl")
	err := Run(func() { panic("x") },
		Map(func(string) error { return mapped }),
		Cleanup(func() { panic(cl) }),
	)
	if !errors.Is(err, mapped) || !errors.Is(err, cl) {
		t.Fatalf("Expected both errors, got %v", err)
	}
}

func TestRun_OnIs_NonErrorFallsThrough(t *testing.T) {
	var got interface{}
	err := Run(func() { panic(7) },
		OnIs(errors.New("sentinel"), func(error) { t.Error("OnIs matched a non-error panic") }),
		Any(func(v interface{}) { got = v }),
	)
	if err != nil || got != 7 {
		t.Fatalf("got %v err %v", got, err)
	}
}

func TestRun_CleanupPanics_AllJoined(t *testing.T) {
	a := errors.New("a")
	b := errors.New("b")
	err := Run(func() {},
		Cleanup(func() { panic(a) }),
		Cleanup(func() { panic(b) }),
	)
	if !errors.Is(err, a) || !errors.Is(err, b) {
		t.Fatalf("Expected both cleanup errors, got %v", err)
	}
}

func TestRun1_MapAndCleanupPanic(t *testing.T) {
	v, err := Run1(func() int {
		panic(errors.New("x"))
	}, Map(func(e error) error { return e }))
	if v != 0 || err == nil {
		t.Fatalf("translated error: (%d, %v)", v, err)
	}

	v, err = Run1(func() int {
		panic("skip")
	}, Map(func(string) error { return nil }))
	if v != 0 || err != nil {
		t.Fatalf("handled panic before return: (%d, %v)", v, err)
	}

	cl := errors.New("cl")
	v, err = Run1(func() int { return 42 }, Cleanup(func() { panic(cl) }))
	if v != 0 || !errors.Is(err, cl) {
		t.Fatalf("cleanup panic should discard the result: (%d, %v)", v, err)
	}

	orig := errors.New("orig")
	defer func() {
		hp, ok := recover().(*HandlerPanic)
		if !ok {
			t.Fatalf("Expected *HandlerPanic from Run1, got %T", hp)
		}
		if hp.Value != "boom" || hp.Unwrap() != orig {
			t.Fatalf("Value %v Unwrap %v", hp.Value, hp.Unwrap())
		}
	}()
	_, _ = Run1(func() int { panic(orig) }, On(func(error) { panic("boom") }))
}

// ============================================
// v2.3: NearMiss tree walk, MapIs, HandlerPanic.Stack
// ============================================

// Same short name as errtypes.ValidationError, defined in a different package
// to verify nearMissHint does not false-positive across packages.
type ValidationError struct{}

func (ValidationError) Error() string { return "local validation" }

type cyclicUnwrapError struct {
	next error
}

func (e *cyclicUnwrapError) Error() string { return "cyclic" }
func (e *cyclicUnwrapError) Unwrap() error { return e.next }

func TestRun_NearMiss_WrappedChain(t *testing.T) {
	valErr := trycatcherrors.NewValidationError("email", "bad", 1001)
	wrapped := fmt.Errorf("request invalid: %w", valErr)

	// OnAs[*ValidationError] against %w-wrapped value ValidationError must produce NearMissError
	err := Run(func() { panic(wrapped) },
		OnAs(func(*trycatcherrors.ValidationError) { t.Error("pointer clause must not match value") }),
	)
	var nm *NearMissError
	if !errors.As(err, &nm) {
		t.Fatalf("Expected *NearMissError for wrapped chain, got %T %v", err, err)
	}
	if !strings.Contains(nm.Hint, "OnAs[*ValidationError]") || !strings.Contains(nm.Hint, "ValidationError") {
		t.Fatalf("Unexpected Hint: %q", nm.Hint)
	}
	var got trycatcherrors.ValidationError
	if !errors.As(err, &got) || got.Code != 1001 {
		t.Fatalf("Unwrap should still reach wrapped ValidationError, got %v", err)
	}

	// errors.Join multi-unwrap tree with MapAs
	joined := errors.Join(errors.New("first"), valErr)
	err = Run(func() { panic(joined) },
		MapAs(func(*trycatcherrors.ValidationError) error { return nil }),
	)
	if !errors.As(err, &nm) {
		t.Fatalf("Expected *NearMissError for errors.Join tree, got %T %v", err, err)
	}

	// On (exact assertion) must NOT inspect inside %w wrapper for near-miss hints
	err = Run(func() { panic(wrapped) },
		On(func(trycatcherrors.ValidationError) { t.Error("exact On must not match wrapped error") }),
	)
	if errors.As(err, &nm) {
		t.Fatalf("Exact On must not report near-miss for wrapped inner error, got %v", err)
	}
}

func TestRun_NearMiss_CrossPackageSameName(t *testing.T) {
	// Panicking with &gotrycatch.ValidationError must NOT trigger near-miss
	// against OnAs[errtypes.ValidationError] even though both short names are "ValidationError".
	err := Run(func() { panic(&ValidationError{}) },
		OnAs(func(trycatcherrors.ValidationError) { t.Error("different package type must not match") }),
	)
	var nm *NearMissError
	if errors.As(err, &nm) {
		t.Fatalf("Cross-package same-name type must not produce NearMissError, got %v", err)
	}
}

func TestRun_NearMiss_DoublePointerAndNilSafety(t *testing.T) {
	v := trycatcherrors.NewValidationError("f", "m", 1)
	p := &v
	err := Run(func() { panic(&p) },
		On(func(*trycatcherrors.ValidationError) {}),
	)
	var nm *NearMissError
	if !errors.As(err, &nm) {
		t.Fatalf("Expected *NearMissError for **T vs *T, got %T %v", err, err)
	}
	if !strings.Contains(nm.Hint, "*ValidationError") || !strings.Contains(nm.Hint, "**ValidationError") {
		t.Fatalf("Expected pointer depths in hint, got %q", nm.Hint)
	}

	// Cyclic Unwrap must terminate cleanly inside nearMissHint/walkErrorTypes without hanging.
	// (Note: stdlib errors.As itself does not cycle-check, so invoke nearMissHint directly.)
	c1 := &cyclicUnwrapError{}
	c2 := &cyclicUnwrapError{next: c1}
	c1.next = c2
	if got := nearMissHint(c1, []Clause{OnAs(func(trycatcherrors.ValidationError) {})}); got != "" {
		t.Fatalf("Expected empty nearMissHint for cyclic error, got %q", got)
	}

	// Typed nil pointer panic must not dereference inside walkErrorTypes
	var nilPtr *cyclicUnwrapError
	if got := nearMissHint(nilPtr, []Clause{OnAs(func(trycatcherrors.ValidationError) {})}); got != "" {
		t.Fatalf("Expected empty nearMissHint for typed nil pointer, got %q", got)
	}
	err = Run(func() { panic(nilPtr) },
		On(func(trycatcherrors.ValidationError) {}),
	)
	if err == nil {
		t.Fatal("Expected non-nil error for typed nil panic")
	}

	// Helper boundary cases
	if s := shortTypeName(nil); s != "<nil>" {
		t.Fatalf("shortTypeName(nil) = %q", s)
	}
	if s := formatType(reflect.TypeOf(0), 0); s != "int" {
		t.Fatalf("formatType(int, 0) = %q", s)
	}
}

func TestRun_MapIs(t *testing.T) {
	notFound := errors.New("not found")
	mapped := errors.New("mapped missing")
	other := errors.New("other")

	var laterCalled bool
	err := Run(func() { panic(fmt.Errorf("load: %w", notFound)) },
		MapIs(notFound, func(e error) error {
			return fmt.Errorf("%w: %v", mapped, e)
		}),
		Any(func(interface{}) { laterCalled = true }),
	)
	if laterCalled {
		t.Fatal("Later clauses must not run after MapIs")
	}
	if !errors.Is(err, mapped) {
		t.Fatalf("Expected mapped error, got %v", err)
	}

	// Nil return marks panic handled
	err = Run(func() { panic(notFound) },
		MapIs(notFound, func(error) error { return nil }),
	)
	if err != nil {
		t.Fatalf("nil return from MapIs should mark handled, got %v", err)
	}

	// Different sentinel falls through
	err = Run(func() { panic(other) },
		MapIs(notFound, func(error) error { t.Error("must not match"); return nil }),
	)
	if !errors.Is(err, other) {
		t.Fatalf("Expected other to pass through, got %v", err)
	}

	// Non-error falls through
	err = Run(func() { panic(42) },
		MapIs(notFound, func(error) error { t.Error("must not match int"); return nil }),
	)
	var pe *PanicError
	if !errors.As(err, &pe) || pe.Value != 42 {
		t.Fatalf("Expected *PanicError(42), got %v", err)
	}

	// Nil target / nil handler are inert
	err = Run(func() { panic(notFound) },
		MapIs(nil, func(error) error { return mapped }),
		MapIs(notFound, nil),
	)
	if !errors.Is(err, notFound) {
		t.Fatalf("inert MapIs must not consume, got %v", err)
	}
}

func TestRun_HandlerPanic_Stack(t *testing.T) {
	if (&HandlerPanic{}).Stack() != nil {
		t.Fatal("zero-value HandlerPanic should return nil Stack")
	}

	defer func() {
		r := recover()
		hp, ok := r.(*HandlerPanic)
		if !ok {
			t.Fatalf("Expected *HandlerPanic, got %T (%v)", r, r)
		}
		stack := hp.Stack()
		if len(stack) == 0 {
			t.Fatal("Expected non-empty Stack on HandlerPanic")
		}
		if !strings.Contains(stack[0], "TestRun_HandlerPanic_Stack") {
			t.Fatalf("Expected top stack frame in TestRun_HandlerPanic_Stack, got %q (all: %v)", stack[0], stack)
		}
	}()

	_ = Run(func() { panic("biz") },
		On(func(string) { panic("handler blew up") }),
	)
}
