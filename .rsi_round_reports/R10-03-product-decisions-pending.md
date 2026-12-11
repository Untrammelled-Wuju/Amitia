# RSI 待产品口径决策清单（2026-12-11）

本清单只汇总已由台账登记、但本机无可自主执行路径的产品/架构决策项。每项给出当前事实、候选方案与建议，供一次性裁定；裁定后可直接按方案施工。

## B 域附条件（5 张）

### B11 情绪/关系/画像——psyche 三符号零生产调用方

事实：`internal/psyche/compiler.go:90` `CompilePersonality`、`runtime.go:7` `ModulateRuntime`、`state.go:14` `NewPsycheState` 仅被测试引用；`ModulateRuntime` 内部唯一调用 `CompilePersonality`，整条链不可达。生产实际走 `chat/owned_state_mutation.go:194` 的 `psyche.ApplyEvent`。B11-S01 门禁以 SOURCE_GUARDS 钉住这三个符号为「域库 API」（`scripts/rsi/b11-s01-matrix.mjs:54/61/70`）。

选项：①删除三符号及测试，并同步退役/改锚 B11-S01 守卫（会改变已验收域的证据契约）；②保留为未接线库能力（现状，总表 N/A 登记），维持附条件；③接线到 `owned_state_mutation`（会引入与 ApplyEvent 并行的人格调制路径，改变聊天行为）。

建议：②（现状）。理由：①需先决定该库能力是否移出交付范围，属产品取舍；③改变核心行为且无需求驱动。若你裁定「库能力不做」，再执行①。

### B08 Prompt 拼装与记忆注入——context.prompt 无消费者

事实：`strategy_target_schema.go:89-92` 定义 Consumer.Key=`chat.prompt_assembly`，全仓无注册方；`prompt` 预算链（ApplyBudget/SortSectionsForBudget）生产零调用，B07 已按 N/A 处置死码保留。

选项：①新增「候选→prompt 分段预算」生产接线（新架构工作）；②维持 fail-closed 边界。

建议：需产品确认「是否要做 prompt 级进化」。不做则保持②。

### B26 渠道消息发送——提交入口 SharedCoreAdminOnly

事实：唯一入口 `delivery/submit_handler.go:63` 经 `SharedCoreAdminOnly()` 挂载；builtin/聊天内无渠道发送工具。这是刻意最小授权面。

选项：①维持管理员投递；②另立放权需求并给出角色/授权模型。

建议：需产品确认授权边界；本机无法用测试闭环（放开等于降权）。

### B45 聊天导入与个人数据——serviceID 零登记、真实调用不经 ProviderRouter

事实：`plugincontract/core_descriptors_builtin.go` 仅 `memory.search` 一条 spec；`ChatImportBridge`（`chat_import_bridge.go:34`）与 `mesh_local_chat_management.go:309/:589` 直连 `importbatch.Repository`。

选项：①统一走 ProviderRouter（新架构工作，另立新卡更合适）；②维持直连并保留边界注记。

建议：功能上无必要切换；如需架构统一，另立卡。

### B51 整体性能/可观测——消费面粗粒度

事实：指标/审计接口均 `sharedCoreAdminOnly`（`system/router.go:102`、`:115-120`）；普通用户面仅 attention 时间线。

选项：①新增用户级只读指标/审计接口 + 两端界面；②维持管理员面。

建议：属新需求，需产品排期。

## 后端接线类（R 系列残余）

### R04-05 routecache Lookup/Reconcile 未接真实路由选择

事实：生产仅 `container.go:381` Reset；routecache 的 Lookup/Reconcile/Apply 无生产调用方；启动 Probe 串行；存在偶发事务竞争。

选项：①在路由选择处接入 Lookup/Reconcile 并补并发 Probe 与竞态收口；②维持现路由路径，标记 routecache 为待启用。

建议：属架构方向确认；接入会改变路由行为，需配套回滚与对比基准。

### R07-04 无独立后台探针

事实：健康仅在激活后按需回填（`container_builder.go:3349 kernelActivationHealthBackfill`），无周期探针；未映射模块 fail-open。

选项：①新增周期健康探针 worker；②维持实时 Probe 兜底。

建议：需确认探测频率/资源开销口径。

### R05-03 预算限额未接 HTTP 路由

事实：`UpdateEvolutionBudgetLimit` 生产零调用（仅测试）；`rsi_routes.go` 无 budget 路由。

选项：①新增限额设置/查询 HTTP 接口；②维持管理端内部路径。

建议：需产品确认是否开放给终端用户。

## 环境依赖类（非决策，缺外部条件）

§6 后端吞吐压测：需隔离 data-root 完整栈（当前 `start-all-services.sh:5` 将 DATA_DIR 硬编码到仓库 AmitiaData，且本机服务栈正在运行于 52084，不宜在其上跑破坏性基线）+ 确定性本地 provider + 吞吐型负载器。真机/通用浏览器端到端：`adb devices` 为空、无 Chrome runner；U07/U18、R09-03/R09-05 待设备。
