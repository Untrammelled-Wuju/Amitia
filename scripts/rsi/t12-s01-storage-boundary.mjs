import { readFileSync, readdirSync, statSync } from 'node:fs'
import { relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_STORAGE_BOUNDARY = 238

export const KERNEL_DIR = 'backend/internal/extension/kernel'

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T12"/, /Domain:\s+TrustDomainStorage/, /OwnerPackage:\s+"backend\/internal\/extension\/kernel"/, /TrustedRoot:\s+true/],
    why: '契约矩阵 T12 行必须把存储适配登记为 TRUSTED_ROOT'
  },
  {
    file: 'backend/internal/extension/kernel/storage_bridge.go',
    patterns: [
      'type StorageProvider interface {',
      'type StorageBridge struct {',
      'func (b *StorageBridge) Execute(',
      'return nil, fmt.Errorf("storage service is unavailable")'
    ],
    why: '插件面存储只能经 StorageBridge.Execute 转交，缺 provider 必须直接失败'
  },
  {
    file: 'backend/internal/extension/kernel/storage/broker.go',
    patterns: [
      'type Broker interface {',
      'func validateRequest(owner ResourceOwner, scope ScopeType, namespace, key string) error',
      'ErrInvalidNamespace = errors.New("storage: invalid namespace")',
      'func (b *DefaultBroker) CompareAndSwap('
    ],
    why: '存储命名空间与 CAS 语义必须由 broker 单点裁决'
  },
  {
    file: 'backend/internal/extension/kernel/persistence/sqlite/schema.go',
    patterns: [
      'var schemaStatements = []string{',
      'CREATE TABLE IF NOT EXISTS extension_kv_state',
      'PRIMARY KEY (extension_id, module_id, key)',
      'func Migrate(ctx context.Context, db *sql.DB) error'
    ],
    why: '扩展数据表结构与迁移入口必须在 kernel 自己的 sqlite 包内'
  },
  {
    file: 'backend/internal/extension/kernel/host_api_routes.go',
    patterns: [
      'storageHostRoute(host_api.MethodStorageCleanup, deps.Storage)',
      'storageHostRoute(host_api.MethodStorageBackup, deps.Storage)',
      'storageHostRoute(host_api.MethodStorageRestore, deps.Storage)'
    ],
    why: '插件存储调用只允许经三条 host 路由进入 StorageBridge'
  },
  {
    file: 'backend/internal/extension/kernel/host_api/types.go',
    patterns: [/MethodStorageCleanup\s+Method = "host\.storage\.cleanup"/, /MethodStorageRestore\s+Method = "host\.storage\.restore"/],
    why: 'host.storage.* 方法名必须在 host_api 中固定声明'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/storage_bridge.go',
    patterns: ['database/sql'],
    why: '存储桥不得直接持有数据库句柄'
  },
  {
    file: 'backend/internal/extension/kernel/storage/broker.go',
    patterns: ['database/sql'],
    why: 'broker 不得绕过 bridge 直接触达数据库'
  }
]

export const EVIDENCE_ROWS = [
  'T12 契约矩阵行存在且归属 internal/extension/kernel，TrustedRoot=true',
  '内核目录导入 backend/pkg/database 的命中数为 0',
  '内核目录出现 pkg/database 字符串仅 1 处，为契约矩阵 T12 入口点声明而非导入',
  '插件面存储唯一入口是 StorageBridge.Execute',
  'StorageBridge 缺少 provider 时直接返回 storage service is unavailable，不静默降级',
  'storage.Broker 以 owner+scope+scopeId+namespace+key 组成隔离键',
  'broker 对空 owner、空 scope、空 namespace、空 key 分别拒绝',
  '扩展数据落在 extension_* 表，内核业务数据落在 kernel_* 表，两套表结构互不引用',
  'host api 审计落在 host_api_audit_logs，未使用 extension_ 前缀',
  'extension_kv_state 以 (extension_id, module_id, key) 复合主键隔离扩展命名空间',
  'sqlite.Migrate 是内核 schema 唯一迁移入口',
  'host.storage.cleanup/backup/restore 三个方法与路由一一对应',
  '生产装配在 backend/cmd/server/router.go 完成 KernelContainer.Storage.SetProvider 接线，插件面存储链路可用'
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

export function scanKernelDatabaseImports(root) {
  const dir = resolve(root, KERNEL_DIR)
  if (!statSync(dir, { throwIfNoEntry: false })) {
    return { scanned: 0, imports: [], raw: [] }
  }
  const files = walkFiles(dir, (name) => name.endsWith('.go'))
  const imports = []
  const raw = []
  for (const file of files) {
    const text = readFileSync(file, 'utf8')
    const relativePath = relative(resolve(root, 'backend'), file)
    if (text.includes('"github.com/u-ai/backend/pkg/database"')) imports.push(relativePath)
    const hits = [...text.matchAll(/pkg\/database/g)].length
    if (hits > 0) raw.push({ file: relativePath, hits })
  }
  return { scanned: files.length, imports, raw }
}

export function bridgeSurface(root) {
  const text = readText(root, 'backend/internal/extension/kernel/storage_bridge.go')
  const executeBody = text.slice(text.indexOf('func (b *StorageBridge) Execute('))
  return {
    providerInterface: text.includes('ExecuteStorage(context.Context, host_api.CallRequest, host_api.Method, string, json.RawMessage) (any, error)'),
    guardedNilReceiver: executeBody.includes('if b == nil {'),
    failsClosed: (executeBody.match(/storage service is unavailable/g) ?? []).length >= 2,
    noSilentFallback: !executeBody.includes('return nil, nil')
  }
}

export function brokerSurface(root) {
  const text = readText(root, 'backend/internal/extension/kernel/storage/broker.go')
  return {
    ownScope: text.includes('func (k storageKey) String() string {') && text.includes('extensions/%s/%s/%s/%s/%s'),
    rejectsEmptyOwner: text.includes('if owner.ExtensionID == "" {') && text.includes('return ErrInvalidOwner'),
    rejectsEmptyNamespace: text.includes('if namespace == "" {') && text.includes('return ErrInvalidNamespace'),
    rejectsEmptyKey: text.includes('if key == "" {'),
    casVersioned: text.includes('Compare   *ValuePredicate') && text.includes('ErrCASConflict'),
    quota: text.includes('ErrQuotaExceeded')
  }
}

export function schemaSurface(root) {
  const text = readText(root, 'backend/internal/extension/kernel/persistence/sqlite/schema.go')
  const kvState = text.slice(text.indexOf('CREATE TABLE IF NOT EXISTS extension_kv_state'))
  return {
    extensionTables: [...text.matchAll(/CREATE TABLE IF NOT EXISTS extension_/g)].length,
    kernelTables: [...text.matchAll(/CREATE TABLE IF NOT EXISTS kernel_/g)].length,
    kvStateCompositePk: kvState.slice(0, 400).includes('PRIMARY KEY (extension_id, module_id, key)'),
    auditTable: text.includes('CREATE TABLE IF NOT EXISTS host_api_audit_logs'),
    migrateEntry: text.includes('func Migrate(ctx context.Context, db *sql.DB) error'),
    migrateCallsStatements: text.includes('schemaStatements')
  }
}

export function storageRouteWiring(root) {
  const routes = readText(root, 'backend/internal/extension/kernel/host_api_routes.go')
  const router = readText(root, 'backend/cmd/server/router.go')
  return {
    routesRegistered: ['MethodStorageCleanup', 'MethodStorageBackup', 'MethodStorageRestore'].every((method) => routes.includes(`storageHostRoute(host_api.${method}, deps.Storage)`)),
    highRisk: routes.slice(routes.indexOf('func storageHostRoute(')).includes('riskLevel:       host_api.RiskHigh'),
    providerWired: /KernelContainer\.Storage\.SetProvider\(/.test(router),
    wiringSite: 'backend/cmd/server/router.go'
  }
}

export function migrationNamespaceShape(root) {
  const validator = readText(root, 'backend/internal/extension/kernel/migration/namespace_validator.go')
  const schema = readText(root, 'backend/internal/extension/kernel/persistence/sqlite/schema.go')
  const declared = [...validator.matchAll(/^\t"([a-z0-9_]+)":\s+true,$/gm)].map((match) => match[1]).filter((table) => !table.startsWith('sqlite_'))
  const phantom = declared.filter((table) => table.startsWith('extension_') && !schema.includes(`CREATE TABLE IF NOT EXISTS ${table}`))
  return {
    requiresExtensionPrefix: validator.includes('if !strings.HasPrefix(lower, "ext_") {'),
    rejectsHostTables: validator.includes('if IsHostTable(lower) {'),
    forbiddenCommands: validator.includes('"pragma writable_schema"') && validator.includes('"attach"'),
    hostTables: declared.length,
    phantomHostTables: phantom
  }
}

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const scan = scanKernelDatabaseImports(root)
  if (scan.scanned === 0) problems.push(`内核目录未扫描到任何 Go 文件：${KERNEL_DIR}`)
  if (scan.imports.length > 0) problems.push(`内核导入 backend/pkg/database：${scan.imports.join(', ')}`)
  const allowedRaw = scan.raw.length === 1 && scan.raw[0].file === 'internal/extension/kernel/authority/trusted_root.go' && scan.raw[0].hits === 1
  if (!allowedRaw) problems.push(`pkg/database 原始命中超出契约矩阵登记：${JSON.stringify(scan.raw)}`)
  const bridge = bridgeSurface(root)
  if (!bridge.providerInterface || !bridge.guardedNilReceiver || !bridge.failsClosed || !bridge.noSilentFallback) {
    problems.push(`StorageBridge 边界不完整：接口=${bridge.providerInterface} nil 接收者=${bridge.guardedNilReceiver} fail-closed=${bridge.failsClosed} 静默降级=${bridge.noSilentFallback}`)
  }
  const broker = brokerSurface(root)
  if (!broker.ownScope || !broker.rejectsEmptyOwner || !broker.rejectsEmptyNamespace || !broker.rejectsEmptyKey || !broker.casVersioned || !broker.quota) {
    problems.push(`storage.Broker 语义不完整：隔离键=${broker.ownScope} owner=${broker.rejectsEmptyOwner} namespace=${broker.rejectsEmptyNamespace} key=${broker.rejectsEmptyKey} CAS=${broker.casVersioned} 配额=${broker.quota}`)
  }
  const schema = schemaSurface(root)
  if (schema.extensionTables === 0 || !schema.kvStateCompositePk || !schema.auditTable || !schema.migrateEntry) {
    problems.push(`扩展表结构不完整：扩展表=${schema.extensionTables} kv_state 复合主键=${schema.kvStateCompositePk} 审计表=${schema.auditTable} 迁移入口=${schema.migrateEntry}`)
  }
  const wiring = storageRouteWiring(root)
  if (!wiring.routesRegistered || !wiring.highRisk) problems.push('host.storage.* 路由未按高风险写操作注册')
  const migration = migrationNamespaceShape(root)
  if (!migration.requiresExtensionPrefix || !migration.rejectsHostTables || !migration.forbiddenCommands) {
    problems.push(
      `迁移命名空间守卫不完整：ext_ 前缀=${migration.requiresExtensionPrefix} 宿主表=${migration.rejectsHostTables} 危险命令=${migration.forbiddenCommands}`
    )
  }
  const checks = [
    {
      id: 'matrix-row',
      ok: !problems.some((item) => item.includes('trusted_root.go')),
      detail: 'T12 契约矩阵行标记 TRUSTED_ROOT 且归属 internal/extension/kernel'
    },
    {
      id: 'zero-import',
      ok: scan.imports.length === 0 && scan.scanned > 0,
      detail: `扫描 ${scan.scanned} 个内核 Go 文件，导入 backend/pkg/database 命中=${scan.imports.length}`
    },
    {
      id: 'raw-scan',
      ok: allowedRaw,
      detail: `pkg/database 原始命中=${JSON.stringify(scan.raw)}（仅契约矩阵入口点字符串，非导入）`
    },
    {
      id: 'bridge-surface',
      ok: bridge.providerInterface && bridge.guardedNilReceiver && bridge.failsClosed && bridge.noSilentFallback,
      detail: 'StorageBridge.Execute 是插件面唯一入口，缺 provider 直接失败'
    },
    {
      id: 'bridge-wiring',
      ok: wiring.routesRegistered && wiring.highRisk && wiring.providerWired,
      detail: `host.storage.* 路由已注册 High risk；provider 接线于 ${wiring.wiringSite}=${wiring.providerWired}`
    },
    {
      id: 'broker-surface',
      ok: broker.ownScope && broker.rejectsEmptyOwner && broker.rejectsEmptyNamespace && broker.rejectsEmptyKey && broker.casVersioned && broker.quota,
      detail: 'broker 以 owner+scope+scopeId+namespace+key 隔离并做 CAS 与配额'
    },
    {
      id: 'schema-surface',
      ok: schema.extensionTables > 0 && schema.kvStateCompositePk && schema.auditTable && schema.migrateEntry,
      detail: `扩展表=${schema.extensionTables} 内核表=${schema.kernelTables}，kv_state 复合主键=${schema.kvStateCompositePk}`
    },
    {
      id: 'migration-namespace',
      ok: migration.requiresExtensionPrefix && migration.rejectsHostTables && migration.forbiddenCommands,
      detail: `迁移守卫要求 ext_ 前缀=${migration.requiresExtensionPrefix}，宿主表白名单=${migration.hostTables} 条，无建表语句的表名=${JSON.stringify(migration.phantomHostTables)}`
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
    }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/storage_bridge.go',
      'backend/internal/extension/kernel/storage/broker.go',
      'backend/internal/extension/kernel/persistence/sqlite/schema.go',
      'backend/internal/extension/kernel/host_api_routes.go',
      'backend/internal/extension/kernel/host_api/types.go'
    ]),
    command: `node scripts/rsi/t12-s01-storage-boundary.mjs && grep -rn "pkg/database" ${KERNEL_DIR}`,
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T12-S01', evaluate)
}
