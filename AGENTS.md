尽可能用中文进行思考、推理和输出！

# AGENTS.md

帮助 AI Agent 在 GoTryCatch 仓库中高效工作的指南。

## 项目概述

GoTryCatch 是一个利用 Go 泛型实现类型安全异常处理的 Go 库。它通过封装 Go 内置的 panic/recover 机制，为 Go 带来了类似 try-catch 的异常处理能力。

**模块路径**: `github.com/linkerlin/gotrycatch/v2`
**Go 版本**: 1.21+（泛型支持、`panic(nil)` 检测、`errors.Join` 与 `log/slog` 依赖 1.21+）
**版本**: 2.5.0

## 常用命令

### 运行测试
```bash
go test -v
```

### 运行示例
```bash
# 演示程序（11个详细Demo：基本用法/错误信息/结构化输出/TryWithResult/调试模式/断言/状态查询/错误链/真实场景/v2 Run惯用法）
go run ./cmd/demo
```

### 构建
```bash
go build ./...
```

## 项目结构

```
/
├── doc.go               # 包级文档入口
├── gotrycatch.go        # 主包 - Try/Catch/Finally 核心实现（blockCore 统一分发）
├── run.go               # v2 - Run/Run1 子句式 API + CatchAs + PanicError
├── example_test.go      # 标准 Go Example 可编译文档测试
├── fuzz_test.go         # NearMissError 模糊测试
├── gotrycatch_test.go   # 单元测试
├── run_test.go          # v2 API 测试
├── gotrycatch_bench_test.go # 基准测试
├── errtypes/
│   ├── errors.go        # 预定义错误类型（v2 正名；BaseError 嵌入，含堆栈、位置、时间戳）
│   └── fuzz_test.go     # ToJSON 模糊测试
├── errors/
│   ├── errors.go        # 兼容别名层（类型别名 + 构造函数直接绑定，仅保证编译兼容）
│   └── forward_test.go  # 转发层验证测试
├── cmd/
│   └── demo/
│       └── main.go      # 演示程序（11个Demo）
├── README.md            # 双语文档（英文/中文）
├── USAGE.md             # 使用示例
├── TODO.md              # 改进计划
├── 演进方案.md           # 本地演进笔记（.gitignore，不入库）
├── 教程.md               # 中文教程（费曼笔法）
```

## 核心 API

### 基本 Try/Catch/Finally

```go
tb := gotrycatch.Try(func() {
    // 可能 panic 的代码
})
tb = gotrycatch.Catch[errtypes.ValidationError](tb, func(err errtypes.ValidationError) {
    // 处理特定类型错误
})
tb = tb.CatchAny(func(err interface{}) {
    // 兜底处理
})
tb.Finally(func() {
    // 清理工作
})
```

### TryBlock 状态查询

```go
tb := gotrycatch.Try(func() { panic("err") })

tb.HasError()      // bool - 是否有错误
tb.GetError()      // interface{} - 获取错误值
tb.GetErrorType()  // string - 获取错误类型名（如 "string", "errtypes.ValidationError"）
tb.IsHandled()     // bool - 错误是否已处理
tb.String()        // string - 友好的字符串表示
```

### TryWithResult - 支持返回值

```go
tb := gotrycatch.TryWithResult(func() int {
    return 42
})

tb.OnSuccess(func(result int) {
    fmt.Println("成功:", result)
})

tb = gotrycatch.CatchWithResult[int, string](tb, func(err string) {
    fmt.Println("错误:", err)
})

result := tb.OrElse(0)  // 有 panic 时返回默认值，错误被丢弃
result := tb.OrElseGet(func() int { return computeDefault() })  // 延迟计算默认值，同样丢弃错误
v, err := tb.Result()    // 未处理 panic 以 error 返回
```

### 调试模式

```go
gotrycatch.SetDebug(true)          // 开启调试，输出类型匹配日志（进程级）
gotrycatch.SetDebugOutput(os.Stderr) // 调试输出；nil 恢复 stderr（进程级）
gotrycatch.IsDebug()               // 查询调试状态
```

### 断言辅助函数

```go
gotrycatch.Assert(condition, err)           // 条件为 false 时抛出 err
gotrycatch.AssertNoError(err, "operation")  // err 不为 nil 时抛出包装错误
```

## 错误类型（errtypes 包）

所有错误类型都包含以下增强字段：
- `File` - 源文件名
- `Line` - 行号
- `Function` - 函数名
- `Timestamp` - 时间戳
- `Stack` - 调用堆栈

### 内置错误类型

| 类型 | 专有字段 | 构造函数 |
|------|----------|----------|
| `ValidationError` | Field, Message, Code | `NewValidationError(field, message, code)` |
| `DatabaseError` | Operation, Table, Cause | `NewDatabaseError(operation, table, cause)` |
| `NetworkError` | URL, StatusCode, Timeout, Cause | `NewNetworkError(url, code)` / `NewNetworkTimeoutError(url)` / `.WithCause(err)` |
| `BusinessLogicError` | Rule, Details | `NewBusinessLogicError(rule, details)` |
| `ConfigError` | Key, Value, Reason, Cause | `NewConfigError(key, value, reason)` / `.WithCause(err)` |
| `AuthError` | Operation, User, Reason, Cause | `NewAuthError(operation, user, reason)` / `.WithCause(err)` |
| `RateLimitError` | Resource, Limit, Current, RetryAfter | `NewRateLimitError(resource, limit, current, retryAfter)` |

### 错误类型方法

```go
err := errtypes.NewValidationError("email", "invalid", 1001)

err.Error()       // string - 错误描述（含位置信息）
err.ToMap()       // map[string]interface{} - 结构化数据
err.ToJSON()      // ([]byte, error) - JSON 格式
err.MarshalJSON() // ([]byte, error) - json.Marshaler，与 ToJSON 一致
err.LogValue()    // slog.Value - slog.LogValuer 零依赖结构化日志
err.Unwrap()      // error - 底层错误（DatabaseError 与 WithCause 支持）
err.Is(target)    // bool - 错误匹配判断
```

## v2 核心 API：Run 子句式（推荐）

```go
err := gotrycatch.Run(func() { queryUser(id) },
    gotrycatch.OnIs(errNotFound, func(error) { /* 只消费这个哨兵 */ }),
    gotrycatch.OnAs(func(e errtypes.DatabaseError) { retry(id) }),  // errors.As 穿透 %w；用值类型
    gotrycatch.MapAs(func(e errtypes.DatabaseError) error { return fmt.Errorf("query: %w", e) }),
    gotrycatch.On(func(e errtypes.RateLimitError) { wait(e.RetryAfter) }),
    gotrycatch.Any(func(v interface{}) { log(v) }),                 // 兜底；会盖住值/指针近失配
    gotrycatch.Cleanup(func() { conn.Close() }),                    // 总是执行，LIFO
)
if err != nil { /* 未处理 panic 以 error 返回；error 型 panic 直通，其余包装为 *PanicError */ }

v, err := gotrycatch.Run1(func() int { return compute() }, clauses...)  // 带返回值；nil 函数返回 (零值, nil)
```

- 实现在 `run.go`：`Clause`/`On`/`OnAs`/`OnIs`/`Map`/`MapAs`/`MapIs`/`Any`/`Cleanup`/`Run`/`Run1`/`CatchAs`/`CatchAsWithResult`/`PanicError`/`HandlerPanic`/`NearMissError`
- `E` 与 `*E` 是两个 `OnAs`/`MapAs`/`CatchAs` 目标。构造函数返回值。只差指针深度且未处理时（`OnAs`/`MapAs` 穿透 `%w` 与 `errors.Join` 树检查，且严格按 `reflect.Type` 判等避免跨包同名误报），返回 `*NearMissError`（`Unwrap` 为原错误）
- `OnAs[error]` / `On[error]` 会消费全部 error。哨兵用 `OnIs`/`MapIs`，放在宽子句前面
- `Cleanup` 都执行。清理 panic 进入 `Run` 的返回值，并与未处理业务错误 `errors.Join`。handler panic 在清理之后以 `*HandlerPanic` 传播（`Value` / `Original` / `Cleanup` / `Stack()`）
- `TryBlock.Err()` / `TryBlockWithResult.Err()` 把捕获的 panic 桥接为 error；非 error panic 的 `*PanicError` 带捕获栈。`Finally` 重抛原值，栈从重抛点开始，需要栈时先 `Err()`
- `TryBlockWithResult.Result()` 在未处理时返回 `(零值, Err())`。`OrElse` 丢弃 panic
- `CanonicalErrorType()` 返回去指针短类型名（Agent 消费）
- 经典链式 API（Try/Catch/CatchAny/Finally）全量保留。`SetDebug` / `SetDebugOutput` 是进程级开关

## 方法链式调用规则（经典 API）

- `Catch[T]` 是**函数**，不是方法 —— 必须用 `gotrycatch.Catch[T](tb, handler)`
- `CatchAs[E]` 是**函数** —— `gotrycatch.CatchAs[E](tb, handler)`（errors.As 语义）
- `CatchWithResult[T, E]` 是**函数**，不是方法 —— 必须用 `gotrycatch.CatchWithResult[T, E](tb, handler)`
- `CatchAnyWithResult` 是**函数** —— 必须用 `gotrycatch.CatchAnyWithResult(tb, handler)`
- `CatchAny` 是**方法** —— 可链式调用：`tb.CatchAny(handler)`
- `Finally` 是**方法** —— 可链式调用：`tb.CatchAny(handler).Finally(cleanup)`

```go
// ❌ 错误：方法不能有类型参数
// tb.Catch[ErrorType](handler)

// ✅ 正确：使用函数形式
tb = gotrycatch.Catch[ErrorType](tb, handler)
```

## Agent 排错指南

### 获取错误详情

```go
tb := gotrycatch.Try(func() { ... })

if tb.HasError() {
    // 1. 获取错误类型
    errorType := tb.GetErrorType()

    // 2. 根据类型获取结构化信息
    if err, ok := tb.GetError().(errtypes.ValidationError); ok {
        jsonData, _ := err.ToJSON()
        fmt.Println(string(jsonData))
        // 输出: {"type":"ValidationError","field":"...","code":...,"file":"...","line":...}
    }
}
```

### 开启调试追踪类型匹配

```go
gotrycatch.SetDebug(true)
// 类型不匹配时会输出: [gotrycatch] Catch: type string does not match target type int
```

### 解析错误堆栈

```go
tb := gotrycatch.Try(func() {
    panic(errtypes.NewValidationError("field", "msg", 1001))
})

if err, ok := tb.GetError().(errtypes.ValidationError); ok {
    for i, frame := range err.Stack {
        fmt.Printf("%d: %s\n", i, frame)
    }
}
```

## 测试覆盖

运行 `go test -v` 可验证所有功能：
- 基本功能：Try, Catch, CatchAny, Finally, Throw
- 状态查询：GetError, HasError, IsHandled, String, GetErrorType
- 调试模式：SetDebug, IsDebug
- 断言函数：Assert, AssertNoError
- TryWithResult：完整流程测试（OnSuccess, OnError, OrElse, OrElseGet）
- CatchWithResult, CatchAnyWithResult
- 错误类型：所有7种类型的创建、ToMap、ToJSON、Unwrap、Is

## 扩展错误类型

**库内新增类型** 3 步（BaseError 已提供 File/Line/Function/Timestamp/Stack 字段、Unwrap 和 ToMap 公共键）：
1. 在 `errtypes/errors.go` 中定义结构体：嵌入 `BaseError` + 专有字段，实现 `Error()`, `Is()`, `ToMap()`（先 `m := e.BaseMap()` 再加 `type` 和专有键）、`ToJSON()`（一行 `json.Marshal(e.ToMap())`）
2. 构造函数调用 `newBase(1)`（包内函数，自动捕获调用方位置与堆栈）。包外代码用已导出的 `NewBase()`
3. 在 `errtypes/errors_test.go` 添加测试；如需演示，更新 cmd/demo/main.go 和 README.md

**用户代码自定义类型**：嵌入 `errtypes.BaseError`，构造函数调 `errtypes.NewBase()`（归因于用户调用行），`ToMap` 从 `BaseMap()` 起步。示例见 USAGE.md「自定义错误类型」。兼容包 `errors.NewBase` 是直接 var 绑定。

`Is` 接受值或非 nil 指针，且所有类型均拒绝空/零值匹配键：`ValidationError` 非零 `Code`（0 永不匹配）、`DatabaseError` 非空 Operation+Table、`NetworkError` 非空 URL+Timeout+StatusCode、`BusinessLogicError` 非空 Rule、`ConfigError` 非空 Key、`AuthError` 非空 Operation、`RateLimitError` 非空 Resource。

注意：有底层错误的类型需自行实现 `Unwrap()`（覆盖 BaseError 的默认 nil 返回），参见 DatabaseError。新类型只加入 `errtypes` 包；`errors/` 兼容层只做别名转发。

## 文档规范

- README.md 为双语文档（英文 + 中文，使用锚点导航）
- 保持两种语言内容同步
- 代码示例在两种语言中应保持一致
- 教程.md 使用费曼笔法，通俗易懂
