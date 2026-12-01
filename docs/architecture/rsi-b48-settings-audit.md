# B48-S01 Web 设置入口审计

状态：IN_PROGRESS。此文件记录当前可证实的入口和缺口，不代表设置域已完成接管或验收。

运行 `AmitiaData/node/bin/node scripts/rsi/b48-s01-inventory.mjs` 可读取当前路由表，输出 `/settings` 域的路由、组件路径、各文件 SHA-256 以及尚未完成的操作级映射。2026-12-01 的静态检查识别到 27 条路由，组件文件均存在；27 条均保留 UNMAPPED。设置导航还指向 `/storage`、`/runtime-debug`、`/decision-viz` 和 `/long-running`，这些入口不属于 `/settings` 路径前缀，需要单独追踪。

| 入口 | 已核对调用 | 状态与未完成项 |
| --- | --- | --- |
| `/settings` | `SettingsView.vue` 使用 `settingsGroups` 导航、`router-view` 和多个 `ExtensionSlot` | 插槽能承载扩展内容，但不能证明页面中的设置操作已经通过 Provider 执行；操作级权限及回退待核实 |
| `/settings/advanced` | `AdvancedSystemView.vue` 请求审计、运行状态、日志、使用统计、安全配置和 Shadow 接口；`system/router.go` 对多项接口声明 `sharedCoreAdminOnly()` | 需逐项核对后端状态所有者、设备作用域与运行时鉴权；`safe()` 将读取错误记录到控制台后返回替代值，界面没有展示完整原始错误 |
| `/settings/model/*` | `useModelConfig.ts` 使用 `useCoreConfigurationAccess` 取得配置上下文，修改请求携带 Core 和策略版本信息 | 需按模型类型追踪后端接口与权限；测试请求的捕获路径把界面结果替换为“请求失败”，没有展示完整原始错误 |
| `/settings/system` | `SystemSettingsPanel.vue` 引用 `ChatInputSettings` 和 `TimeoutSettings` | 子组件的操作、状态所有者和接口待追踪 |
| `/settings/theme` | `ThemeSettingsView.vue` 使用主题 composable、子组件与 `executeStyleCommand` | 样式命令和持久化路径待追踪 |
| 其他设置路由与导航入口 | 组件路径可由清单脚本获取 | 页面内部操作、间接调用、权限、状态所有者、副作用及保底路径待逐项追踪 |

现有 `scripts/rsi/lib/entry-scan-ui.mjs` 的锚点扫描只接受 `.ts` 和 `.tsx`，不能单独证明 Vue 设置页面的操作覆盖。路由数量仅代表路由清单，不是业务入口覆盖率。路由自身未声明 `requiresAuth` 也不等于没有权限保护，必须结合父路由和守卫判断。

## 2026-12-01 依赖追踪实现

清单脚本现在使用项目内 TypeScript 和 Vue SFC 解析器提取静态导入、重新导出、字面量动态导入及候选请求调用；递归过程按文件去重，循环引用不会重复展开。Vue 模板和注释不会被当作脚本调用。跨行请求保留源码行号；模板字符串或变量 URL 保留完整调用表达式并标记 dynamic，不猜测实际端点。语法错误向上返回完整解析诊断；无法解析的本地引用逐条保留原因。

当前 27 条设置路由均产出依赖追踪结果，关联源码合计 512 个文件。`/settings/system` 的依赖图有 20 个文件、7 处候选请求调用，其中 `TimeoutSettings.vue` 明确包含 `/api/runtime/timeout/config` 的 GET 与 PUT，另 5 处位于通用 API 包装函数。目录外的 `front/package.json` 引用明确记录为未解析项。

依赖图表示模块引用关系，不表示运行时函数可达性。共享扩展宿主使部分页面关联到 512 个文件，因此不能将其候选请求全部归为该页面的业务操作。下一步仍需将模板事件、实际执行函数、参数来源与后端 Owner 逐项对应；请求方法名相同也不证明调用目标就是 HTTP 客户端。所有候选请求继续保持 UNMAPPED。

验证命令：`AmitiaData/node/bin/node --test scripts/rsi/__tests__/b48-s01-inventory.test.mjs`，5 项通过，涵盖 Vue 注释及模板排除、Unicode 与行号、跨行泛型调用、动态 URL、动态导入和重新导出、语法错误、循环依赖、缺失引用及越界引用。使用当前工作区执行全部 27 条路由追踪成功；这不替代页面与接口运行验证。

入口审计及超时验证阶段未修改生产实现；后续已修复回车发送偏好的错误展示与恢复路径，详见末节。当前已执行超时设置的组件请求模拟与临时数据库后端入口验证；其余页面、已启动应用及完整关闭态对照尚未验证，不得将本卡标记为 PASSED。

## 通用设置操作矩阵

以下为已人工核对的源码链路，未通过接口或浏览器运行验收。状态均为 SOURCE_TRACED，不能据此宣称插件接管成功。

| 操作 | 触发与函数 | 请求或存储 | 状态 Owner 与权限证据 | 错误与恢复边界 |
| --- | --- | --- | --- | --- |
| 读取超时设置 | `TimeoutSettings.vue` 挂载或重新加载按钮 → `load()` | GET `/api/runtime/timeout/config` | `system/router.go` → `sharedCoreAdminOnly()` → `Handler.TimeoutSettings` → `timeoutpolicy.Current()`；后端运行时策略是读取来源 | 前端使用 `originalErrorText` 展示原始错误；失败时禁止编辑并允许重新加载 |
| 保存超时设置 | `TimeoutSettings.vue` 保存按钮 → `save()` | PUT `/api/runtime/timeout/config`，输入 disabled/seconds | `Handler.UpdateTimeoutSettings` 校验输入 → `UpdateTimeoutSettingsContext` → `configwrite.TransactionAndApply` → `SettingsStore.Upsert(operation_timeout_policy)`，事务成功后 `timeoutpolicy.Configure`；路由声明管理员守卫 | 前端显示原始错误，服务返回底层错误；处理器将服务错误转为文本响应，完整错误链是否保留待审计；未验证超时后重复提交语义 |
| 更新浏览器超时缓存 | 超时读取或保存成功后 → `setOperationTimeout` | 按响应 `baseURL` 写入前端 Map | `front/src/runtime/operation-timeout.ts`；浏览器进程缓存，不能替代后端持久化归属 | 输入不合法时函数不写入；不存在错误返回，需核对是否需要显式拒绝 |
| 回车发送开关 | `ChatInputSettings.vue` 的 `update:model-value` → `update` → `setSendOnEnter` | localStorage `amitia.chat.send-on-enter.desktop.v1`，随后更新共享 ref | `useChatInputPreference.ts`；浏览器本地偏好，没有后端设置请求 | 写入抛错由组件捕获，但界面只显示 message，完整链与堆栈未展示；初始读取抛错只记录控制台并返回 true，属于待修复吞错路径 |

补充缺口：`backend/internal/system/timeout_settings.go` 的 `loadTimeoutSettings` 在 JSON 解析或值校验失败时直接保留默认值，没有向上返回错误。修复前需要结合初始化调用方与策略加载整体路径分析。以上审计发现尚未修改生产实现。

清单工具现在输出 Vue 模板事件的原始表达式、修饰符、动态事件名标记和源码行号，并在候选请求中记录最近所属函数。通用设置依赖图提取到 12 个显式事件和 7 处候选请求；其中请求包装函数属于共享依赖。`v-model` 的隐式更新已在后续清单中单独列出，跨文件函数调用与函数别名尚未自动关联，不能用显式事件数量作为完整操作数量。

新增事件解析验证后，定向测试为 6 项通过；27 条设置路由的当前源码解析成功。待完成模板到函数的跨文件对应、接口模拟、权限拒绝和副作用故障验证后，才能申请本卡验收。

## 超时设置组件交互验证

新增 `front/src/__tests__/timeoutSettingsAudit.test.ts`，使用真实 `TimeoutSettings.vue` 与 Element Plus 组件，通过模拟 `apiClient` 验证以下行为：

- 挂载时只发起一次 GET `/api/runtime/timeout/config`；保存只提交一次当前 disabled/seconds，随后使用服务返回值更新该 backend 的超时缓存。
- 读取请求失败时，详情区域保留原始 message、cause 和 stack；点击“重新加载”成功后恢复保存入口。
- 保存请求未返回时再次点击不会重复发起 PUT；保存失败时，详情区域保留原始 message、cause 和 stack。

命令：在 `front` 目录执行 `../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run src/__tests__/timeoutSettingsAudit.test.ts`。结果：1 个文件、3 项测试通过，exit 0。首轮使用了当前 Vitest 不提供的断言方法，1 项失败；改用当前版本支持的调用次数及参数断言后重跑全部通过，没有修改生产组件。

上述证据只覆盖浏览器组件与模拟 API 的交互，不能证明真实后端授权、事务、持久化或插件调用回执。矩阵中超时设置的读取与保存增加 COMPONENT_VERIFIED 证据，后端仍为 SOURCE_TRACED。B48-S01 总体继续保持 IN_PROGRESS。

## 超时设置后端入口验证

新增 `backend/internal/system/b48_timeout_endpoint_test.go`，通过 `RegisterSystemRouter` 装配实际路由及服务，用 `httptest` 模拟 HTTP 请求。数据库来自 `newSetupServiceTest` 的 `t.TempDir()` SQLite 文件；测试未启动服务或监听网络端口，也未读取生产 app.db。

验证内容：无身份的 GET/PUT 返回 403；无管理员权限的身份 PUT 返回 403；管理员请求指定错误 Core 返回 409；残缺 JSON 和非法 seconds=31 返回 400。这些拒绝路径之后，运行时策略保持默认值，数据库不存在超时设置记录。合法 PUT 将 disabled=true/seconds=300 持久化，并返回对应策略头；重设测试进程内策略再从同一临时库加载后，实际 GET 返回保存值。测试退出前恢复原运行时策略。

命令：在 `backend` 执行 `go test ./internal/system -run '^TestB48TimeoutEndpoint$' -count=1`，exit 0。此次只运行新增入口测试，没有运行整个 system 测试包的用例。

超时读写后端增加 ENDPOINT_VERIFIED（隔离路由与临时数据库）证据。尚未覆盖真实应用登录链路、远程管理员策略变更、数据库故障、断连产生的未知结果或插件 Provider 回执，因此 B48-S01 整体仍为 IN_PROGRESS，B48-S02—S04 未完成。

## 页面自身入口分母

脚本的 `entryFiles` 单独列出路由直接引用的组件，以及 `views/settings`、`views/model-config` 两个目录下全部 Vue/TS/JS 源码，避免将共享依赖中的事件误计为页面自身入口。无直接路由引用的子组件、composable 和历史未核实页面仍保留在清单中，不推断为无效代码。`externalRoutes` 列出设置导航指向的四个外部路径及实际组件，均已定位文件：

| 路径 | 实际组件 |
| --- | --- |
| `/decision-viz` | `views/decision-viz/DecisionVizView.vue` |
| `/long-running` | `views/long-running/LongRunningView.vue` |
| `/runtime-debug` | `views/runtime-debug/RuntimeDebugView.vue` |
| `/storage` | `views/chat-cleanup/ChatCleanupView.vue` |

当前 entryFiles 合计 40 个文件，包含 197 个显式事件、163 个模型绑定、34 个生命周期或观察器调用、88 处候选请求。统计不包含这些文件之外子组件的自身入口，递归依赖清单仍在 `traces` 中单独提供，不能把此数量宣称为完整业务操作覆盖率。

模型绑定保留表达式、参数、动态参数标记与修饰符；生命周期及观察器保留调用表达式与行号。所有模型、事件、候选请求继续为 UNMAPPED，每个入口文件的 stateOwner、permissions、sideEffects 和 fallback 明确为 UNMAPPED。需要核实函数别名、调用可达性及实际权限后才能改变这些状态。命名匹配到 watch 或 onMounted 也不证明绑定来源是 Vue API。

新增隐式模型与生命周期解析测试后，7 项定向测试全部通过。当前 31 个导航目标均生成递归追踪结果，所有目标组件存在。该次清单修改未改生产路由及 UI。

## 回车发送偏好错误路径修复

基于上文已核实的存储读写链路，修改原有 `useChatInputPreference` 和 `ChatInputSettings`，复用 `originalErrorText`，没有新增偏好存储或迁移格式。读取失败时通过共享只读错误状态向调用者暴露原始错误对象；设置界面禁用未确认的开关，提供原始错误详情和重新加载入口。写入失败保留内存中的原值，向调用者重抛同一错误对象，同时保留详情供界面查看；重新加载成功后恢复存储实际值并清除错误。

验证命令：在 front 目录执行 `../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run src/__tests__/chatInputSettingsError.test.ts src/__tests__/chatInputPreference.test.ts`，2 个文件、6 项通过；`../AmitiaData/node/bin/node node_modules/vue-tsc/bin/vue-tsc.js --noEmit`，exit 0。测试覆盖读取拒绝、错误对象及 cause 保留、错误期间禁止写入、重新加载、写入失败不改变原值、界面显示 stack 与 cause，以及既有存储共享和 Enter 快捷键规则。

交叉核对范围为此偏好的 load、setSendOnEnter、reloadPreference 与组件 update 路径：已删除仅 console.error 后隐式默认的展示方式，读错误保留在状态中，写错误同时保留并原样重抛，组件提供完整原始错误详情。内存偏好在错误期间仍保留既有值或初始值；聊天输入消费者的后续处理已在下一节补齐。

本次仅前端源码修复，按项目规则使用热更新，不重启完整服务。未修改管理端或后端生产源码，B48-S01 继续保持 IN_PROGRESS。

## 聊天输入消费端闭环

全仓搜索确认此偏好的 Vue 使用方为 `ChatInputSettings.vue` 和 `ChatInput.vue`。后者现已读取同一份 preferenceError；错误存在时显示完整原始错误详情及重新加载入口，暂停 Enter 自动发送，发送按钮继续可用。发送按钮的提示也不再把未确认的偏好标为 Enter 发送。重新加载成功后依照存储实际值恢复快捷键。

`chatInputComposerPicker.test.ts` 新增实际组件测试，通过存储读取失败复现错误，然后验证界面保留 message、cause、stack，Enter 不产生 send，点击发送按钮产生 send，重新加载后错误区消失且 Enter 恢复。命令：在 front 执行 `../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run src/__tests__/chatInputComposerPicker.test.ts src/__tests__/chatInputPreference.test.ts src/__tests__/chatInputSettingsError.test.ts`，3 个文件、13 项通过。

此闭环只针对回车发送偏好，不能据此宣称其他设置操作已完成错误治理或 Provider 接管。完整 B48 验收仍未完成。

## 高级设置批量读取错误修复

已修改原 `AdvancedSystemView.vue` 的读取路径：删除 safe 包装器及 18 处空数据或固定失败文案替代，改为 Promise.allSettled 等待全部请求结果；每个失败结果保留接口路径与原始 reason，并通过 originalErrorText 展示完整内容。读取开始时关闭操作页面，只有全部读取成功才应用结果并开放页面。读取中、读取失败时均不会显示基于默认值或上次状态的保存入口。重复刷新由 loading 守卫阻止并发加载。

新增 `advancedSettingsLoad.test.ts`，实际挂载高级设置组件并模拟 API。修改前两项均失败，确认没有原始错误详情且加载时可操作页面仍存在；修改后两项通过。覆盖两个接口同时失败的 message/cause/stack/detail/reason 展示、失败不提供写入口、刷新恢复，以及等待期间不展示保存入口且不会重复发起一批请求。命令：front 目录 `../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run src/__tests__/advancedSettingsLoad.test.ts`。

本次检查范围为批量读取与展示路径；页面写操作的完整错误处理仍待独立核对。本次没有声称高级设置的全部错误路径或 B48 接管已经完成。前文清单数量为修复前源码快照，读取端点改用路径数组后，静态候选请求数量会变化，不代表操作增减。

## 高级设置操作错误与范围核对

`AdvancedSystemView.vue` 的保存、清空、日志文件查看与 Shadow 操作现在共用页面级请求守卫。执行期间锁定操作入口和刷新按钮。确认框取消或关闭时不发请求，其他确认异常与 API 拒绝保留原始错误对象，由页面展示请求方法、路径及完整错误详情。操作成功后的状态读取沿用独立的批量读取错误区，手动刷新只执行 GET，避免重放已成功的写请求。

| 操作 | 已核对的现有后端入口与所有者 |
| --- | --- |
| 保存审计、访问安全 | `PUT /api/audit/settings`、`PUT /api/security/access-config` 使用 `sharedCoreAdminOnly()`，由 `updateAdministratorSettings` 转入既有上下文事务，更新应用设置 |
| 保存情绪检测 | `PUT /api/config/mood-detection` 使用 `sharedCoreAdminOnly()`，由 `MoodDetectionConfig` 转入 `UpdateMoodDetectionConfigContext` |
| 清空审计和模型错误 | `DELETE /api/audit/logs`、`DELETE /api/logs/model-errors` 使用 `sharedCoreAdminOnly()`，由 `AdministratorActionContext` 分别删除认证空间内的审计事件、清理符合条件的本机日志行 |
| 清空统计 | `DELETE /api/usage/clear` 经 `usageAccess` 和 `UsageClear` 核对当前身份与预期 Core、设备范围，`ModelUsageStore.Clear` 只推进统计基线 |
| 查看日志文件 | `GET /api/logs/files/:name` 使用 `sharedCoreAdminOnly()`，读取运行时日志尾部 |
| 启停、推进、短负载模拟 | `RegisterShadowRouter` 的四条 POST 使用 `sharedCoreAdminOnly()`，调用 `ShadowModeStart`、`ShadowModeStop`、`ShadowModePhaseAdvance`、`ShadowModeLoadSim` |

交叉审计覆盖确认、请求、结果刷新和页面展示。测试使用模拟接口，覆盖重复保存和刷新拦截、取消确认、服务拒绝原文、统计范围缺失或明确指向设备，以及 Shadow 推进后的只读恢复。前端 3 个相关文件共 11 项通过，`vue-tsc --noEmit` 通过。后端现有定向用例 `TestUsageHTTPDeviceIsolationAndStaleReset`、`TestUpdateMoodDetectionRejectsOutOfRangeThreshold`、`TestShadowModeStart`、`TestShadowModeStop`、`TestShadowModeLoadSim` 通过。入口清单 7 项测试通过，实际扫描产出 27 条设置路由和 4 条外部导航路由的追踪结果。

B48-S01 仍为 IN_PROGRESS。真实浏览器与生产路由的联调、其余设置页操作覆盖及 Provider 接管证据仍待验证。源码核对还显示日志文件读取将底层读取错误改写成 HTTP 200 文本，Shadow 短负载模拟只记录 JSON 解析错误后继续执行。这两处后端行为需另行验证和修复。

## 日志读取与 Shadow 参数错误验证

通过实际 Gin 路由与隔离测试目录复现了缺失日志返回 200、畸形启动请求改变 Shadow 状态、畸形模拟请求返回执行结果。日志文件服务现在向路由传递原始文件系统错误，由路由映射 HTTP 状态并返回原始 `error` 字段。普通文件和空文件仍以文本返回，尾部预览保持 50,000 字节上限。测试覆盖无管理员权限、缺失文件、非普通文件和非法文件名，确认未授权响应不包含本地日志路径。

Shadow 启动与短负载模拟现在先校验可选的完整 JSON 对象。请求体缺省时仍使用默认值。畸形请求、类型错误、尾随 JSON 或 `null` 返回 400，原始解析错误直接进入响应，状态更新和模拟执行均在校验之后。测试确认异常启动未改变状态，异常模拟未返回结果，合法模拟仍可使用参数。配置写入的陈旧授权拒绝测试通过。

定向验证使用 `GIN_MODE=test go test ./internal/system ./internal/configwrite -run '^(TestLog.*|TestParseLogLimitDefaultsAndCapsAtTwoHundred|TestShadowMode.*|TestConfigurationAdministratorActionsRejectExpiredScopeBeforeSQLFilesAndMemory)$' -count=1`。从当前源码构建临时 Core 并完整启动桌面开发栈，通过 `AMITIA_DEV_CORE_PATH` 使用本次构建。首次启动遇到 Corepack 选错 pnpm 版本，改用缓存中的项目指定版本 11.17.0 后启动成功。前端、`/api/health` 和 `/readyz` 返回 200，Core 已就绪，Qdrant 和 SurrealDB 正常监听。认证后的只读请求确认缺失日志返回 404，正文保留了原始文件系统错误。Shadow 异常写请求仅在隔离路由测试中执行。B48-S01 整体继续保持 IN_PROGRESS。

## 模型设置连接测试入口

Web 和 Electron 的五个共享页面由 `ConfigCardList` 的测试按钮进入 `useModelConfig.testConfig(id)`，输入来自当前列表的配置 ID，输出经 `TestResultDialog` 展示。云端请求携带列表所属 Core 与配置权限版本，六条测试路由均由 `SharedCoreAdminOnly()` 保护。模型配置、凭据和探测执行由当前 Core 的各自业务服务持有。以下条目为源码追踪，真实 Provider 小流量探测和接管证据仍待验证。

| 页面 | HTTP 入口与实现 | 实际行为 |
| --- | --- | --- |
| `/settings/model/llm` | `POST /api/model/configs/:id/test` → `chat.Handler.TestModel` | 读取配置，探测远端模型列表或本地嵌入模型；部分失败通过响应数据的 `success: false` 返回 |
| `/settings/model/vision` | `POST /api/vision/configs/:id/test` → `vision.Handler.TestConnection` | 主模型接管视觉时拒绝独立探测；其余路径使用已存配置请求视觉提供商 |
| `/settings/model/embedding` | `POST /api/embedding/configs/:id/test` → `embedding_config.Handler.TestConnection` | 使用已存配置发出向量请求并返回耗时或提供商错误 |
| `/settings/model/imagegen` | `POST /api/imagegen/configs/:id/test` → `imagegen.Handler.TestConnection` | 由现有注册表选择提供商，执行连接探测或配置校验；探测可能请求生成图片 |
| `/settings/model/voice` | `POST /api/tts/configs/:id/test` → `tts.Handler.Test` | 调用实际语音合成，成功后调用配置更新；接口不返回探测耗时 |
| `/settings/model/asr` | `POST /api/asr/configs/:id/test` → `asr.Handler.Test` | 独立页面入口。当前服务只读取配置并校验凭据是否填写；实际识别由 `/api/asr/upload`、`/api/asr/submit`、`/api/asr/query` 承担，涉及临时文件和异步任务 |

五个共享页面现在统一保留请求拒绝、业务失败和后续列表刷新异常。刷新异常在同一个对话框独立展示，连接结果仍保留。页面串行提交测试，Core 或权限上下文变化时清除旧回执，后续刷新继续核对原上下文。交叉审计覆盖配置权限验证、视觉接管检查、测试请求、返回值映射及结果后的列表刷新。当前前端只能展示它收到的错误，后端已经替换或截断的错误需在对应服务另查。

`modelConnectionTest.test.ts` 共 4 项通过，覆盖原始响应及 cause/stack、业务失败、刷新失败不改写成功结果、重复点击与跨 Core 回执隔离。`modelSettingsSlots.test.ts` 的 1 项通过，`vue-tsc --noEmit` 通过。使用现有 Vite 进程读取更新后的组件模块成功。测试接口使用模拟，未调用实际模型提供商。B48-S01 仍为 IN_PROGRESS，配置增删改、ASR 音频测试等入口还需单独对账。

## ASR 设置配置检查与音频测试

| 页面入口与输入 | API 与状态归属 | 副作用及边界 |
| --- | --- | --- |
| 挂载或刷新配置列表 | `GET /api/asr/configs` 读取 Core 的 ASR repository，响应只携带凭据是否已填写。`GET /api/asr/providers` 读取提供商目录 | 配置列表绑定当前 Core；权限验证失败在页面保留原始错误 |
| 检查配置，输入当前列表选中的 ID | `POST /api/asr/configs/:id/test` → `Handler.Test` → `TestConnection` | 读取指定配置并检查凭据条件，未发识别请求。页面按实际行为显示「检查配置」 |
| 上传并识别，输入音频和可选语言 | `POST /api/asr/upload` → `POST /api/asr/submit` | Core 写入音频临时文件，再使用当时启用的 ASR 配置提交识别任务；页面记录返回的任务 ID，不自动重发上传或提交 |
| 按任务 ID 查看识别状态 | `GET /api/asr/query` → `QueryTask` | 同步任务的进程内结果读取后删除；其他任务查询提供商。任务结束或查询异常后停止，页面显示识别状态、文本或原始错误 |
| 新增、保存、启用、删除配置 | `POST /api/asr/configs`、`PUT /api/asr/configs/:id`、`POST /api/asr/configs/:id/activate`、`DELETE /api/asr/configs/:id` → `Handler.configurationService` → ASR repository | 写入当前 Core；保存后启用是独立请求，可能产生部分成功。该写入流程本轮仅完成源码追踪 |

在真实 Vue 页面和模拟接口上复现了任务首次查询成功后仍发出第二次请求、查询超时窗口内并发请求，以及配置检查被标为连接测试。修复后每次查询完成再安排下一次，终止状态和错误不会继续轮询。配置检查与音频识别各自展示原始响应和异常链。上传、提交、查询复用当前 Core 和配置权限校验，切换 Core 或离开页面会清理计时器和旧回执；已经送达服务端的请求仍由服务端处理。

4 个相关前端测试文件共 24 项通过，`vue-tsc --noEmit` 通过。新回归验证了首次成功只读一次、慢查询串行、异常停止与原始错误、配置检查的请求作用域，以及上传期间切换 Core 后不提交旧音频。入口清单 7 项测试通过，扫描产出 27 条设置路由、4 条外部路由的追踪结果。运行中的 Vite 已提供更新模块。未上传真实音频或调用提供商。B48-S01 仍为 IN_PROGRESS，同一 Core 内切换启用配置时的任务归属仍由当前服务端逻辑决定，尚无按提交时配置固定的验收证据。

## ASR 配置写入与启用事务

使用与设置表单相同的 JSON 请求和基线 SQLite 表结构复现了 `PUT /api/asr/configs/:id` 返回成功后存在两条启用记录。GORM 写入了 `isActive`，而事务中的互斥判断读取 `is_active`。HTTP 更新现在显式校验可选字段，并映射到既有仓库的列名。`isActive: 1` 由 `repository.Update` 在同一事务中关闭旧记录并更新目标记录，`Create` 沿用已有事务。省略 API Key 时保留原凭据，响应仅返回是否已配置；Flutter 调用方使用相同的字段和 0/1 值，已核对源码。

Web 新增及编辑均通过一次请求保存启用状态，单独点击「启用」继续调用既有入口。编辑使用打开表单时的 Core 和配置权限版本，启用、删除使用列表所属作用域。请求进行中禁用重复写入。删除取消或确认过程中切换 Core 时不会发送旧请求。写入失败保留表单和原始错误，成功后的列表读取失败仍由刷新路径单独展示。

5 项后端定向用例通过，覆盖实际更新处理器、非法启用值原始校验错误、唯一启用结果、凭据保留、陈旧权限拒绝和事务回滚。2 个前端定向文件共 23 项通过，`vue-tsc --noEmit` 通过。完整项目使用本轮源码构建的临时 Core 重启，`/readyz` 返回 8 项就绪，认证读取 `/api/asr/configs` 返回 200 且不含凭据。写入验证使用隔离数据库。B48-S01 仍为 IN_PROGRESS，跨平台写入联调与 ASR 任务的同 Core 配置归属尚未验收。

## ASR 测试任务的供应商归属

在实际 Gin 路由、独立 SQLite 和模拟供应商上复现了同一个 Core 更换默认配置后，已有任务被送往替代供应商查询。现有 `/api/asr/submit` 和 `/api/asr/query` 继续使用 `taskId`，其值改由 Core 生成。Core 在内存中将任务关联到发起空间、设备及提交时实际采用的供应商配置和上游任务 ID。查询复用 `QueryTask`，无需再次读取默认配置。任务完成后释放关联信息；未完成的关联保留最多 10 分钟，单个 Core 同时最多受理 128 项测试任务。Core 重启失去这些进程内关联。

隔离用例验证了默认配置切换后的处理中与成功回执都来自原供应商，另一设备和终态后的重复查询均被拒绝，没有请求替代供应商。另一个用例验证单任务查询互斥与一次性结果及时释放。`go test ./internal/asr -count=1` 及 `go test -race ./internal/asr -run '^TestASRTestTask' -count=1` 通过。完整项目已用本轮源码重启，Core 8 项就绪，前端正常；运行中使用本机认证验证了不存在的任务直接返回错误。未提交真实 ASR 音频，未调用真实供应商，Flutter 消费路径仅核对了请求响应契约。B48-S01 仍为 IN_PROGRESS。

## 外观设置入口与样式提交

| 页面触发 | 真实入口与状态归属 | 写入与恢复边界 |
| --- | --- | --- |
| 主题模式、字体大小、主色、圆角、动态效果和减少动画 | `ThemeSettingsView` → `useTheme` → DOM/CSS 变量及 `localStorage` 的 `ai-companion-theme`、`ai-companion-appearance` | 当前 Web/Electron 渲染器的本地外观设置。所用 `loadFromServer` 实际执行本地应用与持久化；页面未调用 Core `/api/theme` |
| 自定义配色和预览 | `CustomThemeSettings` → `useTheme.setCustomPalette` 与颜色对比度计算 | 保存配色时写本地外观；预览从当前配色计算，保存失败回退配色并显示原始错误 |
| 聊天消息外观、头像、姓名、头像形状 | `ChatAppearanceSettings` → `useChatAppearancePreference` | 各偏好保存到本地键，样式文档恢复不会覆盖这些独立偏好 |
| 背景文件、启停、透明度、模糊与清除 | `BackgroundSettings` → `useBackgroundPreference` → `backgroundStorage` IndexedDB | 背景媒体与设置在本地读写；样式命令可保存和恢复背景快照 |
| 撤销与恢复默认样式 | `ThemeSettingsView` → `executeStyleCommand` → `styleProfile`、`styleRuntime`、主题和背景存储 | 由本地样式版本、规则文档与历史决定；页面提供完整错误详情 |
| UI Host 检查、预览和确认 | Core `ExecuteAppearanceCommand` 限定发起空间及设备的唯一就绪会话 → `ui_style_command` → `useUIHostSSE` → `executeStyleCommand` 或确认后的 `commitStyleCommandPreview` | 快照和应用状态归当前渲染器所有；回执绑定客户端和会话。检查不再触发主题持久化 |

复现了两个相同版本的并发命令都写入、恢复错误覆盖原始命令错误、确认卡片的响应式代理无法被 `structuredClone` 复制。样式命令和预览提交现在共用串行入口，排到执行时才检查版本；操作与恢复均失败时保留两个异常。审批队列保留原始快照，用户确认后等待提交结果，避免审批计时器在本地执行期间报告拒绝。设置页、确认卡片和 UI Host 的样式错误回执使用同一原始错误格式。

6 个前端文件共 46 项测试通过，`vue-tsc --noEmit` 通过。入口清单 7 项通过，运行中的 Vite 返回更新后的主题模块。组件测试验证了同版本竞争、过期审批期间的提交结果、原始错误链以及真实样式快照提交。跨窗口协调、Core 等待期限与页面确认期限对齐、真实设备 SSE 回执及 Provider 接管仍未验收。B48-S01 继续保持 IN_PROGRESS。

## 样式命令确认期限与过期拒绝

隔离测试复现了 SSE 的 90 秒有效期与 Core 的 85 秒响应等待不一致，以及 Web 排队请求未按 Core 截止时间失效。Core 现在先建立等待上下文，再把实际截止时间写入样式事件的 `expiresAt`。调用上下文有更早的截止时间时，SSE 沿用该时间。响应进入 Core 时也重新检查等待上下文。

Web/Electron UI Host 读取同一截止时间。待确认条目从接收起计时，排队和失败后的再次确认都不延长原期限。处理已经确认的命令时，会在执行队列中重新核对期限并在写入前检查；到期的命令不会开始改动。已开始的操作仍按现有执行或回滚路径收尾。Flutter 已核对接收侧会读取 SSE 有效期，未验证其执行阶段的过期行为。

后端 `TestAppearance` 与 `TestBindAppearance` 定向测试、5 个前端文件共 43 项测试及 `vue-tsc --noEmit` 均通过。完整项目已用本轮源码重启，Core 8 项就绪，Vite 提供更新后的 UI Host 模块。跨设备实机 SSE 回执、进程间时钟偏差和早于截止时间的远程取消仍未验收。B48-S01 继续保持 IN_PROGRESS。

## Flutter 样式执行期限

Flutter UI Host 从 Core 样式事件解析 `expiresAt`，传入现有 `UIStyleCommandService`。服务在进入执行、初始化完成和首次持久化样式历史前核对截止时间。历史写入检查失败时，保存的撤销条目仍可用。远程样式命令与本地恢复通过同一服务实例串行执行；写入匹配当前版本，`0` 只匹配初始版本。事件解析或执行错误的回执保留原始错误文本和堆栈。

修改前复现了两条同时提交的版本 `0` 命令都写入成功。修改后 3 个 Flutter 定向测试文件共 24 项通过，涵盖同版本并发、初始化与排队期间过期时无状态写入、历史写入拒绝后保留撤销条目，以及队列在失败后仍可执行下一条命令。定向 `dart analyze` 无错误或警告，仍报告当前源文件已有的 `avoid_print` 信息级提示。本轮未构建或安装 APK，未验证真机 SSE 往返、远程取消及跨设备时钟差异。B48-S01 保持 IN_PROGRESS。
