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
// The classic Try/Catch/Finally and TryWithResult chains remain supported.
// See Try and TryWithResult.
package gotrycatch
