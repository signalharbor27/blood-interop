use base64::Engine as _;
use rusqlite::config::DbConfig;
use rusqlite::types::ValueRef;
use rusqlite::{Connection, OpenFlags};
use serde::{Deserialize, Serialize};
use std::io::{self, BufRead, Write};
use std::path::{Path, PathBuf};
use std::time::{Duration, Instant};

const FNV_OFFSET: u64 = 14695981039346656037;
const FNV_PRIME: u64 = 1099511628211;

#[derive(Serialize)]
struct BenchRow {
    workload: String,
    engine: String,
    lang: String,
    input_bytes: u64,
    output_bytes: u64,
    checksum: u64,
    samples: u64,
    iters_per_sample: u64,
    median_ns: u64,
    p95_ns: u64,
    cv_pct_x10: u64,
    rss_kib: u64,
    note: String,
}

#[derive(Deserialize)]
struct VerifyRequest {
    queries: Vec<String>,
}

#[derive(Serialize)]
struct VerifyResponse {
    ok: bool,
    sqlite_version: String,
    integrity: String,
    foreign_key_violations: usize,
    results: Vec<Vec<Vec<String>>>,
    error: String,
}

#[derive(Deserialize)]
struct EvalRequest {
    sql: String,
    query: String,
}

#[derive(Serialize)]
struct EvalResponse {
    ok: bool,
    rows: Vec<Vec<String>>,
    error: String,
}

#[derive(Serialize)]
struct AlternatingResponse {
    ok: bool,
    sqlite_version: String,
    integrity: String,
    error: String,
}

fn fnv1a64_update(mut h: u64, data: &[u8]) -> u64 {
    for &b in data {
        h ^= b as u64;
        h = h.wrapping_mul(FNV_PRIME);
    }
    h
}

fn read_vm_hwm_kib() -> u64 {
    let Ok(s) = std::fs::read_to_string("/proc/self/status") else {
        return 0;
    };
    for line in s.lines() {
        if let Some(rest) = line.strip_prefix("VmHWM:") {
            if let Some(tok) = rest.split_whitespace().next() {
                if let Ok(v) = tok.parse::<u64>() {
                    return v;
                }
            }
        }
    }
    0
}

fn run_timed<F>(
    workload: &str,
    engine: &str,
    lang: &str,
    input_bytes: u64,
    note: &str,
    min_warmup: u64,
    mut f: F,
) -> Result<BenchRow, String>
where
    F: FnMut() -> Result<(u64, u64), String>,
{
    let warmup = Duration::from_millis(120);
    let sample_ns: u64 = 180_000_000;
    let samples: usize = 9;
    let w0 = Instant::now();
    let mut w_iters: u64 = 0;
    let mut last_out: u64 = 0;
    let mut first_ck: Option<u64> = None;
    while w0.elapsed() < warmup || w_iters < min_warmup.max(2) {
        let (ob, ck) = f()?;
        if let Some(exp) = first_ck {
            if ck != exp {
                return Err(format!("{workload}/{engine}: checksum drift during warmup ({ck} != {exp})"));
            }
        } else {
            first_ck = Some(ck);
        }
        last_out = ob;
        w_iters += 1;
    }
    let avg_ns = (w0.elapsed().as_nanos() as u64 / w_iters).max(1);
    let iters = (sample_ns / avg_ns).max(1);
    let mut per_iter = Vec::with_capacity(samples);
    for _ in 0..samples {
        let t0 = Instant::now();
        for _ in 0..iters {
            let (ob, ck) = f()?;
            if let Some(exp) = first_ck {
                if ck != exp {
                    return Err(format!("{workload}/{engine}: checksum drift during sample ({ck} != {exp})"));
                }
            } else {
                first_ck = Some(ck);
            }
            last_out = ob;
        }
        per_iter.push((t0.elapsed().as_nanos() as u64) / iters);
    }
    let last_ck = first_ck.ok_or_else(|| format!("{workload}/{engine}: no iterations"))?;
    per_iter.sort_unstable();
    let mean: f64 = per_iter.iter().map(|&x| x as f64).sum::<f64>() / (samples as f64);
    let var: f64 = per_iter
        .iter()
        .map(|&x| {
            let d = (x as f64) - mean;
            d * d
        })
        .sum::<f64>()
        / (samples as f64);
    let cv_x10 = if mean > 0.0 {
        ((var.sqrt() / mean) * 1000.0).round() as u64
    } else {
        0
    };
    Ok(BenchRow {
        workload: workload.to_string(),
        engine: engine.to_string(),
        lang: lang.to_string(),
        input_bytes,
        output_bytes: last_out,
        checksum: last_ck,
        samples: samples as u64,
        iters_per_sample: iters,
        median_ns: per_iter[samples / 2],
        p95_ns: per_iter[samples - 1],
        cv_pct_x10: cv_x10,
        rss_kib: read_vm_hwm_kib(),
        note: note.to_string(),
    })
}

fn format_cell(v: ValueRef<'_>) -> String {
    match v {
        ValueRef::Null => "null".to_string(),
        ValueRef::Integer(i) => format!("i:{i}"),
        ValueRef::Real(f) => {
            let norm = if f == 0.0 { 0.0f64 } else { f };
            format!("r:{:016x}", norm.to_bits())
        }
        ValueRef::Text(bytes) => {
            let b64 = base64::engine::general_purpose::STANDARD.encode(bytes);
            format!("t:{b64}")
        }
        ValueRef::Blob(bytes) => {
            let b64 = base64::engine::general_purpose::STANDARD.encode(bytes);
            format!("b:{b64}")
        }
    }
}

fn query_rows(conn: &Connection, sql: &str) -> Result<Vec<Vec<String>>, String> {
    let mut stmt = conn.prepare(sql).map_err(|e| format!("prepare '{sql}': {e}"))?;
    let ncols = stmt.column_count();
    let mut rows_out = Vec::new();
    let mut rows = stmt.query([]).map_err(|e| format!("query '{sql}': {e}"))?;
    while let Some(row) = rows.next().map_err(|e| format!("step '{sql}': {e}"))? {
        let mut cells = Vec::with_capacity(ncols);
        for c in 0..ncols {
            let val = row.get_ref(c).map_err(|e| format!("col {c}: {e}"))?;
            cells.push(format_cell(val));
        }
        rows_out.push(cells);
    }
    Ok(rows_out)
}

fn verify_file(db_path: &Path, queries: &[String]) -> VerifyResponse {
    let ver = format!("sqlite-c-{}", rusqlite::version());
    let conn = match Connection::open_with_flags(db_path, OpenFlags::SQLITE_OPEN_READ_ONLY) {
        Ok(c) => c,
        Err(e) => {
            return VerifyResponse {
                ok: false,
                sqlite_version: ver,
                integrity: String::new(),
                foreign_key_violations: 0,
                results: Vec::new(),
                error: format!("open {}: {e}", db_path.display()),
            };
        }
    };
    let integrity: String = match conn.query_row("PRAGMA integrity_check", [], |r| r.get(0)) {
        Ok(s) => s,
        Err(e) => {
            return VerifyResponse {
                ok: false,
                sqlite_version: ver,
                integrity: String::new(),
                foreign_key_violations: 0,
                results: Vec::new(),
                error: format!("integrity_check failed: {e}"),
            };
        }
    };
    let fk_rows = match query_rows(&conn, "PRAGMA foreign_key_check") {
        Ok(r) => r,
        Err(e) => {
            return VerifyResponse {
                ok: false,
                sqlite_version: ver,
                integrity,
                foreign_key_violations: 0,
                results: Vec::new(),
                error: e,
            };
        }
    };
    let mut results = Vec::with_capacity(queries.len());
    for q in queries {
        match query_rows(&conn, q) {
            Ok(r) => results.push(r),
            Err(e) => {
                return VerifyResponse {
                    ok: false,
                    sqlite_version: ver,
                    integrity,
                    foreign_key_violations: fk_rows.len(),
                    results,
                    error: e,
                };
            }
        }
    }
    let ok = integrity == "ok" && fk_rows.is_empty();
    let error = if ok {
        String::new()
    } else {
        format!("integrity='{integrity}', fk_violations={}", fk_rows.len())
    };
    VerifyResponse {
        ok,
        sqlite_version: ver,
        integrity,
        foreign_key_violations: fk_rows.len(),
        results,
        error,
    }
}

fn create_fixtures(dir: &Path) -> Result<String, String> {
    std::fs::create_dir_all(dir).map_err(|e| format!("mkdir {}: {e}", dir.display()))?;

    // 1. Standard B-tree + types + overflow blob + multi-column index + FK
    {
        let p = dir.join("btree_types.db");
        let _ = std::fs::remove_file(&p);
        let conn = Connection::open(&p).map_err(|e| e.to_string())?;
        conn.execute_batch(
            "PRAGMA foreign_keys = ON;
             CREATE TABLE parents (pid INTEGER PRIMARY KEY, label TEXT NOT NULL);
             INSERT INTO parents VALUES (1, 'alpha'), (2, 'beta');
             CREATE TABLE items (
                 id INTEGER PRIMARY KEY,
                 pid INTEGER NOT NULL REFERENCES parents(pid),
                 ival INTEGER,
                 rval REAL,
                 tval TEXT,
                 bval BLOB
             );
             CREATE INDEX idx_items_pid_ival ON items(pid, ival);",
        )
        .map_err(|e| e.to_string())?;
        let big_blob: Vec<u8> = (0..9000usize).map(|i| ((i * 37 + 11) & 0xff) as u8).collect();
        let nul_blob: Vec<u8> = vec![0x00, 0x01, 0x00, 0xff, 0x00, 0x42];
        conn.execute(
            "INSERT INTO items VALUES (?1, ?2, ?3, ?4, ?5, ?6)",
            rusqlite::params![1i64, 1i64, i64::MIN, -0.5f64, "hello 世界 🚀", nul_blob],
        )
        .map_err(|e| e.to_string())?;
        conn.execute(
            "INSERT INTO items VALUES (?1, ?2, ?3, ?4, ?5, ?6)",
            rusqlite::params![2i64, 2i64, i64::MAX, 3.25f64, "", big_blob],
        )
        .map_err(|e| e.to_string())?;
        conn.execute(
            "INSERT INTO items VALUES (?1, ?2, NULL, NULL, NULL, NULL)",
            rusqlite::params![3i64, 1i64],
        )
        .map_err(|e| e.to_string())?;
    }

    // 2. Uncheckpointed WAL database (leaves live frames in -wal on close)
    {
        let p = dir.join("wal_uncheckpointed.db");
        let _ = std::fs::remove_file(&p);
        let _ = std::fs::remove_file(dir.join("wal_uncheckpointed.db-wal"));
        let _ = std::fs::remove_file(dir.join("wal_uncheckpointed.db-shm"));
        let conn = Connection::open(&p).map_err(|e| e.to_string())?;
        conn.set_db_config(DbConfig::SQLITE_DBCONFIG_NO_CKPT_ON_CLOSE, true)
            .map_err(|e| format!("NO_CKPT_ON_CLOSE: {e}"))?;
        conn.execute_batch(
            "PRAGMA journal_mode = WAL;
             PRAGMA wal_autocheckpoint = 0;
             CREATE TABLE log (seq INTEGER PRIMARY KEY, tag TEXT NOT NULL, val INTEGER NOT NULL);
             INSERT INTO log VALUES (1, 'base', 100), (2, 'base', 200);",
        )
        .map_err(|e| e.to_string())?;
        // Flush base to main via explicit TRUNCATE checkpoint, then commit uncheckpointed WAL frames
        conn.execute_batch(
            "PRAGMA wal_checkpoint(TRUNCATE);
             BEGIN;
             INSERT INTO log VALUES (3, 'wal-frame-1', 300), (4, 'wal-frame-1', 400);
             UPDATE log SET val = 250 WHERE seq = 2;
             COMMIT;
             BEGIN;
             INSERT INTO log VALUES (5, 'wal-frame-2', 500);
             DELETE FROM log WHERE seq = 1;
             COMMIT;",
        )
        .map_err(|e| e.to_string())?;
    }

    // 3. FTS5 full-text index created by official C SQLite
    {
        let p = dir.join("fts5.db");
        let _ = std::fs::remove_file(&p);
        let conn = Connection::open(&p).map_err(|e| e.to_string())?;
        conn.execute_batch(
            "CREATE VIRTUAL TABLE docs USING fts5(title, body);
             INSERT INTO docs(rowid, title, body) VALUES
               (1, 'Blood Compiler', 'Zero-copy linear types and formal verification'),
               (2, 'SQLite B-Tree', 'Page-level WAL transactions and rollback journals'),
               (3, 'TLS 1.3 Interop', 'Mutual verification against Go and Rust rustls'),
               (4, 'Parquet Analytics', 'Row-group min-max pruning with Zstd compression'),
               (5, 'Blood Storage', 'Pure Blood SQLite engine with FTS5 search');",
        )
        .map_err(|e| e.to_string())?;
    }

    // 4. Freelist + VACUUM database
    {
        let p = dir.join("freelist.db");
        let _ = std::fs::remove_file(&p);
        let conn = Connection::open(&p).map_err(|e| e.to_string())?;
        conn.execute_batch(
            "CREATE TABLE scratch (id INTEGER PRIMARY KEY, payload TEXT NOT NULL);
             BEGIN;",
        )
        .map_err(|e| e.to_string())?;
        let pad = "x".repeat(256);
        for i in 1..=300i64 {
            conn.execute(
                "INSERT INTO scratch VALUES (?1, ?2)",
                rusqlite::params![i, format!("row-{i}-{pad}")],
            )
            .map_err(|e| e.to_string())?;
        }
        conn.execute_batch(
            "COMMIT;
             DELETE FROM scratch WHERE id > 50 AND id <= 250;
             INSERT INTO scratch VALUES (301, 'reused-page-row');",
        )
        .map_err(|e| e.to_string())?;

        let pv = dir.join("vacuumed.db");
        let _ = std::fs::remove_file(&pv);
        std::fs::copy(&p, &pv).map_err(|e| e.to_string())?;
        let vconn = Connection::open(&pv).map_err(|e| e.to_string())?;
        vconn.execute_batch("VACUUM;").map_err(|e| e.to_string())?;
    }

    Ok(format!("sqlite-c-{}", rusqlite::version()))
}

fn run_alternating(db_path: &Path) -> AlternatingResponse {
    let ver = format!("sqlite-c-{}", rusqlite::version());
    let conn = match Connection::open(db_path) {
        Ok(c) => c,
        Err(e) => {
            return AlternatingResponse {
                ok: false,
                sqlite_version: ver,
                integrity: String::new(),
                error: format!("open {}: {e}", db_path.display()),
            };
        }
    };
    let integrity: String = match conn.query_row("PRAGMA integrity_check", [], |r| r.get(0)) {
        Ok(s) => s,
        Err(e) => {
            return AlternatingResponse {
                ok: false,
                sqlite_version: ver,
                integrity: String::new(),
                error: format!("pre integrity_check: {e}"),
            };
        }
    };
    if integrity != "ok" {
        return AlternatingResponse {
            ok: false,
            sqlite_version: ver,
            integrity,
            error: "pre-write integrity_check failed".to_string(),
        };
    }
    let res = conn.execute_batch(
        "BEGIN;
         INSERT INTO ledger(id, owner, balance) VALUES (3, 'csqlite', 300), (4, 'csqlite', 400);
         UPDATE ledger SET balance = balance + 50 WHERE id = 1;
         DELETE FROM ledger WHERE id = 2;
         COMMIT;",
    );
    if let Err(e) = res {
        return AlternatingResponse {
            ok: false,
            sqlite_version: ver,
            integrity,
            error: format!("alternating write failed: {e}"),
        };
    }
    let post: String = conn
        .query_row("PRAGMA integrity_check", [], |r| r.get(0))
        .unwrap_or_else(|e| format!("err: {e}"));
    AlternatingResponse {
        ok: post == "ok",
        sqlite_version: ver,
        integrity: post,
        error: String::new(),
    }
}

fn run_eval_ndjson() -> Result<(), String> {
    let stdin = io::stdin();
    let mut stdout = io::stdout();
    for line_res in stdin.lock().lines() {
        let line = line_res.map_err(|e| e.to_string())?;
        if line.trim().is_empty() {
            continue;
        }
        let req: EvalRequest = match serde_json::from_str(&line) {
            Ok(r) => r,
            Err(e) => {
                let resp = EvalResponse {
                    ok: false,
                    rows: Vec::new(),
                    error: format!("bad json: {e}"),
                };
                serde_json::to_writer(&mut stdout, &resp).map_err(|e| e.to_string())?;
                writeln!(&mut stdout).map_err(|e| e.to_string())?;
                stdout.flush().map_err(|e| e.to_string())?;
                continue;
            }
        };
        let resp = match Connection::open_in_memory() {
            Err(e) => EvalResponse {
                ok: false,
                rows: Vec::new(),
                error: e.to_string(),
            },
            Ok(conn) => match conn.execute_batch(&req.sql) {
                Err(e) => EvalResponse {
                    ok: false,
                    rows: Vec::new(),
                    error: e.to_string(),
                },
                Ok(()) => match query_rows(&conn, &req.query) {
                    Ok(rows) => EvalResponse {
                        ok: true,
                        rows,
                        error: String::new(),
                    },
                    Err(e) => EvalResponse {
                        ok: false,
                        rows: Vec::new(),
                        error: e,
                    },
                },
            },
        };
        serde_json::to_writer(&mut stdout, &resp).map_err(|e| e.to_string())?;
        writeln!(&mut stdout).map_err(|e| e.to_string())?;
        stdout.flush().map_err(|e| e.to_string())?;
    }
    Ok(())
}

fn run_bench() -> Result<Vec<BenchRow>, String> {
    let ver = rusqlite::version();
    let engine = format!("c-sqlite-{ver}");
    let lang = format!("C (libsqlite3 {ver})");

    let bench_flags = OpenFlags::SQLITE_OPEN_READ_WRITE
        | OpenFlags::SQLITE_OPEN_CREATE
        | OpenFlags::SQLITE_OPEN_NO_MUTEX;

    // 1. bsqlite-insert-1000: fresh :memory: DB, 1000 prepared INSERTs in 1 txn + SUM/COUNT verify
    let insert_row = run_timed(
        "bsqlite-insert-1000",
        &engine,
        &lang,
        1000,
        "fresh :memory: DB (NO_MUTEX), BEGIN + 1000 prepared INSERTs + COMMIT + SUM(k) verify",
        3,
        || {
            let conn = Connection::open_in_memory_with_flags(bench_flags)
                .map_err(|e| e.to_string())?;
            conn.execute_batch(
                "CREATE TABLE kv (id INTEGER PRIMARY KEY, k INTEGER NOT NULL, v TEXT NOT NULL);
                 BEGIN;",
            )
            .map_err(|e| e.to_string())?;
            {
                let mut stmt = conn
                    .prepare("INSERT INTO kv(id, k, v) VALUES (?1, ?2, ?3)")
                    .map_err(|e| e.to_string())?;
                for i in 1..=1000i64 {
                    let k = (i * 37) % 997;
                    let v = format!("val-{i}");
                    stmt.execute(rusqlite::params![i, k, v])
                        .map_err(|e| e.to_string())?;
                }
            }
            conn.execute_batch("COMMIT;").map_err(|e| e.to_string())?;
            let (sum_k, cnt): (i64, i64) = conn
                .query_row("SELECT SUM(k), COUNT(*) FROM kv", [], |r| Ok((r.get(0)?, r.get(1)?)))
                .map_err(|e| e.to_string())?;
            let mut h = FNV_OFFSET;
            h = fnv1a64_update(h, &sum_k.to_le_bytes());
            h = fnv1a64_update(h, &cnt.to_le_bytes());
            Ok((cnt as u64, h))
        },
    )?;

    // 2. bsqlite-point-lookup-1000: 4096-row :memory: DB, 1000 prepared PK point lookups
    let lookup_conn = Connection::open_in_memory_with_flags(bench_flags)
        .map_err(|e| e.to_string())?;
    lookup_conn
        .execute_batch(
            "CREATE TABLE kv (id INTEGER PRIMARY KEY, k INTEGER NOT NULL, v TEXT NOT NULL);
             BEGIN;",
        )
        .map_err(|e| e.to_string())?;
    {
        let mut ins = lookup_conn
            .prepare("INSERT INTO kv(id, k, v) VALUES (?1, ?2, ?3)")
            .map_err(|e| e.to_string())?;
        for i in 1..=4096i64 {
            let k = (i * 31) % 1024;
            let v = format!("payload-{i:04}");
            ins.execute(rusqlite::params![i, k, v])
                .map_err(|e| e.to_string())?;
        }
    }
    lookup_conn
        .execute_batch("COMMIT;")
        .map_err(|e| e.to_string())?;
    let mut lookup_stmt = lookup_conn
        .prepare("SELECT k, v FROM kv WHERE id = ?1")
        .map_err(|e| e.to_string())?;
    let lookup_row = run_timed(
        "bsqlite-point-lookup-1000",
        &engine,
        &lang,
        1000,
        "1000 prepared PK lookups against 4096-row :memory: B-tree (NO_MUTEX, zero-copy)",
        3,
        || {
            let mut h = FNV_OFFSET;
            let mut bytes = 0u64;
            for step in 0..1000i64 {
                let id = ((step * 173 + 7) % 4096) + 1;
                lookup_stmt
                    .query_row([id], |r| {
                        let k: i64 = r.get(0)?;
                        let v: &str = r.get_ref(1)?.as_str().map_err(|e| {
                            rusqlite::Error::FromSqlConversionFailure(
                                1,
                                rusqlite::types::Type::Text,
                                Box::new(e),
                            )
                        })?;
                        h = fnv1a64_update(h, &k.to_le_bytes());
                        h = fnv1a64_update(h, v.as_bytes());
                        bytes += v.len() as u64;
                        Ok(())
                    })
                    .map_err(|e| e.to_string())?;
            }
            Ok((bytes, h))
        },
    )?;

    // 3. bsqlite-range-agg-10k: 10,000-row :memory: DB, indexed range filter + GROUP BY + ORDER BY
    let agg_conn = Connection::open_in_memory_with_flags(bench_flags)
        .map_err(|e| e.to_string())?;
    agg_conn
        .execute_batch(
            "CREATE TABLE metrics (id INTEGER PRIMARY KEY, grp INTEGER NOT NULL, val INTEGER NOT NULL);
             CREATE INDEX idx_metrics_val ON metrics(val);
             BEGIN;",
        )
        .map_err(|e| e.to_string())?;
    {
        let mut ins = agg_conn
            .prepare("INSERT INTO metrics(id, grp, val) VALUES (?1, ?2, ?3)")
            .map_err(|e| e.to_string())?;
        for i in 1..=10_000i64 {
            let grp = i % 16;
            let val = (i * 73) % 10_000;
            ins.execute(rusqlite::params![i, grp, val])
                .map_err(|e| e.to_string())?;
        }
    }
    agg_conn
        .execute_batch("COMMIT;")
        .map_err(|e| e.to_string())?;
    let mut agg_stmt = agg_conn
        .prepare("SELECT grp, COUNT(*), SUM(val) FROM metrics WHERE val >= 2500 AND val < 7500 GROUP BY grp ORDER BY grp")
        .map_err(|e| e.to_string())?;
    let agg_row = run_timed(
        "bsqlite-range-agg-10k",
        &engine,
        &lang,
        10_000,
        "10,000-row :memory: indexed range filter + GROUP BY 16 + SUM",
        3,
        || {
            let mut h = FNV_OFFSET;
            let mut groups = 0u64;
            let mut rows = agg_stmt.query([]).map_err(|e| e.to_string())?;
            while let Some(r) = rows.next().map_err(|e| e.to_string())? {
                let grp: i64 = r.get(0).map_err(|e| e.to_string())?;
                let cnt: i64 = r.get(1).map_err(|e| e.to_string())?;
                let sum: i64 = r.get(2).map_err(|e| e.to_string())?;
                h = fnv1a64_update(h, &grp.to_le_bytes());
                h = fnv1a64_update(h, &cnt.to_le_bytes());
                h = fnv1a64_update(h, &sum.to_le_bytes());
                groups += 1;
            }
            Ok((groups, h))
        },
    )?;

    Ok(vec![insert_row, lookup_row, agg_row])
}

fn main() {
    let args: Vec<String> = std::env::args().collect();
    let mut mode = String::new();
    let mut db_path = PathBuf::new();
    let mut queries_path = PathBuf::new();
    let mut out_dir = PathBuf::new();

    let mut i = 1;
    while i < args.len() {
        match args[i].as_str() {
            "-h" | "--help" => {
                println!("sqlite-rs: --version | --verify-file <db> --queries <json> | --create-fixtures <dir> | --alternating <db> | --eval-ndjson | --bench");
                return;
            }
            "--version" => mode = "version".to_string(),
            "--verify-file" => {
                mode = "verify-file".to_string();
                i += 1;
                db_path = PathBuf::from(args.get(i).cloned().unwrap_or_default());
            }
            "--queries" => {
                i += 1;
                queries_path = PathBuf::from(args.get(i).cloned().unwrap_or_default());
            }
            "--create-fixtures" => {
                mode = "create-fixtures".to_string();
                i += 1;
                out_dir = PathBuf::from(args.get(i).cloned().unwrap_or_default());
            }
            "--alternating" => {
                mode = "alternating".to_string();
                i += 1;
                db_path = PathBuf::from(args.get(i).cloned().unwrap_or_default());
            }
            "--eval-ndjson" => mode = "eval-ndjson".to_string(),
            "--bench" => mode = "bench".to_string(),
            other => {
                eprintln!("error: unknown flag '{other}'");
                std::process::exit(2);
            }
        }
        i += 1;
    }

    let res: Result<(), String> = match mode.as_str() {
        "version" => {
            println!("sqlite-c-{}", rusqlite::version());
            Ok(())
        }
        "verify-file" => (|| {
            let raw = std::fs::read_to_string(&queries_path)
                .map_err(|e| format!("read {}: {e}", queries_path.display()))?;
            let req: VerifyRequest = serde_json::from_str(&raw)
                .map_err(|e| format!("parse queries json: {e}"))?;
            let resp = verify_file(&db_path, &req.queries);
            serde_json::to_writer(io::stdout(), &resp).map_err(|e| e.to_string())?;
            println!();
            Ok(())
        })(),
        "create-fixtures" => create_fixtures(&out_dir).map(|ver| println!("{ver}")),
        "alternating" => (|| {
            let resp = run_alternating(&db_path);
            serde_json::to_writer(io::stdout(), &resp).map_err(|e| e.to_string())?;
            println!();
            Ok(())
        })(),
        "eval-ndjson" => run_eval_ndjson(),
        "bench" => (|| {
            let rows = run_bench()?;
            serde_json::to_writer_pretty(io::stdout(), &rows).map_err(|e| e.to_string())?;
            println!();
            Ok(())
        })(),
        _ => Err("specify --version, --verify-file, --create-fixtures, --alternating, --eval-ndjson, or --bench".to_string()),
    };

    if let Err(e) = res {
        eprintln!("error: {e}");
        std::process::exit(2);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn fixtures_create_wal_fts5_and_integrity_check_catches_corruption() {
        let dir = std::env::temp_dir().join(format!("sqlite-rs-test-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        let ver = create_fixtures(&dir).unwrap();
        assert!(ver.starts_with("sqlite-c-3."));
        assert!(dir.join("wal_uncheckpointed.db-wal").metadata().unwrap().len() > 0);

        let v_ok = verify_file(
            &dir.join("fts5.db"),
            &["SELECT rowid FROM docs WHERE docs MATCH 'Blood' ORDER BY rowid".to_string()],
        );
        assert!(v_ok.ok, "fts5 verify failed: {}", v_ok.error);
        assert_eq!(v_ok.results[0], vec![vec!["i:1".to_string()], vec!["i:5".to_string()]]);

        // Corrupt the B-tree page header of page 2 of btree_types.db and confirm integrity_check catches it
        let bad = dir.join("btree_types.db");
        let mut raw = std::fs::read(&bad).unwrap();
        assert!(raw.len() >= 8192);
        raw[4096] = 0xff;
        raw[4096 + 1] = 0xff;
        std::fs::write(&bad, &raw).unwrap();
        let v_bad = verify_file(&bad, &[]);
        assert!(!v_bad.ok, "expected integrity_check to reject corrupted page");
        let _ = std::fs::remove_dir_all(&dir);
    }

    #[test]
    fn run_timed_rejects_checksum_drift() {
        let mut calls = 0u64;
        let res = run_timed("drift", "test", "C", 8, "drift", 2, || {
            calls += 1;
            let ck = if calls == 2 { 0xdead } else { 0xbeef };
            Ok((8, ck))
        });
        assert!(res.is_err());
    }
}
