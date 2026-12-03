# SKILL: GoTryCatch - Go 泛型异常处理库

## 技能描述

GoTryCatch 是一个基于 Go 泛型与 panic/recover 的类型安全异常处理库。推荐以 `Run` / `Run1` 子句式 API 作为主入口：将未处理的 panic 自动转换为 `error` 返回，杜绝静默吞错；并配套结构化、带位置与堆栈信息的内置错误类型（`errtypes`）。

**核心价值：**
- **结构性防吞错**：`Run` / `Run1` 将未处理 panic 以 `error` 返回，`error` 型 panic 原样直通，非 `error` 值包装为 `*PanicError`（含懒格式化堆栈）
- **可靠清理**：`Cleanup` 子句按 LIFO 顺序隔离执行；清理 panic 汇入返回 error，不吞业务错误
- **完整匹配矩阵**：支持精确断言（`On`/`Map`）、`errors.As` 穿透（`OnAs`/`MapAs`/`CatchAs`）与 `errors.Is` 哨兵（`OnIs`/`MapIs`），并提供值/指针 `*NearMissError` 提示
- **Agent 友好**：内置 7 种错误类型均支持 `ToMap()` / `ToJSON()`、堆栈/位置/时间戳，以及 `CanonicalErrorType()` 去指针短类型名

---

## 快速开始（单语句入口：`Run` / `Run1`）

```go
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/linkerlin/gotrycatch/v3"
	"github.com/linkerlin/gotrycatch/v3/errtypes"
)

func main() {
	err := gotrycatch.Run(func() {
		gotrycatch.Throw(errtypes.NewValidationError("email", "invalid format", 1001))
	},
		// 1. 哨兵错误精确命中（errors.Is 语义，不吞其他 error）
		gotrycatch.OnIs(os.ErrNotExist, func(error) {
			fmt.Println("missing file, fallback to default")
		}),
		// 2. 穿透 %w 包装链（errors.As 语义；errtypes 构造函数返回值，故用值类型）
		gotrycatch.OnAs(func(e errtypes.ValidationError) {
			fmt.Printf("验证错误: %s (field: %s, code: %d)\n", e.Message, e.Field, e.Code)
		}),
		// 3. 把命中的异常翻译成返回的 error
		gotrycatch.MapAs(func(e errtypes.DatabaseError) error {
			return fmt.Errorf("query failed: %w", e)
		}),
		// 4. 总是按 LIFO 执行，单个清理 panic 不会跳过其余清理
		gotrycatch.Cleanup(func() {
			fmt.Println("清理完成")
		}),
	)
	if err != nil {
		fmt.Println("unhandled:", err)
	}

	// 带返回值版本
	v, err := gotrycatch.Run1(func() int {
		return 42
	})
	fmt.Println(v, err)
}
```

---

## 核心 API

### v2 子句式入口（推荐）

| 函数 | 签名 | 说明 |
|------|------|------|
| `Run` | `func Run(fn func(), clauses ...Clause) error` | 执行函数并按序分发 panic；未处理 panic 以 error 返回；`Run(nil)` 为空操作但仍执行 Cleanup |
| `Run1` | `func Run1[T any](fn func() T, clauses ...Clause) (T, error)` | 带返回值的 `Run`；出错返回 `(零值, err)`；`Run1(nil)` 返回 `(零值, nil)` 并执行 Cleanup |
| `On[E]` | `func On[E any](handler func(E)) Clause` | 精确类型断言匹配；`On[error]` 会消费所有 error |
| `OnAs[E]` | `func OnAs[E error](handler func(E)) Clause` | `errors.As` 穿透 `%w` 包装；`E` 与 `*E` 是两个目标 |
| `OnIs` | `func OnIs(target error, handler func(error)) Clause` | `errors.Is` 匹配；不消费其他 error |
| `Map[E]` | `func Map[E any](handler func(E) error) Clause` | 精确匹配并翻译为 `Run` 返回值（返回 `nil` 表示已处理） |
| `MapAs[E]` | `func MapAs[E error](handler func(E) error) Clause` | `errors.As` 匹配并翻译为 `Run` 返回值 |
| `MapIs` | `func MapIs(target error, handler func(error) error) Clause` | `errors.Is` 匹配并翻译为 `Run` 返回值 |
| `Any` | `func Any(handler func(interface{})) Clause` | 兜底处理任何剩余 panic（应放在最后） |
| `Cleanup` | `func Cleanup(fn func()) Clause` | 总是 LIFO 隔离执行；Cleanup 内 panic 进入 `Run` 返回值并与业务错 `errors.Join` |

### 核心辅助错误类型（主包）

| 类型 | 说明 |
|------|------|
| `*PanicError` | 包装非 `error` 类型的 panic 值（`Value` 字段），提供 `Unwrap()` 与懒格式化 `Stack() []string` |
| `*HandlerPanic` | handler 内发生二次 panic 时在清理后向外传播；含 `Value`、`Original`、`Cleanup`，以及 `Stack() []string` 与 `Unwrap()` |
| `*NearMissError` | 同类型仅指针深度不同导致未命中且最终未处理时自动包装；`Unwrap()` 仍返回原错误 |

### v3 泛型方法链（推荐）

| 方法 | 签名 | 说明 |
|------|------|------|
| `Try` | `func Try(fn func()) *TryBlock` | 执行函数并捕获 panic；`Try(nil)` 为空操作返回空块 |
| `Catch[E]` | `func (tb *TryBlock) Catch[E any](handler func(E)) *TryBlock` | 精确类型捕获；E 从 handler 推导，可链式 |
| `CatchAs[E]` | `func (tb *TryBlock) CatchAs[E error](handler func(E)) *TryBlock` | `errors.As` 穿透捕获 |
| `CatchAny` | `func (tb *TryBlock) CatchAny(handler func(interface{})) *TryBlock` | 兜底捕获 |
| `ErrorAs[E]` | `func (tb *TryBlock) ErrorAs[E error]() (E, bool)` | 一行按 `errors.As` 取出类型化错误 |
| `ValueAs[T]` | `func (tb *TryBlock) ValueAs[T any]() (T, bool)` | 精确取出非 error panic 值 |
| `Finally` | `func (tb *TryBlock) Finally(fn func())` | 清理并重抛未处理 panic（若 handler 先 panic 则跳过） |
| `TryWithResult[T]` | `func TryWithResult[T any](fn func() T) *TryBlockWithResult[T]` | 带返回值执行 |
| `Catch[E]` | `func (tb *TryBlockWithResult[T]) Catch[E any](handler func(E)) *TryBlockWithResult[T]` | 带返回值的精确捕获 |
| `CatchAs[E]` | `func (tb *TryBlockWithResult[T]) CatchAs[E error](handler func(E)) *TryBlockWithResult[T]` | 带返回值的 `errors.As` 捕获 |
| `CatchAny` | `func (tb *TryBlockWithResult[T]) CatchAny(handler func(interface{})) *TryBlockWithResult[T]` | 带返回值的兜底捕获 |
| `Then[U]` | `func (tb *TryBlockWithResult[T]) Then[U any](fn func(T) U) *TryBlockWithResult[U]` | 变换结果；未处理 panic 短路 |
| `ThenErr[U]` | `func (tb *TryBlockWithResult[T]) ThenErr[U any](fn func(T) (U, error)) *TryBlockWithResult[U]` | 可失败的结果变换 |
| `Recover[E]` | `func (tb *TryBlockWithResult[T]) Recover[E any](fn func(E) T) *TryBlockWithResult[T]` | 从精确类型 panic 产生替代值 |
| `RecoverAs[E]` | `func (tb *TryBlockWithResult[T]) RecoverAs[E error](fn func(E) T) *TryBlockWithResult[T]` | 穿透 `%w` 的恢复 |

### v3 Policy / Scope

| 函数/方法 | 说明 |
|-----------|------|
| `NewPolicy(clauses...)` | 构建可复用策略 |
| `p.On/OnAs/OnIs/Map/MapAs/MapIs/Any/Cleanup` | 链式规则 |
| `p.Run(fn)` / `p.Run1[T](fn)` | 在策略下执行；返回类型按调用推导 |
| `NewScope(opts...)` | 请求/测试局部作用域 |
| `WithDebug` / `WithLogger(*slog.Logger)` / `WithCleanup` | 作用域选项 |
| `s.Try/TryWithResult/Run/Run1/Must` | 作用域版本的核心入口 |

### 状态查询、桥接、断言与调试

| 函数/方法 | 签名 | 说明 |
|-----------|------|------|
| `HasError()` / `IsHandled()` | `bool` | 是否捕获了错误 / 是否已处理 |
| `GetError()` | `interface{}` | 获取原始 panic 值 |
| `Err()` | `error` | 桥接为 `error`（无论是否 handled；`error` 直通，其余包为 `*PanicError`） |
| `Result()` | `(T, error)` | `TryBlockWithResult` 出口：未处理时返回 `(零值, Err())` |
| `OrElse` / `OrElseGet` | `T` | 任何 panic 都替换为默认值（错误被丢弃） |
| `GetErrorType()` | `string` | 完整动态类型名（如 `"errtypes.ValidationError"`） |
| `CanonicalErrorType()` | `string` | 去指针短类型名（如 `"ValidationError"`，Agent 友好） |
| `Throw` / `Assert` / `AssertNoError` / `Must` / `MustMsg` | — | 显式抛出、条件断言、错误包装、`Must[T](v, err)` 与 `MustMsg[T](v, err, msg)` 泛型桥接 |
| `SetDebug` / `SetDebugOutput` / `IsDebug` | — | 进程级调试日志开关与输出目标（`nil` 恢复 stderr） |

---

## 内置错误类型（`errtypes` 包）

> 自 v2.0 起包名正名为 `github.com/linkerlin/gotrycatch/v3/errtypes`（旧 `errors/` 兼容别名包已标记 `Deprecated`，不再新增类型）。

所有内置类型均嵌入 `BaseError`，自动捕获 `File`、`Line`、`Function`、`Timestamp`、`Stack`（`BaseError` 亦支持用户自定义错误，构造函数调 `errtypes.NewBase()`，`ToMap` 从 `e.BaseMap()` 起步）：

| 类型 | 专有字段 | 构造函数 | `Is` 匹配键 |
|------|----------|----------|-------------|
| `ValidationError` | Field, Message, Code | `NewValidationError(field, message, code)` | 非零 `Code`（`0` 永不匹配） |
| `DatabaseError` | Operation, Table, Cause | `NewDatabaseError(operation, table, cause)` | 非空 `Operation` + `Table`（支持 `Unwrap()`） |
| `NetworkError` | URL, StatusCode, Timeout, Cause | `NewNetworkError(url, code)` / `NewNetworkTimeoutError(url)` / `.WithCause(err)` | 非空 `URL` + `Timeout` + `StatusCode` |
| `BusinessLogicError` | Rule, Details | `NewBusinessLogicError(rule, details)` | 非空 `Rule` |
| `ConfigError` | Key, Value, Reason, Cause | `NewConfigError(key, value, reason)` / `.WithCause(err)` | 非空 `Key`（注：`Value` 会记入日志，密钥请传 `"***"`） |
| `AuthError` | Operation, User, Reason, Cause | `NewAuthError(operation, user, reason)` / `.WithCause(err)` | 非空 `Operation` |
| `RateLimitError` | Resource, Limit, Current, RetryAfter | `NewRateLimitError(resource, limit, current, retryAfter)` | 非空 `Resource` |

通用方法：`Error() string`、`ToMap() map[string]interface{}`、`ToJSON() ([]byte, error)`、`MarshalJSON() ([]byte, error)`、`LogValue() slog.Value`（实现 `slog.LogValuer`）、`Unwrap() error`、`Is(target error) bool`（同时接受值与非 nil 指针）。

---

## 常见使用模式（全部可编译）

### 模式 1：带返回值的安全执行（`Run1` + `MapAs`）

```go
userName, err := gotrycatch.Run1(func() string {
	return fetchUserName(id)
},
	gotrycatch.MapAs(func(e errtypes.NetworkError) error {
		return fmt.Errorf("fetch user %s: %w", id, e)
	}),
)
```

### 模式 2：链式返回值 + 管道 + `Result()` / `OrElse`

```go
tb := gotrycatch.TryWithResult(func() string {
	return fetchData()
})
tb.Catch(func(err errtypes.NetworkError) {
	logNetworkError(err)
}).CatchAny(func(v interface{}) {
	logUnknown(v)
})
data := tb.OrElse("default_value")

// 变换 + 恢复
name, err := gotrycatch.TryWithResult(func() []byte { return mustRead(path) }).
	Then(func(raw []byte) User { return mustParseUser(raw) }).
	Then(func(u User) string { return u.DisplayName }).
	RecoverAs(func(e errtypes.ConfigError) string { return "guest" }).
	Result()
```

### 模式 3：Agent 排错与结构化解析

```go
gotrycatch.SetDebug(true) // 临时开启类型匹配与近失配追踪

tb := gotrycatch.Try(func() { processOrder(order) })
if tb.HasError() {
	switch tb.CanonicalErrorType() {
	case "BusinessLogicError":
		if e, ok := tb.GetError().(errtypes.BusinessLogicError); ok {
			jsonBytes, _ := e.ToJSON()
			fmt.Println(string(jsonBytes))
		}
	}
}
```

---

## 关键语义边界与注意事项

1. **`E` 与 `*E` 是两个独立目标**：`errtypes` 构造函数均返回值类型，子句应写 `OnAs(func(e errtypes.ValidationError))`；若错写成指针且未被处理，返回值会包一层 `*NearMissError` 提示。
2. **`OnAs[error]` / `On[error]` 会消费全部 error**：哨兵错误必须用 `OnIs` / `MapIs` 且放在宽匹配子句之前。
3. **经典链的 `Finally` 规则**：handler 内 panic 会跳过后续 `Finally`；`Finally` 内 panic 会覆盖原错；`Finally` 重抛原始值时栈从重抛点开始（需原栈时先调用 `Err()`）。
4. **Goroutine 局部性**：`Run` 与 `Try` 均不捕获 `fn` 内新启动子 goroutine 中的 panic。
5. **v3 泛型方法**：`Catch` / `CatchAs` 是方法，E 从 handler 推导；`CatchWithResult` / `CatchAsWithResult` / `CatchAnyWithResult` 已删除。只有无法推导的 nil handler 需显式实参（如 `tb.Catch[error](nil)`）。泛型方法不能用于接口，`Policy` / `Scope` 因此是具象类型。
6. **`Then` 的短路与恢复**：未处理 panic 会让后续 `Then` 短路；`Catch` / `Recover` 标记已处理后才继续。`Recover` 产生替代值，`Catch` 不产生。

---

## 仓库结构

```
gotrycatch/
├── doc.go                   # 包级文档入口
├── gotrycatch.go            # 泛型方法 Catch/CatchAs/Then/Recover/ErrorAs 与 blockCore
├── run.go                   # Run/Run1/Clause/PanicError/HandlerPanic/NearMissError
├── policy.go                # 可复用 Clause 策略
├── scope.go                 # 请求/测试级调试与清理作用域
├── example_test.go          # 标准 Go Example 可编译测试
├── fuzz_test.go             # NearMissError 模糊测试
├── v3_test.go               # 泛型方法/Policy/Scope 测试
├── errtypes/
│   ├── errors.go            # 7 种内置错误类型与 BaseError
│   └── fuzz_test.go         # ToJSON 模糊测试
└── cmd/demo/main.go         # 12 个完整演示 Demo
```

---

## 版本与依赖

- **版本**: `3.0.0`（模块路径 `github.com/linkerlin/gotrycatch/v3`）
- **Go 版本要求**: `1.27+`（泛型方法与 `panic(nil)` / `errors.Join` 语义）
- **外部依赖**: 仅 Go 标准库