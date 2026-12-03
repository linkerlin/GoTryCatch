// Package gotrycatch provides a generic, type-safe panic recovery and
// exception-style control flow mechanism for Go.
//
// The recommended entry point is Run (and Run1 for value-returning functions).
// Unhandled panics are returned as an error so failures flow through idiomatic
// `if err != nil` handling without silently swallowing panics:
//
//	err := gotrycatch.Run(func() {
//		query(ctx)
//	},
//		gotrycatch.OnIs(os.ErrNotExist, func(error) {
//			useDefault()
//		}),
//		gotrycatch.OnAs(func(e errtypes.DatabaseError) {
//			retry(e)
//		}),
//		gotrycatch.MapAs(func(e errtypes.RateLimitError) error {
//			return fmt.Errorf("rate limited: %w", e)
//		}),
//		gotrycatch.Cleanup(func() {
//			conn.Close()
//		}),
//	)
//	if err != nil {
//		return fmt.Errorf("operation failed: %w", err)
//	}
//
// The classic chain is a full chain in v3: Go 1.27 generic methods let Catch
// and CatchAs infer the error type from the handler, so no type arguments are
// needed:
//
//	gotrycatch.Try(func() { work() }).
//		CatchAs(func(e errtypes.ValidationError) { report(e) }).
//		CatchAny(func(v any) { log(v) }).
//		Finally(cleanup)
//
// TryWithResult adds Then/ThenErr for value transformation and Recover/RecoverAs
// for producing a replacement value. Policy packages a reusable clause set;
// Scope keeps debug switches and cleanups local to a request or test.
// See Try, TryWithResult, Policy and Scope.
package gotrycatch
