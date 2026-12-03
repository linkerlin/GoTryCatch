package gotrycatch_test

import (
	"errors"
	"fmt"
	"os"

	"github.com/linkerlin/gotrycatch/v3"
	"github.com/linkerlin/gotrycatch/v3/errtypes"
)

func ExampleRun() {
	err := gotrycatch.Run(func() {
		gotrycatch.Throw(errtypes.NewValidationError("email", "invalid", 1001))
	},
		gotrycatch.OnAs(func(e errtypes.ValidationError) {
			fmt.Printf("caught validation %d on %s\n", e.Code, e.Field)
		}),
		gotrycatch.Cleanup(func() {
			fmt.Println("cleanup")
		}),
	)
	fmt.Println("err:", err)
	// Output:
	// caught validation 1001 on email
	// cleanup
	// err: <nil>
}

func ExampleRun1() {
	v, err := gotrycatch.Run1(func() int {
		return 42
	})
	fmt.Println(v, err)
	// Output:
	// 42 <nil>
}

func ExampleOnIs() {
	err := gotrycatch.Run(func() {
		panic(fmt.Errorf("open config: %w", os.ErrNotExist))
	},
		gotrycatch.OnIs(os.ErrNotExist, func(error) {
			fmt.Println("using default config")
		}),
	)
	fmt.Println("err:", err)
	// Output:
	// using default config
	// err: <nil>
}

func ExampleMapAs() {
	err := gotrycatch.Run(func() {
		gotrycatch.Throw(errtypes.NewDatabaseError("SELECT", "users", errors.New("timeout")))
	},
		gotrycatch.MapAs(func(e errtypes.DatabaseError) error {
			return fmt.Errorf("load user: %s on %s", e.Operation, e.Table)
		}),
	)
	fmt.Println(err)
	// Output:
	// load user: SELECT on users
}

func ExampleMapIs() {
	err := gotrycatch.Run(func() {
		panic(fmt.Errorf("read file: %w", os.ErrNotExist))
	},
		gotrycatch.MapIs(os.ErrNotExist, func(error) error {
			return errors.New("missing required file")
		}),
	)
	fmt.Println(err)
	// Output:
	// missing required file
}

func ExampleTryBlock_CatchAs() {
	tb := gotrycatch.Try(func() {
		panic(fmt.Errorf("save: %w", errtypes.NewBusinessLogicError("quota", "exceeded")))
	})
	tb = tb.CatchAs(func(e errtypes.BusinessLogicError) {
		fmt.Println("rule:", e.Rule)
	})
	tb.Finally(func() {
		fmt.Println("done")
	})
	// Output:
	// rule: quota
	// done
}

func ExampleTryBlockWithResult_Result() {
	v, err := gotrycatch.TryWithResult(func() int {
		panic("boom")
	}).Result()
	fmt.Println(v, err)
	// Output:
	// 0 panic: boom
}

func ExampleTryBlockWithResult_Then() {
	label, err := gotrycatch.TryWithResult(func() []byte { return []byte("abcd") }).
		Then(func(raw []byte) int { return len(raw) }).
		Then(func(n int) string { return fmt.Sprintf("len=%d", n) }).
		Result()
	fmt.Println(label, err)
	// Output:
	// len=4 <nil>
}

func ExampleTryBlockWithResult_RecoverAs() {
	name, err := gotrycatch.TryWithResult(func() string {
		panic(fmt.Errorf("load: %w", errtypes.NewConfigError("name", "", "missing")))
	}).RecoverAs(func(e errtypes.ConfigError) string { return "guest" }).Result()
	fmt.Println(name, err)
	// Output:
	// guest <nil>
}

func ExampleTryBlock_ErrorAs() {
	tb := gotrycatch.Try(func() {
		panic(fmt.Errorf("save: %w", errtypes.NewValidationError("email", "invalid", 1001)))
	})
	ve, ok := tb.ErrorAs[errtypes.ValidationError]()
	fmt.Println(ve.Field, ve.Code, ok)
	// Output:
	// email 1001 true
}

func ExamplePolicy_Run1() {
	api := gotrycatch.NewPolicy().
		MapAs(func(e errtypes.ValidationError) error {
			return fmt.Errorf("400: code=%d field=%s", e.Code, e.Field)
		})

	_, err := api.Run1(func() int {
		panic(errtypes.NewValidationError("id", "required", 2001))
	})
	fmt.Println(err)
	// Output:
	// 400: code=2001 field=id
}

func ExampleScope_Run1() {
	scope := gotrycatch.NewScope(
		gotrycatch.WithDebug(false),
		gotrycatch.WithCleanup(func() { fmt.Println("scope cleanup") }),
	)
	v, err := scope.Run1(func() int { return 7 })
	fmt.Println(v, err)
	// Output:
	// scope cleanup
	// 7 <nil>
}

func ExampleMust() {
	parse := func() (int, error) { return 7, nil }
	v, err := gotrycatch.Run1(func() int {
		return gotrycatch.Must(parse())
	})
	fmt.Println(v, err)
	// Output:
	// 7 <nil>
}

func ExampleMustMsg() {
	fail := func() (int, error) { return 0, errors.New("eof") }
	_, err := gotrycatch.Run1(func() int {
		v, err := fail()
		return gotrycatch.MustMsg(v, err, "read config")
	})
	fmt.Println(err)
	// Output:
	// read config: eof
}
