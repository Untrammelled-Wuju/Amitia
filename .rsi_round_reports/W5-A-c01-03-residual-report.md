# Wave5-A 报告：C01-03 NewAppServices 残余内联初始化按域拆分

基线：`448c4abf5`（工作树含 Wave1–4 未提交改动）。工具链：`GOTOOLCHAIN=local /usr/local/go/bin/go`（backend/ 内，go1.26.1）。全程未执行 git checkout/stash/commit/pull/push，未改构建产物与运行中服务。边界遵守：未改 reminder/temporal/kernel/devicemesh 业务文件、`rsi_*`、`plugins-code/**`、`scripts/rsi/**`；独占 `cmd/server/services*.go` 与新建拆分文件。临时文件仅落 `/tmp/w5a/`（基线备份 `services.go.baseline.bak`），仓库内无中间产物。

---

## 工作卡：C01-03 服务装配入口残余按领域职责拆分（续 W2-B）

状态：已接入待验证（本代理内全量验证通过；无「强拆收益风险不匹配」保留项）
旧卡或需求：用户确认上一轮新增问题 09；文档 C01-03；优先级 P1；依赖 C01-02；W2-B 报告残余 P1–P6（基础存储/模型、交互运行时/RSI、桌面宠物平台、通知与 AgentPlatform、服务快照组装）。

### 调用链冻结证据（动手前 grep/统计）

- `NewAppServices` 生产调用方唯一：`backend/cmd/server/main.go`（启动装配）；其余为同包测试。拆分不改调用方签名。
- 冻结时 `NewAppServices` 主体 990 行（abs 298–1287），顶层局部变量 194 个；按候选域边界统计跨界变量 116 个（含函数输入共 121 个状态位）。
- 依赖方向为单一线性装配，无回边；跨域共享值只有「前一域产出 → 后一域消费」。函数级 `err` 仅在赋值后立即判空/返回，无跨域残留语义；无命名返回值；除两个 goroutine 内的 `defer ticker.Stop()` 外无 `defer`。
- 全局副作用点（顺序敏感，全部原序保留）：`config.AppCfg` 兜底、`tool.SetKnowledgeService`、`chatlocalmodel.SetGlobalRuntimeHost/SetGlobalMediaMaterializer`、`kernelContainer.Workspace.SetGitHandler`、`Kernel.SetContainer`、`ProvisionBundledPlugins`、`wireConversationEventDurableStore`、`tracker/outbox/runtimeQueue/deliveryStore/notification` 的 `InitSchema/AutoMigrate`、workflow reaper/gc 与 gamehost 启动、`extensionRuntime.Kernel.RecoverPackageOperations`、`kernelContainer.Recover`、`chat.SetGlobalArtifactResolver`、`usageStore.SetFinishObserver`。
- 域内 closures 会逃逸到后续域（典型：`newMCPAcquisitionRuntime(..., func() *mcpservice.Runtime { return mcpRuntime })` 在 D4 创建、D6 赋值），因此跨界变量必须以构建器字段（`b.x`）而非每域局部别名承载，避免闭包捕获到过期的局部副本——这是本轮采用「字段前缀」而非「顶部别名+尾部写回」的原因。

### 实际修改与新增（完整路径、符号）

`backend/cmd/server/services.go`：1567 → 604 行。`NewAppServices` 变为：构造 `appServicesBuilder` → 12 个有序域方法调用（失败原样返回）→ `assemble()` → 后置桥接（AgentPlatform/GameMode）→ `wireDeviceMeshAndStartup`（参数改为 `b.*`，顺序与原文逐字一致）。

| 新文件（行数） | 职责域 | 方法 |
|---|---|---|
| `services_build_state.go`（194） | 构建中间态 | `appServicesBuilder`（5 输入 + 116 跨界字段，单一装配暂存，非运行时容器） |
| `services_domain_foundation.go`（168） | 基础存储/模型、图像制品、工作区/媒体/浏览器 | `buildCoreFoundation`、`buildImageAndWorkspaceServices` |
| `services_domain_kernel.go`（274） | MCP 前置、内核容器构建、内核后处理/维护 | `buildMCPPreface`、`buildKernelContainer`、`finalizeKernelServices` |
| `services_domain_interaction_rsi.go`（276） | 交互运行时/管道、RSI 与统一入口、协调恢复与 MCP 绑定 | `buildInteractionRuntime`、`buildRSIAndUnifiedEntry`、`buildRecoveryAndMCPBindings` |
| `services_domain_desktop_pet.go`（266） | 桌面宠物安装/发布/恢复、行为引擎与同步重建 | `buildDesktopPetInstallationReleaseRecovery`、`buildBehaviorAndSync` |
| `services_domain_notification_agent_platform.go`（73） | 通知运行时与 AgentPlatform | `buildNotificationAndAgentPlatform` |
| `services_domain_snapshot.go`（90） | 服务快照组装 | `assemble` |

搬运方式为机械替换 + 编译器驱动收敛：跨界标识符统一替换为 `b.<name>`；含选择器的短声明由 `:=` 收敛为 `=`，并在方法首声明所需 `err/ok/*Err`；跨界 `var x T` 直接删除（字段零值等价）。域内语句、执行顺序、错误字符串、日志、panic 分支逐字保留。

### 行为等价证据

- 字符串字面量多重集比对：原始 96 条 vs 拆分后 96 条，缺失/新增均为空（错误文案、日志、panic 文案逐字不变）。
- 注释集合比对：8 条对 8 条，仅因分域文件顺序不同重排。
- 归一化 token 序列比对（`b.X` 还原为 `X`、屏蔽字符串/注释、剔除注入的 `var` 与末尾 `return nil`）：5407 vs 5154 tokens；过滤「`:=`→`=`」「删除 `var` 声明」两类预期差异后，唯一非域块差异是保留在 `services.go` 的后置桥接/wire 调用块（本就未迁入域文件），域主体零意外差异。
- 内部作用域同名变量检查：`ctx/graphSvc/bootstrap/runtimeProfile/policy` 及全部字段名在嵌套作用域无 `:=`/`var` 重声明，不存在遮蔽误替换。
- 域内 closures 引用的跨界变量（`mcpRuntime`、`kernelContainer`、`chatSvc`、`b.bootstrap` 等）均解析到 builder 字段，逃逸闭包语义与原来同一函数级变量一致。

### 真实用户入口

桌面端启动 `main → NewAppServices → （12 域方法）→ assemble → wireDeviceMeshAndStartup` 仍产出唯一 `AppServices`；插件内核、设备网格、提醒、就绪检查、RSI 进化、桌面宠物行为等入口读取的仍是同一批权威实例。失败分支（readiness、内核 Build panic、identity 加载、workspace 初始化等）逐字保留。

### 测试

- `go build ./...` → exit 0（多轮，含每域落盘后的迭代编译）。
- `go vet ./cmd/server/` → exit 0。
- `go test ./cmd/server -count=1` → **ok 132.949s**（最终轮；此前一轮 ok 134.889s）。
- 交叉编译：`GOOS=android/arm64`、`linux/amd64`、`windows/amd64`（CGO_ENABLED=0）`go build ./cmd/server/` 均 exit 0，覆盖 android/linux 分平台文件的 import 完整性。

### 模拟边界

无 Mock；启动装配测试使用真实 SQLite/内存仓库与既有 Fake 宿主。未启动完整服务、未做真机验证。

### 残余与风险（不隐瞒）

1. **无强拆保留项**：W2-B 登记的 P1–P6 已全部抽出为主入口之上的域方法；未出现收益风险不匹配而回退的段。
2. **自动化导入修剪误伤已修复**：收敛过程中一版按 import 路径匹配的剔除脚本误删了 7 个非目标文件的 import（`desktop_pet_behavior_mesh.go`、`device_agent_router.go`、`task_runtime_adapter.go`、`mesh_chat_runtime_router.go`、`mesh_task_approval_router_test.go`、`device_agent_provider_core_test.go`、`mcp_acquisition_persistence_test.go`），已立即按原限定符恢复并 gofmt。最终这些文件相对之前的工作树仅有 import 分组/别名差异，逻辑零改动；建议主线复核这几个文件的 import diff。
3. `appServicesBuilder` 为 121 字段的大 bundle（与 `internal/extension/kernel/container_build_state.go::kernelBuildState` 同构，属既有施工范式）；它只在构建期存在、不对外暴露、不被其他包引用。若后续需进一步降字段数，可改为按域结果结构体或合并相邻域，但会在并行编辑窗口放大回归面。
4. 每域方法内部保留了原代码的「显式长链」形态（如内核 builder 链），未再细分为阶段函数，避免在 `cmd/server` 仍有其它并行改动时扩大回归面。

---

## 累计正式验收

本子代理不代为计数；C01-03 残余拆分达「已接入待验证」，全局 N/46 由主线按 §8 复核入账。
