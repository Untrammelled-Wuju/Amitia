import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { basename, resolve } from 'node:path'

export const RETIRED_PATHS = [
  'front/src/views/chat-import',
  'mobile_app/lib/features/chat_import',
  'backend/internal/chat/importbatch',
  'backend/internal/system/chat_import_routes.go',
  'backend/internal/system/chat_import_domain.go',
  'backend/internal/system/chat_import_test.go',
  'backend/internal/system/import_service.go',
  'backend/internal/system/import_handler.go',
  'backend/cmd/server/chat_import_runtime.go',
  'backend/cmd/server/mesh_local_chat_import_test.go',
  'backend/internal/devicemesh/business/chat_import.go',
  'backend/internal/devicemesh/business/chat_import_test.go'
]

export const RETIRED_FRONT_COMPONENT = 'front/src/views/dashboard/components/RecentImportsPanel.vue'

export const FORBIDDEN_TOKEN_GROUPS = [
  {
    file: 'backend/internal/system/router.go',
    tokens: ['registerChatImportRoutes', '/imports'],
    why: '系统路由不得再注册 /api/imports/* 或设备端导入入口'
  },
  {
    file: 'backend/cmd/server/device_agent_router.go',
    tokens: ['RegisterDeviceChatImportRoutes', 'ChatImport'],
    why: '设备代理路由不得再注册设备端聊天导入入口'
  },
  {
    file: 'backend/cmd/server/router.go',
    tokens: ['ChatImport', 'chatImportHostAdapter'],
    why: '宿主启动不得再接线聊天导入 Provider'
  },
  {
    file: 'backend/cmd/server/mesh_chat_management_router.go',
    tokens: ['from-import', 'import-promoted'],
    why: '跨设备聊天管理不得再暴露 from-import/import-promoted 操作'
  },
  {
    file: 'backend/cmd/server/mesh_local_chat_management.go',
    tokens: ['manageImportBatch', 'importbatch', 'ImportBatchID'],
    why: '本地聊天管理不得再处理导入批次晋升'
  },
  {
    file: 'backend/internal/devicemesh/business/chat_management.go',
    tokens: ['commitImportedChat', 'from-import', 'ImportBatchID'],
    why: '业务编排不得再提交导入会话或读取导入批次字段'
  },
  {
    file: 'backend/internal/devicemesh/coordination/chat_management.go',
    tokens: ['ImportBatchID', 'importBatchId'],
    why: '协调协议不得再携带 importBatchId 字段'
  },
  {
    file: 'backend/internal/migration/baseline.sql',
    tokens: ['chat_import_batches', 'chat_import_items'],
    why: '新库 baseline 不得创建专用导入批次/条目表与索引'
  },
  {
    file: 'front/src/router/builtinRoutes.ts',
    tokens: ['/import', 'chat-import', 'ChatImportView'],
    why: 'Web 核心路由不得保留 /import 或 /chat-import 入口'
  },
  {
    file: 'front/src/router/builtinRouteMigration.ts',
    tokens: ['/import', '/chat-import'],
    why: 'Web 路由迁移表不得保留导入入口'
  },
  {
    file: 'front/src/navigation/settings-navigation.ts',
    tokens: ['/import', '聊天导入'],
    why: '设置导航不得保留聊天导入入口'
  },
  {
    file: 'front/src/runtime/runtime-adapter.ts',
    tokens: ['/api/imports'],
    why: 'Web 运行时不得再把 /api/imports 路由到设备本地'
  },
  {
    file: 'front/src/types/index.ts',
    tokens: ['IMPORT_PARSE_FAILED', 'IMPORT_BATCH_NOT_FOUND', 'ImportResult', 'importBatchId', 'importedItemId'],
    why: 'Web 类型不得保留聊天导入专用枚举、结果与字段'
  },
  {
    file: 'mobile_app/lib/app/app_routes.dart',
    tokens: ['chatImport', '/chat-import'],
    why: 'Flutter 路由常量不得保留聊天导入'
  },
  {
    file: 'mobile_app/lib/core/settings/settings_navigation.dart',
    tokens: ['chatImport', '聊天导入'],
    why: 'Flutter 设置导航不得保留聊天导入'
  },
  {
    file: 'mobile_app/lib/core/ui_runtime/routing/builtin_route_catalog.dart',
    tokens: ['chat-import', 'ChatImportPage'],
    why: 'Flutter 内建路由目录不得保留聊天导入页'
  },
  {
    file: 'mobile_app/lib/core/ui_runtime/mobile_native_page_host.dart',
    tokens: ['chat-import', 'ChatImportPage'],
    why: 'Flutter 原生页面宿主不得保留聊天导入映射'
  },
  {
    file: 'mobile_app/lib/core/ui_runtime/ui_route_registry.dart',
    tokens: ['chatImport'],
    why: 'Flutter UI 路由注册表不得保留聊天导入'
  },
  {
    file: 'mobile_app/lib/core/backend_transport/routed_backend_service_api.dart',
    tokens: ['/api/imports'],
    why: 'Flutter 后端传输不得再把 /api/imports 视为设备本地'
  },
  {
    file: 'mobile_app/lib/features/dashboard/presentation/pages/dashboard_page.dart',
    tokens: ['/api/imports', '最近导入'],
    why: 'Flutter 概览不得再请求或展示导入批次'
  },
  {
    file: 'contracts/ui-runtime/v1/provider-route-consistency.json',
    tokens: ['chat-import', 'chatImport'],
    why: 'UI Runtime 路由契约不得保留聊天导入受保护路由'
  }
]

export const REQUIRED_TOKEN_GROUPS = [
  {
    file: 'front/src/router/index.ts',
    tokens: ['/:pathMatch(.*)*', 'NotFoundView'],
    why: '过期链接必须落到既有通用 NotFound，而不是新增兼容页'
  },
  {
    file: 'backend/internal/migration/baseline.sql',
    tokens: ['CREATE TABLE IF NOT EXISTS conversations', 'CREATE TABLE IF NOT EXISTS messages'],
    why: '退役专用表不得级联影响正式会话与消息表'
  }
]

export const PLUGIN_MANIFEST_ROOTS = ['plugins-builtin', 'plugins-code']

export const PLUGIN_FORBIDDEN_TOKENS = ['chat.import', 'chat-import', 'chat_import', 'ChatImport']

function isFilePresent(root, file) {
  return existsSync(resolve(root, file)) && statSync(resolve(root, file)).isFile()
}

export function readSource(root, file) {
  const absolute = resolve(root, file)
  if (!existsSync(absolute)) return null
  return readFileSync(absolute, 'utf8')
}

export function findTokenHits(source, tokens) {
  const hits = []
  const lines = String(source).split('\n')
  for (const token of tokens) {
    for (let index = 0; index < lines.length; index += 1) {
      if (lines[index].includes(token)) hits.push({ token, line: index + 1, text: lines[index].trim() })
    }
  }
  return hits
}

export function retiredPathProblems(root) {
  const problems = []
  const present = []
  for (const path of [...RETIRED_PATHS, RETIRED_FRONT_COMPONENT]) {
    if (existsSync(resolve(root, path))) {
      present.push(path)
      problems.push(`退役路径仍存在：${path}`)
    }
  }
  return { problems, present }
}

export function forbiddenTokenProblems(root) {
  const problems = []
  const groups = []
  let checkedFiles = 0
  for (const group of FORBIDDEN_TOKEN_GROUPS) {
    if (!isFilePresent(root, group.file)) {
      problems.push(`负向门禁锚点缺失：${group.file}`)
      continue
    }
    checkedFiles += 1
    const hits = findTokenHits(readSource(root, group.file), group.tokens)
    for (const hit of hits) {
      problems.push(`${group.file}:${hit.line} 仍含禁用标识 ${hit.token}（${group.why}）`)
    }
    groups.push({ file: group.file, tokens: group.tokens.length, hits: hits.length })
  }
  return { problems, groups, checkedFiles }
}

export function requiredTokenProblems(root) {
  const problems = []
  const groups = []
  for (const group of REQUIRED_TOKEN_GROUPS) {
    if (!isFilePresent(root, group.file)) {
      problems.push(`正向锚点缺失：${group.file}`)
      continue
    }
    const missing = group.tokens.filter((token) => !String(readSource(root, group.file)).includes(token))
    for (const token of missing) problems.push(`${group.file} 缺少必需标识 ${token}（${group.why}）`)
    groups.push({ file: group.file, missing })
  }
  return { problems, groups }
}

function walkManifests(directory, collected) {
  if (!existsSync(directory)) return collected
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name === 'dist' || entry.name === 'build') continue
    const absolute = resolve(directory, entry.name)
    if (entry.isDirectory()) {
      walkManifests(absolute, collected)
      continue
    }
    if (entry.name !== 'amitia-extension.json') continue
    collected.push(absolute)
  }
  return collected
}

export function pluginManifestProblems(root) {
  const problems = []
  const manifests = []
  for (const relativeRoot of PLUGIN_MANIFEST_ROOTS) {
    for (const absolute of walkManifests(resolve(root, relativeRoot), [])) {
      const relative = absolute.slice(resolve(root).length + 1)
      manifests.push(relative)
      const hits = findTokenHits(readFileSync(absolute, 'utf8'), PLUGIN_FORBIDDEN_TOKENS)
      for (const hit of hits) problems.push(`${relative} 声明了聊天导入能力 ${hit.token}`)
    }
  }
  return { problems, manifests }
}

export function retirementInventory(root) {
  const paths = retiredPathProblems(root)
  const forbidden = forbiddenTokenProblems(root)
  const required = requiredTokenProblems(root)
  const plugins = pluginManifestProblems(root)
  const entries = RETIRED_PATHS.length + 1 + forbidden.groups.length + required.groups.length + plugins.manifests.length
  const problems = [...paths.problems, ...forbidden.problems, ...required.problems, ...plugins.problems]
  return {
    entries,
    problems,
    retiredPaths: { total: RETIRED_PATHS.length + 1, present: paths.present },
    forbidden: { files: forbidden.checkedFiles, groups: forbidden.groups, hits: forbidden.groups.reduce((sum, item) => sum + item.hits, 0) },
    required: { groups: required.groups },
    plugins: { manifests: plugins.manifests.length }
  }
}

export function describeInventory(inventory) {
  const rows = [
    `退役路径 ${inventory.retiredPaths.total} 条全部缺席（现存 ${inventory.retiredPaths.present.length}）`,
    `禁用标识扫描 ${inventory.forbidden.files} 个生产文件 / ${inventory.forbidden.groups.length} 组，命中 ${inventory.forbidden.hits} 处`,
    `正向锚点 ${inventory.required.groups.length} 组全部命中`,
    `插件 Manifest ${inventory.plugins.manifests} 份均无聊天导入能力`
  ]
  for (const group of inventory.forbidden.groups) {
    rows.push(`${group.file} 禁用标识 ${group.tokens} 个，命中 ${group.hits}`)
  }
  return rows
}
