import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, runCard, sourceHash } from './lib/b-series.mjs'
import {
  RETIRED_PATHS,
  findTokenHits,
  readSource,
  requiredTokenProblems,
  retiredPathProblems
} from './lib/chat-import-retirement.mjs'

export const EXIT_E2E = EXIT_FACES.E2E

export const CARD_ID = 'B45-S04'

export const TRACE_GROUPS = [
  {
    id: 'web-entry',
    files: {
      'front/src/router/builtinRoutes.ts': ['/import', 'chat-import', 'ChatImportView'],
      'front/src/navigation/settings-navigation.ts': ['/import', '聊天导入'],
      'front/src/components/SearchModal.vue': ['导入记录', '/import'],
      'front/src/views/dashboard/composables/useDashboardData.ts': ['/api/imports'],
      'front/src/runtime/runtime-adapter.ts': ['/api/imports']
    }
  },
  {
    id: 'mobile-entry',
    files: {
      'mobile_app/lib/app/app_routes.dart': ['chatImport', '/chat-import'],
      'mobile_app/lib/core/settings/settings_navigation.dart': ['chatImport', '聊天导入'],
      'mobile_app/lib/core/ui_runtime/routing/builtin_route_catalog.dart': ['chat-import', 'ChatImportPage'],
      'mobile_app/lib/core/ui_runtime/mobile_native_page_host.dart': ['chat-import', 'ChatImportPage'],
      'mobile_app/lib/core/ui_runtime/ui_route_registry.dart': ['chatImport'],
      'mobile_app/lib/core/backend_transport/routed_backend_service_api.dart': ['/api/imports'],
      'mobile_app/lib/features/dashboard/presentation/pages/dashboard_page.dart': ['/api/imports', '最近导入']
    }
  },
  {
    id: 'http-and-host',
    files: {
      'backend/internal/system/router.go': ['registerChatImportRoutes', '/imports'],
      'backend/cmd/server/device_agent_router.go': ['RegisterDeviceChatImportRoutes'],
      'backend/cmd/server/router.go': ['ChatImport', 'chatImportHostAdapter']
    }
  },
  {
    id: 'cross-device-and-data',
    files: {
      'backend/cmd/server/mesh_chat_management_router.go': ['from-import', 'import-promoted'],
      'backend/cmd/server/mesh_local_chat_management.go': ['manageImportBatch', 'importbatch', 'ImportBatchID'],
      'backend/internal/devicemesh/business/chat_management.go': ['commitImportedChat', 'from-import', 'ImportBatchID'],
      'backend/internal/devicemesh/coordination/chat_management.go': ['ImportBatchID', 'importBatchId'],
      'backend/internal/migration/baseline.sql': ['chat_import_batches', 'chat_import_items']
    }
  }
]

export const EVIDENCE_ROWS = [
  '端到端负向追踪：Web/Flutter 入口 → HTTP 路由 → 宿主 Provider → 跨设备协议 → 专用数据表全部无可用链路',
  '旧链接只由既有通用 NotFound 兜底，不新增兼容页，也不会静默重定向到导入向导',
  '正式会话、消息与记忆表在 baseline 中保持存在，退役不触碰正常聊天与历史读取',
  '本卡只做静态链路核对与源码级负向断言，不启动 Core、不连数据库、不伪造执行结果'
]

function traceGroupProblems(root, group) {
  const problems = []
  let scanned = 0
  for (const [file, tokens] of Object.entries(group.files)) {
    const source = readSource(root, file)
    if (source == null) {
      problems.push(`链路锚点缺失：${file}`)
      continue
    }
    scanned += 1
    for (const hit of findTokenHits(source, tokens)) {
      problems.push(`${group.id} ${file}:${hit.line} 仍含 ${hit.token}`)
    }
  }
  return { group: group.id, scanned, problems }
}

export function validateSource(root) {
  return TRACE_GROUPS.flatMap((group) => traceGroupProblems(root, group).problems)
}

export function evaluate({ root }) {
  const groups = TRACE_GROUPS.map((group) => traceGroupProblems(root, group))
  const traceProblems = groups.flatMap((item) => item.problems)
  const paths = retiredPathProblems(root)
  const required = requiredTokenProblems(root)
  const problems = [...paths.problems, ...traceProblems, ...required.problems]
  const rows = [
    ...EVIDENCE_ROWS,
    ...groups.map((item) => `${item.group} 扫描 ${item.scanned} 个文件，命中 ${item.problems.length} 处`),
    `退役路径现存 ${paths.present.length}/${RETIRED_PATHS.length + 1}`,
    `NotFound 兜底与正式会话/消息表锚点 ${required.groups.length} 组`
  ]
  const checks = [
    { id: 'web-chain', ok: !problems.some((item) => item.startsWith('web-entry')), detail: 'Web 入口链无导入路由、导航、搜索、概览请求' },
    { id: 'mobile-chain', ok: !problems.some((item) => item.startsWith('mobile-entry')), detail: 'Flutter 入口链无导入路由、导航、宿主、传输与概览' },
    { id: 'server-chain', ok: !problems.some((item) => item.startsWith('http-and-host') || item.startsWith('cross-device-and-data')), detail: 'HTTP/宿主/跨设备协议均无导入执行链' },
    { id: 'retired-paths', ok: paths.present.length === 0, detail: `退役路径 ${RETIRED_PATHS.length + 1} 条全部缺席` },
    { id: 'fallback-and-data', ok: required.problems.length === 0, detail: '过期链接走 NotFound，正式会话/消息表保留' }
  ]
  return {
    coverage: {
      entries: groups.reduce((sum, item) => sum + item.scanned, 0) + RETIRED_PATHS.length + 1 + required.groups.length,
      scannedFiles: groups.reduce((sum, item) => sum + item.scanned, 0),
      traceGroups: groups.length,
      retiredPaths: RETIRED_PATHS.length + 1
    },
    entries: [],
    sourceHash: sourceHash(root, ['front/src/router/index.ts', 'backend/internal/migration/baseline.sql']),
    command: 'node scripts/rsi/b45-s04-e2e.mjs && node --test scripts/rsi/__tests__/b45-s04-e2e.test.mjs（静态端到端负向追踪）',
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取双端入口、服务端路由/协议与 baseline.sql；未启动服务、未连接数据库'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
