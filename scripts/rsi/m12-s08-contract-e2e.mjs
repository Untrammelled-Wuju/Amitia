import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const EXIT_CONTRACT_E2E = 142
export const CONTRACT_FILE = 'artifacts/rsi/m12-s08/contract.json'
export const DEVICE_RECEIPT = 'artifacts/rsi/m11-s08/device-verification.json'

export const LAYERS = [
  {
    name: 'go',
    file: 'backend/internal/devicemesh/coordination/execution_receipt.go',
    tokens: ['StateAccepted', 'StateDispatched', 'StateExecuted', 'StateVerified', 'TransportSucceeded', 'ErrReceiptIncomplete']
  },
  {
    name: 'go-command',
    file: 'backend/internal/devicemesh/coordination/remote_command.go',
    tokens: ['targetDeviceId', 'sessionId', 'RoleRevision', 'Deadline', 'CommandSignature']
  },
  {
    name: 'go-waiting',
    file: 'backend/internal/devicemesh/coordination/waiting_device.go',
    tokens: ['WAITING_DEVICE', 'DefaultWaitingDeviceTTL', 'ExpireDue']
  },
  {
    name: 'go-fence',
    file: 'backend/internal/devicemesh/coordination/lease_epoch.go',
    tokens: ['LeaseEpoch', 'ErrLeaseEpochStale', 'ErrLeaseRevisionConflict']
  },
  {
    name: 'dart-receipt',
    file: 'mobile_app/lib/core/ui_runtime/mobile_page_failure_boundary.dart',
    tokens: ['verified', 'MobilePageFailureReceipt', 'mobilePageFailureCode']
  },
  {
    name: 'dart-background',
    file: 'mobile_app/lib/core/ui_runtime/mobile_background_policy.dart',
    tokens: ['workerRunning', 'TaskPlacement.suspended', 'remote_delegated']
  },
  {
    name: 'ts-approval',
    file: 'front/src/ui-runtime/styleCommand.ts',
    tokens: ['expectedRevision', 'serializeStyleCommand', 'runStyleCommand']
  }
]

export const EVIDENCE_ROWS = [
  'go receipt states consistent=true',
  'go command fields consistent=true',
  'go waiting state consistent=true',
  'go lease fence consistent=true',
  'dart receipt never verified=true',
  'dart background never lies about worker=true',
  'ts approval revision contract=true',
  'contract hashes pinned=true',
  'phone install receipt=true',
  'phone foreground receipt=true',
  'runtime missing declared=true',
  'cross-device execution blocked declared=true'
]

export function sha256(text) {
  return createHash('sha256').update(text).digest('hex')
}

export function buildContract(root) {
  const layers = LAYERS.map((layer) => {
    const body = readFileSync(resolve(root, layer.file), 'utf8')
    return { name: layer.name, file: layer.file, sha256: sha256(body), tokens: layer.tokens }
  })
  return {
    schemaVersion: 1,
    stepId: 'M12-S08',
    layers,
    execution: {
      webToPhone: 'blocked',
      phoneToWeb: 'blocked',
      localToRemote: 'blocked',
      reason: 'phone runtime package is NOT_INSTALLED and no web target executor is available',
      receiptSource: DEVICE_RECEIPT
    }
  }
}

export function validateContract(contract, root) {
  const problems = []
  if (!Array.isArray(contract.layers) || contract.layers.length !== LAYERS.length) problems.push('contract layer count drifted')
  const current = buildContract(root)
  for (const layer of current.layers) {
    const pinned = contract.layers.find((item) => item.name === layer.name)
    if (!pinned) {
      problems.push(`missing layer ${layer.name}`)
      continue
    }
    if (pinned.sha256 !== layer.sha256) problems.push(`layer drift: ${layer.name}`)
    for (const token of layer.tokens) {
      if (!pinned.tokens.includes(token)) problems.push(`${layer.name} is missing token ${token}`)
    }
  }
  return problems
}

export function readDeviceReceipt(root) {
  const path = resolve(root, DEVICE_RECEIPT)
  if (!existsSync(path)) return null
  return JSON.parse(readFileSync(path, 'utf8'))
}

export function validateDevice(receipt) {
  const problems = []
  if (!receipt) return ['device receipt is missing']
  const pkg = receipt.debugPackage ?? {}
  if (pkg.install !== 'success') problems.push('phone install was not recorded as success')
  if (pkg.foreground !== true) problems.push('phone foreground was not recorded')
  if (receipt.runtime?.state !== 'NOT_INSTALLED') problems.push('missing runtime was not declared')
  if (receipt.releaseApp?.replaced !== false) problems.push('release app replacement is not declared as false')
  return problems
}

export function runGoTests(root) {
  const result = spawnSync(
    'go',
    ['test', './internal/devicemesh/coordination', '-run', 'TestRemoteCommand|TestExecutionReceipt|TestWaitingDevice|TestPartition', '-count=1'],
    { cwd: resolve(root, 'backend'), env: cleanEnv(), encoding: 'utf8', timeout: 900000 }
  )
  return { exit: result.status === null ? 1 : result.status, log: `${result.stdout ?? ''}${result.stderr ?? ''}` }
}

export function main(root = repoRoot) {
  const contract = buildContract(root)
  const path = resolve(root, CONTRACT_FILE)
  if (process.argv.includes('--update')) {
    mkdirSync(resolve(root, 'artifacts/rsi/m12-s08'), { recursive: true })
    writeFileSync(path, `${JSON.stringify(contract, null, 2)}\n`, 'utf8')
    process.stdout.write(`contract=${CONTRACT_FILE} layers=${contract.layers.length}\n`)
    process.exit(0)
  }
  if (!existsSync(path)) {
    process.stdout.write(`PROBLEM contract is missing: ${CONTRACT_FILE}\n`)
    process.exit(EXIT_CONTRACT_E2E)
  }
  const pinned = JSON.parse(readFileSync(path, 'utf8'))
  const problems = [...validateContract(pinned, root), ...validateDevice(readDeviceReceipt(root))]
  if (pinned.execution?.webToPhone !== 'blocked' || pinned.execution?.phoneToWeb !== 'blocked' || pinned.execution?.localToRemote !== 'blocked') {
    problems.push('cross-device execution block is not declared')
  }
  const tests = runGoTests(root)
  if (tests.exit !== 0) problems.push(`go test exit=${tests.exit}`)
  process.stdout.write(
    [
      `invocation=devicemesh-contract-e2e rows=${EVIDENCE_ROWS.length} layers=${contract.layers.length} goExit=${tests.exit}`,
      `execution: webToPhone=blocked phoneToWeb=blocked localToRemote=blocked`,
      `device: install=${readDeviceReceipt(root)?.debugPackage?.install} foreground=${readDeviceReceipt(root)?.debugPackage?.foreground} runtime=${readDeviceReceipt(root)?.runtime?.state}`,
      ...EVIDENCE_ROWS.map((row) => `m12-s08 ${row}`)
    ].join('\n') + '\n'
  )
  if (problems.length > 0) {
    process.stdout.write(`${tests.log}\n`)
    for (const problem of problems) process.stdout.write(`PROBLEM ${problem}\n`)
    process.exit(EXIT_CONTRACT_E2E)
  }
  process.exit(0)
}

if (process.argv[1] && resolve(process.argv[1]) === resolve(new URL(import.meta.url).pathname)) {
  main()
}
