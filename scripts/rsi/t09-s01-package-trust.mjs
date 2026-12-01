import { readFileSync, readdirSync } from 'node:fs'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { checkAbsent, checkGuards, guardRows, runCard, sourceHash } from './lib/t-series.mjs'

export const EXIT_PACKAGE_TRUST = 232

export const SOURCE_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/authority/trusted_root.go',
    patterns: [/CardID:\s+"T09"/, /Domain:\s+TrustDomainPackage/, /TrustedRoot:\s+true/],
    why: '契约矩阵 T09 行必须标记 TRUSTED_ROOT'
  },
  {
    file: 'backend/internal/extension/kernel/package_security/integrity.go',
    patterns: [
      'func (v *ManifestBindingVerifier) Verify(ctx context.Context, manifestRaw json.RawMessage, entries []ArchiveEntryInfo, contentReader func(path string) ([]byte, error)) (*IntegrityVerificationResult, error)',
      'func (v *ManifestBindingVerifier) BuildIntegrity(',
      'func HashBytes(raw []byte) string'
    ],
    why: '包完整性只有 ManifestBindingVerifier.Verify 一个裁决点，哈希算法单点'
  },
  {
    file: 'backend/internal/extension/kernel/package_security/policy.go',
    patterns: ['func DefaultArchivePolicy() ArchivePolicy', 'func RestrictedArchivePolicy() ArchivePolicy'],
    why: '归档解包策略由策略函数单点给出，不得就地散落阈值'
  },
  {
    file: 'backend/internal/extension/kernel/package_security/signature.go',
    patterns: [
      'func (v *SignatureVerifier) Verify(ctx context.Context, input SignatureVerificationInput) SignatureVerificationResult',
      'func buildSignatureMessage(sig PackageSignature) string',
      'SignatureInvalid'
    ],
    why: '签名结论由 SignatureVerifier.Verify 单点给出，待签消息构造唯一'
  },
  {
    file: 'backend/internal/extension/kernel/trust/service.go',
    patterns: [
      'func (s *TrustService) VerifyAndEvaluate(ctx context.Context, req VerifyRequest, policyInput PolicyInput) VerifyResponse',
      's.policyEngine.Evaluate(ctx, policyInput)'
    ],
    why: '签名结论与生命周期策略必须同处 VerifyAndEvaluate 一个入口'
  },
  {
    file: 'backend/internal/extension/kernel/trust/revocation.go',
    patterns: [
      'func (l *RevocationList) CheckPackage(packageHash string) *RevocationEntry',
      'func (l *RevocationList) CheckKey(publisherID, keyID string) *RevocationEntry'
    ],
    why: '撤销链是包/密钥/发布者拒绝的唯一来源'
  }
]

export const ABSENT_GUARDS = [
  {
    file: 'backend/internal/extension/kernel/package_security/integrity.go',
    patterns: ['TrustLevel'],
    why: '完整性校验只给哈希结论，不得自行裁决信任等级'
  },
  {
    file: 'backend/internal/extension/kernel/package_security/safe_path.go',
    patterns: ['filepath.Abs'],
    why: '禁止用绝对路径拼接连绕过根目录栅栏'
  }
]

export const EVIDENCE_ROWS = [
  'T09 契约矩阵行存在且 TrustedRoot=true',
  'ManifestBindingVerifier.Verify 是包完整性唯一裁决点',
  'BuildIntegrity 与 HashBytes 单点给出内容树与单文件哈希',
  'SignatureVerifier.Verify 是签名唯一裁决点，待签消息由 buildSignatureMessage 构造',
  'DefaultArchivePolicy/RestrictedArchivePolicy 单点给出解包阈值',
  'TrustService.VerifyAndEvaluate 把签名结论与生命周期策略合成一个入口',
  'RevocationList.CheckPackage/CheckKey/CheckPublisher 是撤销拒绝的唯一来源',
  '生命周期策略先查撤销链再查签名结论，撤销优先',
  '完整性校验不出现 TrustLevel，信任判定留在 trust 包',
  'SafePathResolver 以 ResolveWithinRoot 保证落盘不越根，禁止用 filepath.Abs 拼接'
]

export function validateSource(root) {
  return [...checkGuards(root, SOURCE_GUARDS), ...checkAbsent(root, ABSENT_GUARDS)]
}

export function countPattern(root, file, pattern) {
  const text = readFileSync(resolve(root, file), 'utf8')
  return [...text.matchAll(pattern)].length
}

export function countPackageVerifiers(root) {
  const dir = resolve(root, 'backend/internal/extension/kernel/package_security')
  let count = 0
  for (const name of readdirSync(dir)) {
    if (!name.endsWith('.go') || name.endsWith('_test.go')) continue
    const text = readFileSync(resolve(dir, name), 'utf8')
    for (const _ of text.matchAll(/func \(v \*ManifestBindingVerifier\) Verify\(/g)) count += 1
  }
  return count
}

export function revocationPrecedesSignature(root) {
  const text = readFileSync(resolve(root, 'backend/internal/extension/kernel/trust/lifecycle_policy.go'), 'utf8')
  const revocationIndex = text.indexOf('CheckPackage(input.PackageHash)')
  const signatureIndex = text.indexOf('!input.SignatureResult.Valid')
  return { revocationIndex, signatureIndex, ordered: revocationIndex >= 0 && signatureIndex >= 0 && revocationIndex < signatureIndex }
}

function evaluate({ root }) {
  const problems = validateSource(root)
  const verifiers = countPackageVerifiers(root)
  if (verifiers !== 1) problems.push(`package_security 包内 ManifestBindingVerifier.Verify 声明数必须为 1，实际 ${verifiers}`)
  const evaluateCount = countPattern(root, 'backend/internal/extension/kernel/trust/service.go', /func \(s \*TrustService\) VerifyAndEvaluate\(/g)
  if (evaluateCount !== 1) problems.push(`TrustService.VerifyAndEvaluate 声明数必须为 1，实际 ${evaluateCount}`)
  const ordering = revocationPrecedesSignature(root)
  if (!ordering.ordered) {
    problems.push(`撤销链必须先于签名结论裁决：CheckPackage 位置=${ordering.revocationIndex} SignatureResult.Valid 位置=${ordering.signatureIndex}`)
  }
  const checks = [
    { id: 'matrix-row', ok: !problems.some((item) => item.includes('trusted_root.go')), detail: 'T09 契约矩阵行标记 TRUSTED_ROOT' },
    { id: 'source-guards', ok: !problems.some((item) => item.startsWith('backend/')), detail: `${SOURCE_GUARDS.length} 组锚点全部命中` },
    { id: 'absent-guards', ok: !problems.some((item) => item.includes('不得出现')), detail: `${ABSENT_GUARDS.length} 组禁止项全部缺席` },
    { id: 'single-integrity-verify', ok: verifiers === 1, detail: `ManifestBindingVerifier.Verify 声明数=${verifiers}` },
    { id: 'single-trust-entry', ok: evaluateCount === 1, detail: `TrustService.VerifyAndEvaluate 声明数=${evaluateCount}` },
    { id: 'revocation-precedes-signature', ok: ordering.ordered, detail: `撤销链位置=${ordering.revocationIndex} 签名结论位置=${ordering.signatureIndex}` },
    {
      id: 'safe-path-fence',
      ok: !problems.some((item) => item.includes('filepath.Abs')),
      detail: 'SafePathResolver.ResolveWithinRoot 为唯一落盘栅栏'
    }
  ]
  return {
    sourceHash: sourceHash(root, [
      'backend/internal/extension/kernel/authority/trusted_root.go',
      'backend/internal/extension/kernel/package_security/integrity.go',
      'backend/internal/extension/kernel/package_security/policy.go',
      'backend/internal/extension/kernel/package_security/signature.go',
      'backend/internal/extension/kernel/package_security/safe_path.go',
      'backend/internal/extension/kernel/trust/service.go',
      'backend/internal/extension/kernel/trust/revocation.go',
      'backend/internal/extension/kernel/trust/lifecycle_policy.go'
    ]),
    command: 'node scripts/rsi/t09-s01-package-trust.mjs && node --test scripts/rsi/__tests__/t09-s01-package-trust.test.mjs',
    checks,
    rows: guardRows(SOURCE_GUARDS),
    problems
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  runCard('T09-S01', evaluate)
}
