package gotrycatch_test

import (
	"errors"
	"fmt"
	"os"

	"github.com/linkerlin/gotrycatch/v2"
	"github.com/linkerlin/gotrycatch/v2/errtypes"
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

func ExampleCatchAs() {
	tb := gotrycatch.Try(func() {
		panic(fmt.Errorf("save: %w", errtypes.NewBusinessLogicError("quota", "exceeded")))
	})
	tb = gotrycatch.CatchAs(tb, func(e errtypes.BusinessLogicError) {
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
