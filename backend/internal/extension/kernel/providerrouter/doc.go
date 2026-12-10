// Package providerrouter 把插件服务契约解析为确定性的提供者选择，并保证派发、
// 回执与核验三段证据的自洽：服务图无效时立即失败，选择规则与 plugincontract
// 既有优先级一致，信任顺序不得被低信任胜者破坏，已派发但结果未知的调用禁止重试。
// 同一 scopeKey+idempotencyKey 下 service/contractHash/scope/input 指纹必须一致，
// 冲突即拒绝且不得复用旧结果；只读语义只收紧不放宽，必须由可信装配通过
// RouterConfig.ReadOnlyOf 声明，缺失声明时按有副作用处理。
// 生产装配还必须注入 RouterConfig.HostHealth：候选健康以真实宿主 readiness/健康、
// 熔断、安装状态与当前稳定 generation 为准，注册记录本身不得作为健康证据；
// 未注入 HostHealth 时仅回退到 HealthCheck（既有装配与测试兼容路径）。
// 包内 trace.go 只负责追踪结构，receipt.go 独占回执存储与 SQL，guard.go 负责请求
// 指纹与只读判定，router.go 负责编排。business_caller.go 是 Owner 边界（内核
// ProviderInvoker / host.provider.invoke）的真实适配器：可替代服务经 Router 派发，
// 未声明服务直连内部方法；适配器刻意不实现 DirectCaller 接口，从类型与运行时两层
// 拒绝 adapter→自身递归。
package providerrouter
