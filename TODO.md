# GoTryCatch 改进计划

> v1.4 到 v2.0 的方案已落地。v2.1 – v2.5 的演进评估在本地《演进方案.md》（已加入 .gitignore）。本文件保留勾选记录。

## 第十三阶段：v3.0 泛型方法与现代化 API ✅

- [x] 模块升级为 `github.com/linkerlin/gotrycatch/v3`，最低 Go 版本提升至 **1.27**（泛型方法）
- [x] `Catch` / `CatchAs` 收回为 `*TryBlock` 与 `*TryBlockWithResult[T]` 的泛型方法，调用点从 handler 推导 E；删除 `CatchWithResult` / `CatchAsWithResult` / `CatchAnyWithResult` / 包级 `Catch` / `CatchAs`
- [x] `TryBlockWithResult` 新增 `Then` / `ThenErr` / `Recover` / `RecoverAs` 结果管道
- [x] 新增 `Policy`：可复用子句集 + 泛型 `Run1`
- [x] 新增 `Scope`：请求/测试级调试开关、`*slog.Logger`、公共 Cleanup、泛型 `Try`/`TryWithResult`/`Run1`/`Must`
- [x] 新增 `TryBlock.ErrorAs[E]` / `TryBlock.ValueAs[T]` 与 `TryBlockWithResult.ErrorAs[E]`
- [x] `blockCore.dispatch[E]` / `dispatchAs[E]` 收拢唯一分发实现；调试输出可走 Scope
- [x] 删除 `errors/` 兼容别名包；`errtypes` 为唯一错误类型入口
- [x] 全量迁移测试到 v3 API，新增 `v3_test.go`；CI 改为 Go 1.27 矩阵与 `/v3` 覆盖率路径
- [x] 同步 README（双语）、USAGE、AGENTS、SKILL、教程、cmd/demo（12 个 Demo）
- [x] `Version` → `3.0.0`

## 第十二阶段：v2.5 行为修正（零值 Is 护栏与 Try(nil) 对齐）✅

- [x] `errtypes` 其余 6 种内置类型（`DatabaseError`、`NetworkError`、`BusinessLogicError`、`ConfigError`、`AuthError`、`RateLimitError`）的 `Is` 补齐非空关键字段护栏，防止零值结构体互认
- [x] `Try(nil)` 与 `TryWithResult(nil)` 改为返回无错误的空块，与 `Run(nil)` / `Run1(nil)` 对齐
- [x] `Version` → `2.5.0`；更新 `TestIs_ZeroValueGuard`、`TestTry_NilFn_And_ErrorPanicSkipsStack` 及全仓文档

## 第十一阶段：v2.4 标准库互操作与开发者体验增强 ✅

- [x] `errtypes.newBase` 合并 `captureCaller` 与 `captureStack` 为单次 `runtime.Callers` + `CallersFrames`（`BenchmarkNewValidationError` 3284→2298ns）
- [x] 7 种内置错误实现 `MarshalJSON()`（委托 `ToJSON()`），消除直接 `json.Marshal(dbErr)` 产生 `"cause":{}` 陷阱
- [x] 7 种内置错误实现 `slog.LogValuer`（`LogValue()`），零依赖接入 Go 1.21+ `log/slog`
- [x] `NetworkError`/`ConfigError`/`AuthError` 新增 `Cause`、`Unwrap()` 与 `.WithCause(err)`；补强 `ConfigError.Value` 脱敏警示
- [x] 主包新增泛型桥接 `Must[T]` / `MustMsg[T]`；`errors/` 兼容别名包增加 `Deprecated` 标注
- [x] `Version` → `2.4.0`；同步更新文档、Skill、`example_test.go` 与 `cmd/demo`

## 第十阶段：v2.3 SIV 合规、性能止血、语义补洞与文档纠偏 ✅

- [x] `go.mod` 升级至 `github.com/linkerlin/gotrycatch/v2`，同步全仓 import；`Version` → `2.3.0`
- [x] 性能止血：`error` 型 panic 跳过冗余 `callers()`；全量补齐 `debugMode.Load()` 守卫；`callers()` 栈上定长缓冲精确拷贝；`nearMissHint` 空子句早退
- [x] 内部清理：简化 `dispatch` 返回值、删除 `asMatch` 死分支、合并双重包注释至 `doc.go`、补清 `Err()`/`Try(nil)` godoc
- [x] `NearMissError` 穿透 `%w` 与 `errors.Join` 错误树（`walkErrorTypes` + 指针环保护），精确比对 `reflect.Type` 并支持多级指针深度提示
- [x] 新增 `MapIs` 子句，补齐 `On`/`Map`、`OnAs`/`MapAs`、`OnIs`/`MapIs` 对称矩阵
- [x] `HandlerPanic` 新增 `Stack() []string`，`Error()` 在 `Cleanup != nil` 时展示清理失败信息
- [x] 新增 `example_test.go`、`fuzz_test.go`、`errtypes/fuzz_test.go` 及补充单测/基准；重写 `SKILL.md`，修复 `README.md`/`USAGE.md`/`教程.md`/`cmd/demo`
- [x] 升级 CI 门禁（跨平台矩阵、`gofmt`、覆盖率 `>= 98%`、Fuzz 冒烟、Demo 冒烟、固定 `golangci-lint` 与 `.golangci.yml`）

## 第九阶段：v2.2 handler panic 保留原始值 ✅

- [x] `*HandlerPanic`：`Value` 是 handler 抛出的值，`Original` 是它接到的 panic
- [x] `Unwrap` 走到原始 error；清理同时失败时与 `Cleanup` 字段 `errors.Join`
- [x] `TestRun_HandlerPanic_StillCleansUp` 改为断言 `*HandlerPanic`

## 第八阶段：v2.1 易用性与可靠性补齐 ✅

- [x] `Cleanup(nil)` 为空子句；多个 Cleanup 各自隔离，全部执行
- [x] Cleanup panic 进入 `Run` 返回值，并与未处理业务错误 `errors.Join`
- [x] `Run1(nil)` 与 `Run(nil)` 一样返回 `(零值, nil)`，Cleanup 仍执行
- [x] `Try` / `TryWithResult` 记录 pcs，`Err()` 的 `*PanicError` 带栈；`Finally` 仍重抛原值
- [x] `NetworkError.Is` 纳入 `StatusCode`；全部 `Is` 接受非 nil 指针；godoc 写明匹配键与 `Code==0`
- [x] 导出 `BaseMap`；`errors.NewBase` 直接绑定；USAGE 示例可在包外编译
- [x] `OnIs`、`Map`、`MapAs`
- [x] 未处理的值/指针近失配返回 `*NearMissError`；`Any` 接住时仅在调试日志中提示
- [x] 包注释以 `Run` 开头；`Result()`；`OrElse` godoc；`CatchAsWithResult` 不匹配时的调试日志
- [x] `SetDebugOutput`（进程级）
- [x] README 双语、教程、AGENTS、cmd/demo 同步；`Version` → 2.2.0

## 第七阶段：v2.0 语义升级（易用性 + Go 惯用法）✅

- [x] `Run`/`Run1` 子句式 API（run.go）：未处理 panic 以 error 返回——结构性消灭吞错
- [x] `On`/`OnAs`/`Any`/`Cleanup` 子句构造器；Cleanup 总是执行（LIFO），handler panic 也不跳过
- [x] `PanicError`：非 error panic 的 error 包装（含 Stack() 懒格式化）；error 型 panic 直通，errors.Is/As 全链路可用
- [x] `CatchAs`/`CatchAsWithResult`：errors.As 语义穿透 `%w` 包装（值/指针形态各自匹配）
- [x] `TryBlock.Err()`/`TryBlockWithResult.Err()`：panic→error 桥接
- [x] `CanonicalErrorType()`：去指针短类型名（Agent 消费）
- [x] Try/TryWithResult 恢复时捕获调用栈 pcs（PanicError.Stack 消费）
- [x] 删除 `CatchWithReturn`（用 TryWithResult + CatchWithResult + OrElse 替代）
- [x] `errtypes` 正名包；旧 `errors/` 变纯别名层（类型别名 + 构造函数 var 绑定，位置归因与直连一致），forward_test.go 验证
- [x] run_test.go 28 个新测试（穿透/Cleanup 三态/handler panic/嵌套/并发）
- [x] Demo11 演示 v2 Run API；README 双语 v2 章节 + 迁移指南；AGENTS.md 同步
- [x] Version → 2.0.0

---

## 第六阶段：v1.5 内部去重与结构收敛 ✅

- [x] 主包 `blockCore` 统一分发核心：`dispatch`/`catchAny`/`rethrow`，两套 Try/Catch/Finally 委托同一实现（零行为变更，现有测试零修改全绿）
- [x] errors 包 `BaseError` 嵌入：7 类型共用 File/Line/Function/Timestamp/Stack + `newBase(1)`，errors.go 673→443 行；主包 gotrycatch.go 425→394 行
- [x] 堆栈归因与原版逐字节一致（git worktree 实测比对 File/Line/Stack0/栈深）
- [x] 基准无回退反而变快：panic+Catch 496→417ns（mismatch 日志惰性求值），分配数不变
- [x] 演示入口收敛：examples/ 10 个 Demo 并入 cmd/demo，删除 examples/，全文档引用同步
- [x] 测试样板收敛：`assertBaseFields` helper 替代 7 处重复断言块
- [x] AGENTS.md 扩展错误类型步骤 7 步→3 步

---

## 第五阶段：v1.4 正确性修复与工程化 ✅

- [x] 修复 `SetDebug` 数据竞争（`atomic.Bool`）+ 并发测试（`-race` 通过）
- [x] 统一 Go 版本承诺：go.mod 降为 `go 1.21`，README/AGENTS.md 同步
  （不改 1.18：`TestNilPanicValue` 依赖 Go 1.21+ 的 `panic(nil)` 语义，声明 1.18 是虚假承诺）
- [x] `OrElseGet(nil)` 返回零值而非 panic
- [x] 修复测试假断言 `r != r`
- [x] README 双语新增"语义边界"（handler panic 跳过 Finally / Finally panic 覆盖原错 / 跨 goroutine 不可捕获 / Catch 精确断言）
- [x] 新增 CI（`.github/workflows/ci.yml`：race + vet + lint + 1.21/1.25 矩阵）
- [x] 新增基准测试（`gotrycatch_bench_test.go`），实测数据写入 README 性能一节
- [x] 修复 `errors/errors_test.go` 既有 gofmt 问题

---

## 第一阶段：TryBlock 易用性增强 ✅

### 1.1 状态查询方法
- [x] 添加 `GetError()` 方法 - 获取捕获的错误
- [x] 添加 `HasError()` 方法 - 判断是否有错误
- [x] 添加 `IsHandled()` 方法 - 判断错误是否已处理
- [x] 实现 `String()` 方法 - 友好的字符串表示
- [x] 添加 `GetErrorType()` 方法 - 获取错误类型名称

### 1.2 调试支持
- [x] 添加 `SetDebug(bool)` 全局开关
- [x] 添加 `IsDebug()` 查询方法
- [x] Catch 类型不匹配时输出调试信息
- [x] Finally 重新抛出时输出调试信息

### 1.3 断言辅助函数
- [x] 添加 `Assert(condition bool, err interface{})` 函数
- [x] 添加 `AssertNoError(err error, msg string)` 函数

### 1.4 测试更新
- [x] 为新增方法添加单元测试

---

## 第二阶段：errors 包错误显性化 ✅

### 2.1 基础错误信息增强
- [x] 添加 `Stack` 字段 - 调用堆栈
- [x] 添加 `File` 字段 - 源文件名
- [x] 添加 `Line` 字段 - 行号
- [x] 添加 `Timestamp` 字段 - 时间戳
- [x] 添加 `Function` 字段 - 函数名

### 2.2 错误链支持
- [x] 实现 `Unwrap()` 方法
- [x] 实现 `Is(error) bool` 方法

### 2.3 结构化输出
- [x] 添加 `ToMap() map[string]interface{}` 方法
- [x] 添加 `ToJSON() ([]byte, error)` 方法
- [x] 更新所有错误类型

### 2.4 新增错误类型
- [x] 添加 `ConfigError` - 配置错误
- [x] 添加 `AuthError` - 认证错误
- [x] 添加 `RateLimitError` - 限流错误

### 2.5 测试更新
- [x] 为新增功能添加单元测试

---

## 第三阶段：新增便捷功能 ✅

### 3.1 TryWithResult
- [x] 添加 `TryWithResult[T](func() T)` 支持返回值
- [x] 添加 `CatchWithResult[T, E]` 方法
- [x] 添加 `CatchAnyWithResult[T]` 方法
- [x] 添加 `OnSuccess(func(T))` 方法
- [x] 添加 `OnError(func(interface{}))` 方法
- [x] 添加 `OrElse(defaultValue T) T` 方法
- [x] 添加 `OrElseGet(supplier func() T) T` 方法

### 3.2 测试更新
- [x] 为新增功能添加单元测试

---

## 第四阶段：文档和示例更新 ✅

### 4.1 文档更新
- [x] 更新 AGENTS.md

### 4.2 示例更新
- [x] 更新 examples/main.go（10个详细Demo）
- [x] 更新 cmd/demo/main.go（快速演示）

---

## 完成摘要

所有四个阶段的改进已完成！

### 新增功能列表

**TryBlock 状态查询：**
- `GetError()` - 获取错误值
- `HasError()` - 判断是否有错误
- `IsHandled()` - 判断错误是否已处理
- `String()` - 友好的字符串表示
- `GetErrorType()` - 获取错误类型名称

**调试支持：**
- `SetDebug(bool)` - 开启/关闭调试模式
- `IsDebug()` - 查询调试状态

**断言辅助：**
- `Assert(condition, err)` - 条件断言
- `AssertNoError(err, msg)` - 错误断言

**TryWithResult：**
- `TryWithResult[T](func() T)` - 支持返回值
- `CatchWithResult[T, E]` - 带返回值的 Catch
- `OnSuccess(func(T))` - 成功回调
- `OnError(func(interface{}))` - 错误回调
- `OrElse(defaultValue)` - 默认值
- `OrElseGet(supplier)` - 延迟计算默认值

**错误信息增强：**
- 所有错误类型新增：`File`, `Line`, `Function`, `Timestamp`, `Stack`
- 新增方法：`ToMap()`, `ToJSON()`, `Unwrap()`, `Is()`

**新增错误类型：**
- `ConfigError` - 配置错误
- `AuthError` - 认证错误
- `RateLimitError` - 限流错误
