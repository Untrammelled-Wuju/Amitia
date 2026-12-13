import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { EXIT_FACES, runCard, sourceHash } from './lib/b-series.mjs'
import { findTokenHits, readSource } from './lib/chat-import-retirement.mjs'

export const EXIT_CONTRACT = EXIT_FACES.CONTRACT

export const CARD_ID = 'B45-S02'

export const CONTRACT_TOKENS = {
  'backend/internal/system/router.go': ['registerChatImportRoutes', '/imports'],
  'backend/cmd/server/device_agent_router.go': ['RegisterDeviceChatImportRoutes', 'ChatImport'],
  'backend/cmd/server/router.go': ['ChatImport', 'chatImportHostAdapter'],
  'backend/cmd/server/mesh_chat_management_router.go': ['from-import', 'import-promoted'],
  'backend/cmd/server/mesh_local_chat_management.go': ['manageImportBatch', 'importbatch', 'ImportBatchID'],
  'backend/internal/devicemesh/business/chat_management.go': ['commitImportedChat', 'from-import', 'ImportBatchID'],
  'backend/internal/devicemesh/coordination/chat_management.go': ['ImportBatchID', 'importBatchId'],
  'contracts/ui-runtime/v1/provider-route-consistency.json': ['chat-import', 'chatImport'],
  'front/src/runtime/runtime-adapter.ts': ['/api/imports'],
  'mobile_app/lib/core/backend_transport/routed_backend_service_api.dart': ['/api/imports']
}

export const EXPECTED_CONTRACT_FILES = Object.keys(CONTRACT_TOKENS)
export const EXPECTED_TOTAL_DISABLED_TOKENS = Object.values(CONTRACT_TOKENS).reduce((sum, tokens) => sum + tokens.length, 0)

export const EVIDENCE_ROWS = [
  '契约层负向验收：HTTP /api/imports/*、设备代理注册、宿主 Provider 接线与跨设备操作均无注册',
  '协调协议 ChatManagementRequest 不再携带 importBatchId，旧字段调用无法命中任何处理分支',
  'UI Runtime 路由契约与双端本地路由前缀表不再暴露导入入口',
  '以上检查只验证「未注册/明确不支持」，任何命中都会使门禁失败而不是返回假成功'
]

export function validateSource(root) {
  const problems = []
  for (const [file, tokens] of Object.entries(CONTRACT_TOKENS)) {
    const source = readSource(root, file)
    if (source == null) {
      problems.push(`负向门禁锚点缺失：${file}`)
      continue
    }
    for (const hit of findTokenHits(source, tokens)) {
      problems.push(`${file}:${hit.line} 仍含禁用标识 ${hit.token}`)
    }
  }
  return problems
}

export function contractRows(root) {
  const rows = []
  for (const [file, tokens] of Object.entries(CONTRACT_TOKENS)) {
    const source = readSource(root, file)
    const hits = source == null ? NaN : findTokenHits(source, tokens).length
    rows.push(`${file} 禁用标识 ${tokens.length} 个，命中 ${hits}`)
  }
  return rows
}

export function evaluate({ root }) {
  const problems = validateSource(root)
  const rows = [...EVIDENCE_ROWS, ...contractRows(root)]
  const checks = [
    { id: 'http-routes', ok: !problems.some((item) => item.includes('system/router.go')), detail: '系统路由未注册 /api/imports/*' },
    { id: 'host-wiring', ok: !problems.some((item) => item.includes('cmd/server/router.go') || item.includes('device_agent_router.go')), detail: '宿主与设备代理未接线聊天导入' },
    { id: 'cross-device', ok: !problems.some((item) => item.includes('mesh_')), detail: '跨设备聊天管理未暴露 from-import/import-promoted' },
    { id: 'protocol-field', ok: !problems.some((item) => item.includes('coordination/chat_management.go')), detail: '协调协议无 importBatchId 字段' },
    { id: 'ui-runtime', ok: !problems.some((item) => item.includes('runtime-adapter.ts') || item.includes('provider-route-consistency.json') || item.includes('routed_backend_service_api.dart')), detail: '双端运行时与契约未暴露导入入口' }
  ]
  return {
    coverage: {
      entries: EXPECTED_CONTRACT_FILES.length,
      disabledTokens: EXPECTED_TOTAL_DISABLED_TOKENS,
      scannedFiles: EXPECTED_CONTRACT_FILES.length,
      problems: problems.length
    },
    entries: [],
    sourceHash: sourceHash(root, EXPECTED_CONTRACT_FILES),
    command: 'node scripts/rsi/b45-s02-contract.mjs && node --test scripts/rsi/__tests__/b45-s02-contract.test.mjs（静态契约扫描）',
    checks,
    rows,
    problems,
    isolationProof: '仅静态读取路由、协议与契约源码；未启动 Core、未发起真实 HTTP 调用'
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard(CARD_ID, evaluate)
}
