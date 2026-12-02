package gotrycatch

import (
	"errors"
	"fmt"
	"testing"

	"github.com/linkerlin/gotrycatch/v2/errtypes"
)

func FuzzNearMissError(f *testing.F) {
	f.Add("field", "msg", int(1001), uint8(3), true)
	f.Add("", "", int(0), uint8(0), false)

	f.Fuzz(func(t *testing.T, field, msg string, code int, wrapDepth uint8, usePtr bool) {
		depth := int(wrapDepth % 8)
		val := errtypes.NewValidationError(field, msg, code)
		var curr error = val
		if usePtr {
			curr = &val
		}
		for i := 0; i < depth; i++ {
			if i%2 == 0 {
				curr = fmt.Errorf("wrap-%d: %w", i, curr)
			} else {
				curr = errors.Join(errors.New(field), curr)
			}
		}

		// Must never panic inside nearMissHint or Run dispatch regardless of clause combos
		err := Run(func() { panic(curr) },
			OnAs(func(errtypes.ValidationError) {}),
			MapAs(func(*errtypes.DatabaseError) error { return nil }),
		)
		if !usePtr && err != nil {
			t.Fatalf("value ValidationError wrapped in tree should be caught by OnAs, got %v", err)
		}
		if usePtr {
			var nm *NearMissError
			if !errors.As(err, &nm) {
				t.Fatalf("pointer ValidationError with value OnAs should return NearMissError, got %v", err)
			}
		}
	})
}
