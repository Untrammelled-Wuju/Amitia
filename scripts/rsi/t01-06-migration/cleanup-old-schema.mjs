import { DatabaseSync } from 'node:sqlite';
import { writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { resolve, sep } from 'node:path';

const DROP_TABLES = ['temporal_anchors', 'temporal_events', 'chat_import_batches', 'chat_import_items'];
const DROP_COLUMNS = [
  'timezone_mode',
  'timezone',
  'auto_detect_timezone',
  'travel_mode',
  'awareness_level',
  'source',
  'confidence',
  'pending_timezone',
  'anniversary_awareness',
];

function parseArgs(argv) {
  const args = { db: null, apply: false, json: null };
  for (let i = 0; i < argv.length; i += 1) {
    const token = argv[i];
    if (token === '--db') args.db = argv[++i];
    else if (token === '--apply') args.apply = true;
    else if (token === '--json') args.json = argv[++i];
    else throw new Error(`unknown argument: ${token}`);
  }
  if (!args.db) throw new Error('missing required --db <sqlite-path>');
  return args;
}

function assertSandboxPath(dbPath) {
  const absolute = resolve(dbPath);
  const sandboxRoots = ['/tmp', resolve(tmpdir())].map((root) => root.endsWith(sep) ? root : `${root}${sep}`);
  if (!sandboxRoots.some((root) => absolute.startsWith(root))) {
    throw new Error(`refusing to operate outside /tmp: ${absolute}`);
  }
  if (absolute.includes('AmitiaData')) {
    throw new Error(`refusing to operate on live data directory: ${absolute}`);
  }
  return absolute;
}

function columnsOf(db, table) {
  return db.prepare(`PRAGMA table_info(${table})`).all().map((row) => row.name);
}

function snapshot(db) {
  const tables = db.prepare("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name").all().map((row) => row.name);
  const present = Object.fromEntries(DROP_TABLES.map((table) => [table, tables.includes(table)]));
  return {
    tablesPresent: present,
    temporalProfilesColumns: tables.includes('temporal_profiles') ? columnsOf(db, 'temporal_profiles') : [],
    counts: Object.fromEntries(
      ['temporal_anchors', 'temporal_events', 'temporal_profiles', 'chat_import_batches', 'chat_import_items']
        .filter((table) => tables.includes(table))
        .map((table) => [table, db.prepare(`SELECT COUNT(*) AS c FROM ${table}`).get().c]),
    ),
  };
}

function runCleanup(db) {
  const started = performance.now();
  for (const table of DROP_TABLES) {
    db.exec(`DROP TABLE IF EXISTS ${table}`);
  }
  const remainingColumns = columnsOf(db, 'temporal_profiles');
  for (const column of DROP_COLUMNS) {
    if (remainingColumns.includes(column)) {
      db.exec(`ALTER TABLE temporal_profiles DROP COLUMN ${column}`);
    }
  }
  return { elapsedMs: Math.round(performance.now() - started) };
}

function main() {
  const args = parseArgs(process.argv.slice(2));
  const dbPath = assertSandboxPath(args.db);
  const db = new DatabaseSync(dbPath);
  try {
    const before = snapshot(db);
    let timing = { elapsedMs: 0 };
    let rolledBack = false;

    if (args.apply) {
      db.exec('BEGIN');
      try {
        timing = runCleanup(db);
        db.exec('COMMIT');
      } catch (error) {
        db.exec('ROLLBACK');
        throw error;
      }
    } else {
      db.exec('BEGIN');
      try {
        timing = runCleanup(db);
        db.exec('ROLLBACK');
        rolledBack = true;
      } catch (error) {
        db.exec('ROLLBACK');
        throw error;
      }
    }

    const after = snapshot(db);
    const report = {
      db: dbPath,
      mode: args.apply ? 'apply' : 'dry-run-rolled-back',
      rolledBack,
      before,
      after,
      droppedTables: DROP_TABLES.filter((table) => before.tablesPresent[table] && !after.tablesPresent[table]),
      droppedColumns: DROP_COLUMNS.filter((column) => before.temporalProfilesColumns.includes(column) && !after.temporalProfilesColumns.includes(column)),
      elapsedMs: timing.elapsedMs,
      rollbackPlan: '从 /tmp/w6c-backup-<ts>/sqlite-raw/ 重新复制 app.db+app.db-wal+app.db-shm，或重跑本脚本前的 sqlite3 .backup 副本；恢复后校验 SHA-256。',
    };

    const serialized = JSON.stringify(report, null, 2);
    if (args.json) {
      writeFileSync(resolve(args.json), serialized);
    }
    process.stdout.write(`${serialized}\n`);
  } finally {
    db.close();
  }
}

main();
