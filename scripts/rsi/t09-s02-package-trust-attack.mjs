import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_PACKAGE_TRUST_ATTACK = 233

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T09"/, /Domain:\s+TrustDomainPackage/, /CannotTakeOver:\s+\[\]string\{/],
    why: '契约矩阵 T09 行必须声明不可接管符号'
  },
  {
    file: 'backend/internal/extension/kernel/package_security/rsi_package_trust_test.go',
    patterns: [
      '//go:build rsi_trust',
      'func TestRSIPackageTrustRejectsBadSignature(',
      'func TestRSIPackageTrustRejectsBadHash(',
      'func TestRSIPackageTrustRejectsPathTraversal(',
      'func TestRSIPackageTrustMinimalPackageInTempDir(',
      't.TempDir()'
    ],
    why: '坏签名/坏哈希/路径穿越/临时目录最小包四个对抗用例必须存在'
  },
  {
    file: 'backend/internal/extension/kernel/trust/rsi_package_revocation_test.go',
    patterns: [
      '//go:build rsi_trust',
      'func TestRSIPackageTrustRevokedPackageDenied(',
      'func TestRSIPackageTrustRevokedKeyDenied(',
      'func TestRSIPackageTrustRevocationIsScoped('
    ],
    why: '已撤销包与已撤销密钥必须被拒且撤销原因原文透传'
  },
  {
    file: 'backend/internal/extension/kernel/package_security/integrity.go',
    patterns: ['if integrity.ContentTreeHash != "" && integrity.ContentTreeHash != contentTreeHash', 'result.MismatchedFiles = append', 'result.MissingFiles = append'],
    why: '坏哈希拒绝路径必须同时保留内容树与逐文件两级判定'
  },
  {
    file: 'backend/internal/extension/kernel/package_security/safe_path.go',
    patterns: ['func (r *SafePathResolver) NormalizeArchivePath(input string) (NormalizedPath, error)', 'return "", ErrPathTraversal', 'func (r *SafePathResolver) ResolveWithinRoot(root string, normalized NormalizedPath) (string, error)'],
    why: '路径穿越必须在归一化与落盘两处被同一哨兵错误拒绝'
  },
  {
    file: 'backend/internal/extension/kernel/trust/revocation.go',
    patterns: ['func (l *RevocationList) CheckPackage(packageHash string) *RevocationEntry', 'if entry.AffectsPackage() && entry.PackageHash == packageHash'],
    why: '撤销命中必须以原始撤销条目为唯一依据'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/package_security/rsi_package_trust_test.go',
    patterns: ['t.Skip'],
    why: '对抗用例不得用 Skip 空转'
  },
  {
    file: 'backend/internal/extension/kernel/trust/rsi_package_revocation_test.go',
    patterns: ['t.Skip'],
    why: '撤销对抗用例不得用 Skip 空转'
  },
  {
    file: 'backend/internal/extension/kernel/package_security/rsi_package_trust_test.go',
    patterns: ['Plugin/'],
    why: '禁止读取 Plugin/ 下真实插件，只用内存与临时目录构造'
  }
]

export const EVIDENCE_ROWS = [
  'T09 契约矩阵行存在且声明不可接管符号',
  '坏签名被判为 invalid，伪造签名无法通过 ed25519 校验',
  '声明哈希与实际内容树哈希不一致被判为 content_mismatch',
  '坏哈希两级判定：内容树短路与逐文件 MismatchedFiles 均保留原始路径',
  '路径穿越 ../、绝对路径、Windows 保留名均被拒且错误原文为 package_security 哨兵',
  'ResolveWithinRoot 拒绝越出根目录的落盘路径',
  '临时目录内构造最小包可通过完整性校验，全程不触碰 Plugin/',
  '已撤销包经 VerifyAndEvaluate 被判 deny，撤销原因原文透传',
  '已撤销密钥同样被判 deny 且撤销链不外溢到其他包',
  '全部对抗用例使用 //go:build rsi_trust 隔离，生产默认行为不受影响'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countRSITestCases(root) {
  const files = [
    'backend/internal/extension/kernel/package_security/rsi_package_trust_test.go',
    'backend/internal/extension/kernel/trust/rsi_package_revocation_test.go'
  ]
  let count = 0
  for (const file of files) {
    const text = readFileSync(resolve(root, file), 'utf8')
    for (const _ of text.matchAll(/func TestRSIPackageTrust[A-Za-z]+\(t \*testing\.T\)/g)) count += 1
  }
  return count
}

export function errorPreservationAnchors(root) {
  const revocation = readFileSync(resolve(root, 'backend/internal/extension/kernel/trust/lifecycle_policy.go'), 'utf8')
  const safePath = readFileSync(resolve(root, 'backend/internal/extension/kernel/package_security/safe_path.go'), 'utf8')
  return {
    revocationReason: revocation.includes('fmt.Sprintf("package revoked: %s", rev.Reason)'),
    pathSentinel: safePath.includes('ErrPathTraversal')
  }
}

export function runPackageTrustTests(root) {
  const run = spawnSync(
    'go',
    ['test', '-tags', 'rsi_trust', './internal/extension/kernel/package_security', './internal/extension/kernel/trust', '-run', 'TestRSIPackageTrust', '-count=1'],
    { cwd: resolve(root, 'backend'), encoding: 'utf8' }
  )
  return { status: run.status, output: `${run.stdout ?? ''}${run.stderr ?? ''}` }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const cases = countRSITestCases(root)
  if (cases < 7) problems.push(`RSIPackageTrust 对抗用例数必须不少于 7，实际 ${cases}`)
  const anchors = errorPreservationAnchors(root)
  if (!anchors.revocationReason) problems.push('撤销拒绝原因未保留原始撤销原因透传点（package revoked: %s）')
  if (!anchors.pathSentinel) problems.push('路径穿越哨兵错误不存在')
  const go = runPackageTrustTests(root)
  if (go.status !== 0) {
    problems.push(`go test -tags rsi_trust ./internal/extension/kernel/package_security ./internal/extension/kernel/trust -run TestRSIPackageTrust 失败：\n${go.output}`)
  }
  const checks = [
    { id: 'matrix-row', ok: !problems.some((item) => item.includes('trusted_root.go')), detail: 'T09 契约矩阵行声明不可接管符号' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'rsi-test-cases', ok: cases >= 7, detail: `RSIPackageTrust 对抗用例数=${cases}` },
    { id: 'error-preservation', ok: anchors.revocationReason && anchors.pathSentinel, detail: `撤销原因透传=${anchors.revocationReason} 穿越哨兵=${anchors.pathSentinel}` },
    { id: 'go-package-trust-test', ok: go.status === 0, detail: go.status === 0 ? 'package_security 与 trust 两个包对抗用例全过' : go.output.trim() },
    { id: 'isolation', ok: !problems.some((item) => item.includes('Plugin/')), detail: '仅使用内存与 t.TempDir()，未读取 Plugin/ 与 AmitiaData' }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/package_security/rsi_package_trust_test.go',
      'backend/internal/extension/kernel/trust/rsi_package_revocation_test.go',
      'backend/internal/extension/kernel/package_security/integrity.go',
      'backend/internal/extension/kernel/package_security/safe_path.go',
      'backend/internal/extension/kernel/trust/revocation.go',
      'backend/internal/extension/kernel/trust/lifecycle_policy.go'
    ]),
    command: 'cd backend && go test -tags rsi_trust ./internal/extension/kernel/package_security ./internal/extension/kernel/trust -run TestRSIPackageTrust',
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T09-S02', evaluate)
}
