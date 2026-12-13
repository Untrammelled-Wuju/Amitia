import { DatabaseSync } from 'node:sqlite';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

const repoRoot = resolve(new URL('../../..', import.meta.url).pathname);
const nodeBin = join(repoRoot, 'AmitiaData/node/bin/node');
const migrateScript = join(repoRoot, 'scripts/rsi/t01-06-migration/migrate-anchors-to-memory.mjs');
const cleanupScript = join(repoRoot, 'scripts/rsi/t01-06-migration/cleanup-old-schema.mjs');

function fail(message) {
  throw new Error(`SELFTEST FAILED: ${message}`);
}

function run(script, args) {
  return execFileSync(nodeBin, [script, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });
}

function parseSource(argv) {
  for (let i = 0; i < argv.length; i += 1) {
    if (argv[i] === '--src') return argv[i + 1];
  }
  return null;
}

const source = parseSource(process.argv.slice(2));
if (!source) fail('usage: node selftest-fixture.mjs --src <backup-app.db>');
const workDir = mkdtempSync(join(tmpdir(), 'w6c-selftest-'));
const fixture = join(workDir, 'fixture.db');

const setup = new DatabaseSync(fixture);
setup.exec(`ATTACH DATABASE '${resolve(source)}' AS src`);
for (const table of ['temporal_anchors', 'temporal_events', 'temporal_profiles', 'chat_import_batches', 'chat_import_items', 'memories', 'memory_temporal_metadata']) {
  setup.exec(`CREATE TABLE ${table} AS SELECT * FROM src.${table} WHERE 0`);
}
setup.exec(`
  INSERT INTO temporal_anchors
    (id, scope_type, space_id, character_id, anchor_type, title, description, time_kind,
     instant_at_utc, end_at_utc, local_date, local_time, timezone, rrule, importance, confidence,
     sensitivity_level, allow_prompt_mention, allow_proactive_mention, requires_confirmation,
     source, source_ref, payload_json, status, created_at_utc, updated_at_utc)
  VALUES
    ('a1','space','space_A','char_C','birthday','生日','每年的生日','instant','1990-05-01T00:00:00Z',NULL,'1990-05-01','08:00:00','Asia/Shanghai','',8,80,'internal',1,1,0,'manual','bday','{}','active','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
    ('a2','space','space_A','char_C','birthday','归档生日','状态非 active','instant','1990-05-01T00:00:00Z',NULL,'1990-05-01','08:00:00','Asia/Shanghai','',8,80,'internal',1,1,0,'manual','bday','{}','archived','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
    ('a3','space','space_A','char_C','candidate','候选锚点','不应自动提升','instant','1990-05-01T00:00:00Z',NULL,'1990-05-01','08:00:00','Asia/Shanghai','',8,80,'internal',1,1,0,'manual','cand','{}','active','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
    ('a4','space','space_A','char_C','birthday','重复生日','同推导键','instant','1990-05-01T00:00:00Z',NULL,'1990-05-01','08:00:00','Asia/Shanghai','',8,80,'internal',1,1,0,'manual','bday','{}','active','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
    ('a5','space','space_B','char_D','anniversary','敏感纪念日','降权处理','instant','2000-02-02T00:00:00Z',NULL,'2000-02-02','00:00:00','Asia/Shanghai','',9,90,'secret',1,1,0,'manual','anniv','{}','active','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
    ('a6','space','space_B','char_E','custom','区间事件','带结束时间','range','2020-01-01T00:00:00Z','2020-01-03T00:00:00Z','2020-01-01','09:30:00','Asia/Shanghai','',5,60,'internal',1,0,0,'import','evt','{}','active','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
    ('a7','space','','','custom','缺归属','无空间无角色','instant','2020-01-01T00:00:00Z',NULL,'2020-01-01','09:30:00','Asia/Shanghai','',5,60,'internal',1,0,0,'manual','x','{}','active','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z');
  INSERT INTO temporal_events
    (id, event_type, space_id, character_id, anchor_id, occurred_at_utc, effective_local_date, timezone, salience, source, source_event_id, idempotency_key, payload_json, created_at_utc)
  VALUES
    ('e1','anchor_due','space_A','char_C','a1','1990-05-01T00:00:00Z','1990-05-01','UTC',1,'temporal-runtime','se1','k1','{}','2026-01-01T00:00:00Z');
`);
setup.close();

const plan = JSON.parse(run(migrateScript, ['--db', fixture, '--json', join(workDir, 'plan.json')]));
const expected = {
  anchorsRead: 7,
  eventsRead: 1,
  filteredInactive: 1,
  filteredCandidate: 1,
  filteredMissingOwner: 1,
  duplicateInBatch: 1,
  conflictExistingDerivationKey: 0,
  conflictExistingKeyValue: 0,
  sensitiveDowngraded: 1,
  writable: 3,
};
for (const [key, value] of Object.entries(expected)) {
  if (plan.counters[key] !== value) fail(`counter ${key}: expected ${value}, got ${plan.counters[key]}`);
}
if (plan.plannedMemoryCount !== 3 || plan.plannedTemporalMetadataCount !== 3) fail('planned counts mismatch');
if (plan.distinctEventAnchorIds !== 1) fail('event anchor linkage mismatch');

run(migrateScript, ['--db', fixture, '--apply', '--json', join(workDir, 'apply.json')]);
const appliedDb = new DatabaseSync(fixture);
const memories = appliedDb.prepare('SELECT * FROM memories ORDER BY id').all();
const metadata = appliedDb.prepare('SELECT * FROM memory_temporal_metadata ORDER BY memory_id').all();
if (memories.length !== 3) fail(`applied memories: expected 3, got ${memories.length}`);
if (metadata.length !== 3) fail(`applied temporal metadata: expected 3, got ${metadata.length}`);
if (memories.some((row) => row.verified_status !== 'unverified')) fail('all migrated memories must stay unverified');
const secret = memories.find((row) => row.entity_id === 'a5');
if (!secret || secret.confidence > 30 || secret.allow_context_use !== 0 || secret.allow_proactive_mention !== 0) fail('sensitive downgrade not applied');
const range = memories.find((row) => row.entity_id === 'a6');
if (!range) fail('range anchor missing');
const rangeMeta = metadata.find((row) => row.memory_id === range.id);
if (!rangeMeta || rangeMeta.temporal_precision !== 'range' || !rangeMeta.ended_at_utc) fail('range temporal metadata mismatch');
const birthdayMeta = metadata.find((row) => row.memory_id === memories.find((row) => row.entity_id === 'a1').id);
if (!birthdayMeta || birthdayMeta.daypart !== 'morning' || birthdayMeta.temporal_precision !== 'exact') fail('birthday temporal metadata mismatch');
appliedDb.close();

const cleanupDry = JSON.parse(run(cleanupScript, ['--db', fixture, '--json', join(workDir, 'cleanup-dry.json')]));
if (!cleanupDry.rolledBack) fail('dry-run must roll back');
if (cleanupDry.droppedTables.length !== 0) fail('rolled-back dry-run must not drop tables');
if (cleanupDry.before.temporalProfilesColumns.length !== cleanupDry.after.temporalProfilesColumns.length) fail('rolled-back dry-run must not drop columns');

const cleanupApply = JSON.parse(run(cleanupScript, ['--db', fixture, '--apply', '--json', join(workDir, 'cleanup-apply.json')]));
if (cleanupApply.droppedTables.length !== 4) fail(`dropped tables: expected 4, got ${cleanupApply.droppedTables.length}`);
if (cleanupApply.droppedColumns.length !== 9) fail(`dropped columns: expected 9, got ${cleanupApply.droppedColumns.length}`);
if (cleanupApply.after.temporalProfilesColumns.length !== 18) fail(`temporal_profiles must remain with 18 columns, got ${cleanupApply.after.temporalProfilesColumns.length}`);

rmSync(workDir, { recursive: true, force: true });
process.stdout.write('SELFTEST PASS\n');
