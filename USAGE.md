# GoTryCatch 使用示例

## 快速开始（单语句入口：Run）

```go
package main

import (
    "fmt"

    "github.com/linkerlin/gotrycatch/v3"
    "github.com/linkerlin/gotrycatch/v3/errtypes"
)

func main() {
    // 一次调用：fn + 处理子句；未处理的 panic 以 error 返回
    err := gotrycatch.Run(func() {
        gotrycatch.Throw(errtypes.NewValidationError("email", "invalid format", 1001))
    },
        gotrycatch.OnAs(func(e errtypes.ValidationError) {
            fmt.Printf("Validation error: %s (field: %s, code: %d)\n", e.Message, e.Field, e.Code)
        }),
        gotrycatch.Cleanup(func() { fmt.Println("Cleanup done") }),
    )
    if err != nil {
        fmt.Println("unhandled:", err)
    }
}
```

`Run` 的三个保证：
- 未处理的 panic 一定以 `error` 返回——不可能静默吞错
- `Cleanup` 总是执行（LIFO），handler panic 也不会跳过
- 子句按声明顺序匹配，第一个命中者处理

## 穿透包装：OnAs

```go
// 业务代码用 %w 包装（Go 惯用）
err := fmt.Errorf("query failed: %w", errtypes.NewDatabaseError("SELECT", "users", cause))

// OnAs 能穿透包装链命中底层类型（errors.As 语义）
gotrycatch.Run(func() { throwIt() },
    gotrycatch.OnAs(func(e errtypes.DatabaseError) { retry() }),
)
```

值/指针形态各自匹配：`panic(NewDatabaseError(...))`（值）配 `OnAs(func(e DatabaseError))`；`panic(&dbErr)`（指针）配 `OnAs(func(e *DatabaseError))`。

## Run1 - 带返回值

```go
v, err := gotrycatch.Run1(func() int {
    return computeValue()
},
    gotrycatch.OnAs(func(e errtypes.RateLimitError) { wait(e.RetryAfter) }),
)
if err != nil {
    // v 是零值
}
```

## 哨兵与错误翻译：OnIs / Map / MapAs / MapIs

```go
err := gotrycatch.Run(func() { open(path) },
    // OnIs 只消费匹配的目标哨兵，不吞其他 error
    gotrycatch.OnIs(os.ErrNotExist, func(error) { useDefault() }),
    // MapIs 把命中的哨兵翻译为返回的 error
    gotrycatch.MapIs(os.ErrPermission, func(err error) error {
        return fmt.Errorf("access denied: %w", err)
    }),
    // MapAs 穿透 %w 包装链并翻译返回值（返回 nil 表示已处理）
    gotrycatch.MapAs(func(e errtypes.DatabaseError) error {
        return fmt.Errorf("query %s: %w", e.Table, e)
    }),
    // Map 按精确类型翻译返回值
    gotrycatch.Map(func(msg string) error {
        return fmt.Errorf("unexpected string panic: %s", msg)
    }),
)
```

## 排障：NearMissError 与 HandlerPanic

- **值/指针近失配（`NearMissError`）**：`OnAs` / `MapAs` 穿透 `%w` 与 `errors.Join` 检查，当同类型仅差指针层数且最终未被处理时，`Run` 返回 `*gotrycatch.NearMissError`（`Unwrap()` 仍是原错误）。
- **handler 二次 panic（`HandlerPanic`）**：处理函数自身 panic 时，所有 `Cleanup` 仍照常执行，随后向外传播 `*gotrycatch.HandlerPanic`，携带 `Value`、`Original`、`Cleanup` 与 `Stack()`。

```go
defer func() {
    if hp, ok := recover().(*gotrycatch.HandlerPanic); ok {
        fmt.Println("handler panicked:", hp.Value, "while handling:", hp.Original)
        fmt.Println("stack:", hp.Stack())
    }
}()
```

## 经典链式 API（v3 泛型方法）

```go
// 一路点到底：错误类型从 handler 推导，无需类型实参
gotrycatch.Try(func() {
    gotrycatch.Throw(errtypes.NewValidationError("email", "invalid format", 1001))
}).Catch(func(err errtypes.ValidationError) {
    fmt.Printf("Validation error: %s (field: %s, code: %d)\n", err.Message, err.Field, err.Code)
}).CatchAs(func(err errtypes.DatabaseError) {
    // errors.As 语义：穿透 %w 包装
}).CatchAny(func(v interface{}) {
    fmt.Println("Unexpected:", v)
}).Finally(func() {
    fmt.Println("Cleanup done")
})
```

### 结果管道：Then / Recover

```go
name, err := gotrycatch.TryWithResult(func() []byte { return mustRead(path) }).
    Then(func(raw []byte) User { return mustParseUser(raw) }).
    Then(func(u User) string { return u.DisplayName }).
    RecoverAs(func(e errtypes.ConfigError) string { return "guest" }).
    Result()
```

`Then` 在未处理 panic 时短路；`Recover` / `RecoverAs` 产生替代值并把错误标记为已处理。

### 一行提取类型化错误

```go
tb := gotrycatch.Try(func() { load() })
if ve, ok := tb.ErrorAs[errtypes.ValidationError](); ok {
    fmt.Println(ve.Field, ve.Code)
}
if v, ok := tb.ValueAs[string](); ok {
    fmt.Println("string panic:", v)
}
```

## 可复用策略：Policy

```go
var apiPolicy = gotrycatch.NewPolicy().
    MapAs(func(e errtypes.ValidationError) error { return httpErr(400, e) }).
    MapAs(func(e errtypes.AuthError) error { return httpErr(401, e) }).
    MapAs(func(e errtypes.RateLimitError) error { return httpErr(429, e) })

user, err := apiPolicy.Run1(func() User { return loadUser(id) })
```

## 请求级诊断：Scope

```go
scope := gotrycatch.NewScope(
    gotrycatch.WithDebug(true),
    gotrycatch.WithLogger(reqLogger), // *slog.Logger
    gotrycatch.WithCleanup(func() { releaseRequestResources() }),
)

res, err := scope.Run1(func() Order {
    cfg := scope.Must(loadConfig())
    return buildOrder(cfg)
})
```

`Scope` 不会改动进程级 `SetDebug`，并行测试和按请求诊断互不影响。

## panic 到 error 的桥接

```go
// 经典链式也可以桥回惯用 error 世界
if err := gotrycatch.Try(func() { risky() }).Err(); err != nil {
    return fmt.Errorf("risky failed: %w", err)
}

// errors.Is/As 直接可用（error 型 panic 原样直通；其他值包装为 *PanicError）
var dbErr errtypes.DatabaseError
if errors.As(gotrycatch.Try(func() { panic(innerErr) }).Err(), &dbErr) {
    // ...
}
```

## TryWithResult - 带返回值

```go
tb := gotrycatch.TryWithResult(func() int {
    return computeValue()
})

// 成功回调
tb.OnSuccess(func(result int) {
    fmt.Println("Result:", result)
})

// 错误时取默认值（丢弃未处理 panic）
result := gotrycatch.TryWithResult(func() int {
    panic("boom")
}).OrElse(0)

result2 := gotrycatch.TryWithResult(func() int {
    panic("boom")
}).OrElseGet(func() int { return computeDefault() })

// 需要保留未处理错误时使用 Result()
v, err := gotrycatch.TryWithResult(func() int {
    panic("boom")
}).Result()
```

## 多种异常类型处理

```go
gotrycatch.Try(func() {
    validateUser("", "test@example.com", 25)
    accessDatabase("delete_all")
}).Catch(func(err errtypes.ValidationError) {
    fmt.Printf("Validation: %s\n", err.Message)
}).Catch(func(err errtypes.DatabaseError) {
    fmt.Printf("Database: %s on %s\n", err.Operation, err.Table)
}).CatchAny(func(v interface{}) {
    fmt.Printf("Unexpected: %v\n", v)
})
```

## 状态查询

```go
tb := gotrycatch.Try(func() { panic("err") })

tb.HasError()                // true - 是否有错误
tb.GetError()                // "err" - 原始 panic 值
tb.Err()                     // *gotrycatch.PanicError - 桥接为 error
tb.GetErrorType()            // "string" - 类型名
tb.CanonicalErrorType()      // "string" - 去指针短类型名（Agent 友好）
tb.IsHandled()               // false - 是否已处理
tb.String()                  // 友好字符串
```

## 调试模式

```go
gotrycatch.SetDebug(true)            // 开启后输出类型匹配与近失配日志（进程级）
gotrycatch.SetDebugOutput(os.Stderr) // 自定义调试日志输出；nil 恢复 stderr
gotrycatch.IsDebug()                 // 查询状态
```

## 结构化错误输出（ToMap / ToJSON / MarshalJSON / slog）

```go
err := errtypes.NewDatabaseError("SELECT", "users", cause)
m := err.ToMap()             // map[string]interface{}
j, _ := err.ToJSON()         // {"type":"DatabaseError",...}
j2, _ := json.Marshal(err)   // MarshalJSON 与 ToJSON 输出一致，cause 为字符串而非 {}
slog.Error("db failed", "err", err) // 实现 slog.LogValuer，零依赖结构化输出
_ = m
_ = j
_ = j2
_ = err.Stack                // []string - 调用堆栈（含 File/Line/Function/Timestamp）
```

> 安全提示：`ConfigError` 的 `Value` 字段会进入 `Error()`、`ToJSON()` 与 `slog` 日志；遇到密码/密钥/Token 时请先脱敏（如传入 `"***"`）。`NetworkError`、`ConfigError`、`AuthError` 支持 `.WithCause(err)` 附加底层错误并用 `errors.Is`/`errors.As` 穿透。

## 断言与泛型桥接

```go
gotrycatch.Assert(condition, err)            // false 时抛出 err
gotrycatch.AssertNoError(err, "operation")   // err 非 nil 时抛出包装错误

// 泛型 Must / MustMsg：将标准 (T, error) 调用直接引入 Run / Run1
v, err := gotrycatch.Run1(func() int {
    return gotrycatch.Must(strconv.Atoi(raw))
})
```

## 内置错误类型（errtypes 包）

| 类型 | 构造函数 |
|------|----------|
| `ValidationError` | `NewValidationError(field, message, code)` |
| `DatabaseError` | `NewDatabaseError(operation, table, cause)` |
| `NetworkError` | `NewNetworkError(url, code)` / `NewNetworkTimeoutError(url)` |
| `BusinessLogicError` | `NewBusinessLogicError(rule, details)` |
| `ConfigError` | `NewConfigError(key, value, reason)` |
| `AuthError` | `NewAuthError(operation, user, reason)` |
| `RateLimitError` | `NewRateLimitError(resource, limit, current, retryAfter)` |

> 包名为 `errtypes`（避免与标准库 `errors` 冲突），v3 的模块路径为 `github.com/linkerlin/gotrycatch/v3`。v3 已删除 `errors` 兼容子包，请直接使用 `errtypes`。

## 自定义错误类型

嵌入 `BaseError` 即可获得 File/Line/Function/Timestamp/Stack 字段与 ToMap 公共键：

```go
type PaymentError struct {
    errtypes.BaseError
    OrderID string `json:"orderId"`
}

func (e PaymentError) Error() string {
    return fmt.Sprintf("payment failed for order %s (at %s:%d)", e.OrderID, e.File, e.Line)
}

func (e PaymentError) ToMap() map[string]interface{} {
    m := e.BaseMap()
    m["type"] = "PaymentError"
    m["orderId"] = e.OrderID
    return m
}

func NewPaymentError(orderID string) PaymentError {
    return PaymentError{BaseError: errtypes.NewBase(), OrderID: orderID}
}
```

`errtypes.NewBase()` 自动捕获调用方位置与堆栈（指向 `NewPaymentError` 的调用行）。`ToMap` 从 `BaseMap()` 取公共键：`file`、`line`、`function`、`timestamp`、`stack`。`stack` 与 `file` 是绝对路径，写入日志前自行裁剪。

`errors.Is` 的匹配键（均拒绝空/零值匹配）：`ValidationError` 比非零 `Code`（`Code == 0` 永不匹配，也不比较 Field）；`DatabaseError` 比非空 `Operation` + `Table`；`NetworkError` 比非空 `URL` + `Timeout` + `StatusCode`（同一 URL 的 404 与 500 不是同一个错误）；`BusinessLogicError` 比非空 `Rule`；`ConfigError` 比非空 `Key`；`AuthError` 比非空 `Operation`；`RateLimitError` 比非空 `Resource`。值目标和指针目标都可以。

## 运行示例

```bash
# 演示程序（12个Demo：基本用法/错误信息/结构化输出/TryWithResult/调试模式/断言/状态查询/错误链/真实场景/Run/泛型方法与 Policy/Scope）
go run ./cmd/demo

# 运行测试
go test -v ./...

# 查看覆盖率
go test -cover ./...

# 竞态检测
go test -race ./...
```

## 注意事项

- 同一 `TryBlock` 上多次 `Catch`：按声明顺序匹配，第一个命中者处理，后续跳过
- `Finally` 中 panic 会覆盖原始错误（与 Go 原生 defer 一致）
- `Try`/`Run` 不捕获子 goroutine 的 panic（recover 是 goroutine 局部的）
- `Catch` 是精确类型断言；穿透 `%w` 包装请用 `CatchAs`/`OnAs`