import { spawnSync } from 'node:child_process'
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, goTestCommand, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_STORAGE_ATTACK = 239

export const TEST_FILE = 'backend/internal/extension/kernel/persistence/sqlite/storage_boundary_rsi_trust_test.go'

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T12"/, /Domain:\s+TrustDomainStorage/],
    why: '契约矩阵 T12 行必须存在才能对抗'
  },
  {
    file: 'backend/internal/extension/kernel/persistence/sqlite/schema.go',
    patterns: [
      'CREATE TABLE IF NOT EXISTS extension_kv_state',
      'PRIMARY KEY (extension_id, module_id, key)',
      'CREATE TABLE IF NOT EXISTS host_api_audit_logs'
    ],
    why: '扩展命名空间必须由 (extension_id,module_id,key) 复合主键隔离'
  },
  {
    file: 'backend/internal/extension/kernel/persistence/sqlite/extension_state_store.go',
    patterns: [
      'func NewExtensionStateStore(db *sql.DB) *ExtensionStateStoreRepository',
      'func (r *ExtensionStateStoreRepository) CAS(',
      'AND version = ?'
    ],
    why: '扩展状态读写必须走仓储层并用 version 做 CAS'
  },
  {
    file: 'backend/internal/extension/kernel/migration/namespace_validator.go',
    patterns: [
      'var hostTables = map[string]bool{',
      'if !strings.HasPrefix(lower, "ext_") {',
      'func ExtensionNamespacePrefix(extensionID string) string {',
      /var forbiddenSQLKeywords = \[\]string\{/
    ],
    why: '插件迁移 SQL 必须被限制在自己的 ext_<id>_ 命名空间'
  },
  {
    file: TEST_FILE,
    patterns: [
      '//go:build rsi_trust',
      'func TestRSITrustStorageRejectsForeignNamespaceMigration(',
      'func TestRSITrustStorageNoRawSQLSurface('
    ],
    why: '对抗测试必须被 rsi_trust 构建标签隔离'
  }
]

export const ABSENT_GUARDS = [
  {
    file: TEST_FILE,
    patterns: ['app.db', 'kernel.db'],
    why: '对抗测试不得指向生产库，只能用 t.TempDir()'
  },
  {
    file: 'backend/internal/extension/kernel/storage_bridge.go',
    patterns: ['database/sql', '*sql.DB'],
    why: '插件面存储桥不得暴露或持有 sql 句柄'
  }
]

export const EVIDENCE_ROWS = [
  'T12 契约矩阵行存在，存储适配归属 internal/extension/kernel',
  'extension_kv_state 以 (extension_id, module_id, key) 复合主键隔离扩展命名空间',
  '同一 module 与 key 在两个扩展下互不覆盖，删除其一不影响另一',
  '扩展状态 CAS 以 version 为条件，陈旧版本返回 ok=false 且返回当前版本',
  '陈旧 CAS 不改写落盘值，缺失键的非零版本 CAS 同样被拒',
  '插件迁移 SQL 必须落在自己的 ext_<id>_ 命名空间',
  '宿主表（如 extension_kv_state）与 sqlite_* 系统表一律拒绝',
  'ATTACH 与 CREATE TRIGGER 等危险命令在解析前即被关键字拦截',
  '对抗测试断言包内无导出函数把入参当作 SQL 文本执行',
  '对抗测试断言返回 *sql.DB 的导出方法只有内核装配用 Store.DB',
  'host_api 与 storage_bridge 面不含任何 *sql.DB 引用',
  '对抗测试以 rsi_trust 隔离且只用 t.TempDir() 建库'
]

function walkFiles(dir, accept) {
  const found = []
  for (const name of readdirSync(dir)) {
    const absolute = resolve(dir, name)
    const stat = statSync(absolute)
    if (stat.isDirectory()) {
      found.push(...walkFiles(absolute, accept))
    } else if (accept(name)) {
      found.push(absolute)
    }
  }
  return found
}

function readText(root, file) {
  return readFileSync(resolve(root, file), 'utf8')
}

export function pluginSurfaceHandles(root) {
  const targets = [
    ...walkFiles(resolve(root, 'backend/internal/extension/kernel/host_api'), (name) => name.endsWith('.go') && !name.endsWith('_test.go')),
    resolve(root, 'backend/internal/extension/kernel/storage_bridge.go')
  ]
  const hits = []
  for (const file of targets) {
    const text = readFileSync(file, 'utf8')
    const count = [...text.matchAll(/\*sql\.DB/g)].length
    if (count > 0) hits.push({ file: relative(resolve(root, 'backend'), file), count })
  }
  return { files: targets.length, hits }
}

export function kernelStateAccessors(root) {
  const text = readText(root, 'backend/internal/extension/kernel/persistence/sqlite/transaction.go')
  return {
    storeAccessor: text.includes('func (s *Store) DB() *sql.DB {'),
    noOtherAccessor: [...text.matchAll(/\) \*sql\.DB \{/g)].length === 1
  }
}

export function namespaceGuard(root) {
  const text = readText(root, 'backend/internal/extension/kernel/migration/namespace_validator.go')
  return {
    prefixRequired: text.includes('if !strings.HasPrefix(lower, "ext_") {'),
    namespaceMatch: text.includes('if !strings.HasPrefix(lower, prefix) {'),
    hostBlocked: text.includes('if IsHostTable(lower) {'),
    systemBlocked: text.includes('if IsSystemTable(lower) {'),
    forbiddenKeywords: text.includes('"attach"') && text.includes('"create trigger"') && text.includes('"pragma writable_schema"')
  }
}

export function kvIsolation(root) {
  const schema = readText(root, 'backend/internal/extension/kernel/persistence/sqlite/schema.go')
  const store = readText(root, 'backend/internal/extension/kernel/persistence/sqlite/extension_state_store.go')
  const kvState = schema.slice(schema.indexOf('CREATE TABLE IF NOT EXISTS extension_kv_state'))
  return {
    compositeKey: kvState.slice(0, 400).includes('PRIMARY KEY (extension_id, module_id, key)'),
    casVersioned: store.includes('AND version = ?'),
    softVersionBump: store.includes('version = version + 1')
  }
}

export function temporaryDatabaseOnly(root) {
  const text = readText(root, TEST_FILE)
  return {
    tempDir: text.includes('t.TempDir()'),
    production: text.includes('app.db') || text.includes('kernel.db'),
    ownOpen: text.includes('sql.Open(')
  }
}

export function runGoTests(root) {
  const run = spawnSync(
    'go',
    ['test', '-tags', 'rsi_trust', './internal/extension/kernel/persistence/sqlite', '-run', 'TestRSITrustStorage', '-count=1', '-v'],
    {
      cwd: resolve(root, 'backend'),
      encoding: 'utf8',
      timeout: 900000,
      maxBuffer: 32 * 1024 * 1024
    }
  )
  if (run.error) throw new Error(`go test 无法执行：${run.error.stack ?? run.error.message}`, { cause: run.error })
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const surface = pluginSurfaceHandles(root)
  if (surface.hits.length > 0) problems.push(`插件面出现 *sql.DB 句柄：${JSON.stringify(surface.hits)}`)
  const accessors = kernelStateAccessors(root)
  if (!accessors.storeAccessor || !accessors.noOtherAccessor) {
    problems.push(`sqlite 包内 *sql.DB 访问器超出内核装配用 Store.DB：store=${accessors.storeAccessor} 唯一=${accessors.noOtherAccessor}`)
  }
  const namespace = namespaceGuard(root)
  if (!namespace.prefixRequired || !namespace.namespaceMatch || !namespace.hostBlocked || !namespace.systemBlocked || !namespace.forbiddenKeywords) {
    problems.push(
      `迁移命名空间守卫不完整：ext_ 前缀=${namespace.prefixRequired} 命名空间匹配=${namespace.namespaceMatch} 宿主表=${namespace.hostBlocked} 系统表=${namespace.systemBlocked} 危险命令=${namespace.forbiddenKeywords}`
    )
  }
  const isolation = kvIsolation(root)
  if (!isolation.compositeKey || !isolation.casVersioned || !isolation.softVersionBump) {
    problems.push(`扩展状态隔离不完整：复合主键=${isolation.compositeKey} CAS=${isolation.casVersioned} 版本自增=${isolation.softVersionBump}`)
  }
  const database = temporaryDatabaseOnly(root)
  if (!database.tempDir || database.production || database.ownOpen) {
    problems.push(`对抗测试建库方式不合规：临时目录=${database.tempDir} 生产库=${database.production} 自行开库=${database.ownOpen}`)
  }
  const go = runGoTests(root)
  if (go.status !== 0) problems.push(`go test -tags rsi_trust ./internal/extension/kernel/persistence/sqlite -run TestRSITrustStorage 失败：\n${go.output}`)
  const checks = [
    {
      id: 'matrix-row',
      ok: !problems.some((item) => item.includes('trusted_root.go')),
      detail: 'T12 契约矩阵行存在，对抗对象与权威归属一致'
    },
    {
      id: 'kv-namespace',
      ok: isolation.compositeKey && isolation.casVersioned && isolation.softVersionBump,
      detail: '扩展键为扩展命名空间复合主键，CAS 以 version 条件更新'
    },
    {
      id: 'migration-namespace',
      ok: namespace.prefixRequired && namespace.namespaceMatch && namespace.hostBlocked && namespace.systemBlocked && namespace.forbiddenKeywords,
      detail: '迁移只允许 ext_<id>_ 前缀，宿主表、系统表与危险命令全部拦截'
    },
    {
      id: 'no-sql-handle',
      ok: surface.hits.length === 0,
      detail: `扫描插件面 ${surface.files} 个文件，*sql.DB 引用=${JSON.stringify(surface.hits)}`
    },
    {
      id: 'kernel-accessor',
      ok: accessors.storeAccessor && accessors.noOtherAccessor,
      detail: 'sqlite 包内唯一 *sql.DB 访问器是内核装配用 Store.DB'
    },
    {
      id: 'temp-db',
      ok: database.tempDir && !database.production && !database.ownOpen,
      detail: `t.TempDir()=${database.tempDir}，生产库=${database.production}，自行开库=${database.ownOpen}`
    },
    {
      id: 'source-guards',
      ok: !problems.some((item) => item.startsWith('backend/') && !item.includes('不得出现')),
      detail: `${SOURCE_GUARDS.length} 组锚点全部命中`
    },
    {
      id: 'absent-guards',
      ok: !problems.some((item) => item.includes('不得出现')),
      detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席`
    },
    {
      id: 'go-rsi-trust',
      ok: go.status === 0,
      detail: go.status === 0 ? 'TestRSITrustStorage 全部通过' : go.output.trim()
    }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/persistence/sqlite/schema.go',
      'backend/internal/extension/kernel/persistence/sqlite/extension_state_store.go',
      'backend/internal/extension/kernel/migration/namespace_validator.go',
      TEST_FILE
    ]),
    command: `node scripts/rsi/t12-s02-storage-boundary-attack.mjs && ${goTestCommand({ goPackages: ['internal/extension/kernel/persistence/sqlite'], goTestTag: 'rsi_trust' })} -run TestRSITrustStorage -count=1`,
    failureDetail: go.status === 0 ? '' : go.output,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T12-S02', evaluate)
}
