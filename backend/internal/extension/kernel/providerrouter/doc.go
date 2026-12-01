// Package providerrouter 把插件服务契约解析为确定性的提供者选择，并保证派发、
// 回执与核验三段证据的自洽：服务图无效时立即失败，选择规则与 plugincontract
// 既有优先级一致，信任顺序不得被低信任胜者破坏，已派发但结果未知的调用禁止重试。
// 包内 trace.go 只负责追踪结构，receipt.go 独占回执存储与 SQL，router.go 负责编排。
package providerrouter
