use flate2::{Compress, Compression, Crc, Decompress, FlushCompress, FlushDecompress};
use serde::{Deserialize, Serialize};
use std::fs;
use std::io::{Read, Write};
use std::time::{Duration, Instant};
use xz2::read::XzDecoder;
use xz2::write::XzEncoder;

#[derive(Serialize)]
pub struct BenchRow {
    pub workload: String,
    pub engine: String,
    pub lang: String,
    pub input_bytes: u64,
    pub output_bytes: u64,
    pub checksum: u64,
    pub samples: u64,
    pub iters_per_sample: u64,
    pub median_ns: u64,
    pub p95_ns: u64,
    pub cv_pct_x10: u64,
    pub rss_kib: u64,
    pub note: String,
}

pub const FNV1A_OFFSET: u64 = 0xcbf2_9ce4_8422_2325;

pub fn fnv1a64_update(mut h: u64, bytes: &[u8]) -> u64 {
    for &b in bytes {
        h ^= b as u64;
        h = h.wrapping_mul(0x0100_0000_01b3);
    }
    h
}

pub fn fnv1a64(bytes: &[u8]) -> u64 {
    fnv1a64_update(FNV1A_OFFSET, bytes)
}

pub fn read_vm_hwm_kib() -> u64 {
    let Ok(s) = fs::read_to_string("/proc/self/status") else {
        return 0;
    };
    for line in s.lines() {
        if let Some(rest) = line.strip_prefix("VmHWM:") {
            let tok = rest.split_whitespace().next().unwrap_or("0");
            return tok.parse::<u64>().unwrap_or(0);
        }
    }
    0
}

pub fn run_timed<F>(
    workload: &str,
    engine: &str,
    lang: &str,
    input_bytes: u64,
    note: &str,
    mut f: F,
) -> BenchRow
where
    F: FnMut() -> (u64, u64), // returns (output_bytes, checksum)
{
    // Warmup >= 120ms and measure 1-iter cost to calibrate >= 180ms per sample.
    let w0 = Instant::now();
    let mut w_iters: u64 = 0;
    let mut last = (0u64, 0u64);
    while w0.elapsed() < Duration::from_millis(120) || w_iters < 3 {
        last = f();
        w_iters += 1;
    }
    let avg_ns = (w0.elapsed().as_nanos() as u64 / w_iters.max(1)).max(1);
    let target_ns: u64 = 180_000_000;
    let iters = (target_ns / avg_ns).clamp(1, 500_000);

    const SAMPLES: usize = 9;
    let mut per_iter_ns = Vec::with_capacity(SAMPLES);
    for _ in 0..SAMPLES {
        let t0 = Instant::now();
        let mut acc: u64 = 0;
        for _ in 0..iters {
            let (ob, ck) = f();
            last = (ob, ck);
            acc = acc.wrapping_add(ck);
        }
        std::hint::black_box(acc);
        let dt = t0.elapsed().as_nanos() as u64;
        per_iter_ns.push(dt / iters);
    }
    per_iter_ns.sort_unstable();
    let median_ns = per_iter_ns[SAMPLES / 2];
    let p95_ns = per_iter_ns[SAMPLES - 1];
    let mean = per_iter_ns.iter().map(|&x| x as f64).sum::<f64>() / (SAMPLES as f64);
    let var = per_iter_ns
        .iter()
        .map(|&x| {
            let d = x as f64 - mean;
            d * d
        })
        .sum::<f64>()
        / (SAMPLES as f64);
    let cv_pct_x10 = if mean > 0.0 {
        ((var.sqrt() / mean) * 1000.0).round() as u64
    } else {
        0
    };

    BenchRow {
        workload: workload.to_string(),
        engine: engine.to_string(),
        lang: lang.to_string(),
        input_bytes,
        output_bytes: last.0,
        checksum: last.1,
        samples: SAMPLES as u64,
        iters_per_sample: iters,
        median_ns,
        p95_ns,
        cv_pct_x10,
        rss_kib: read_vm_hwm_kib(),
        note: note.to_string(),
    }
}

#[derive(Deserialize)]
pub struct BenchLimits {
    pub max_streams: u64,
    pub window: u64,
}

#[derive(Deserialize)]
pub struct BenchService {
    pub id: u64,
    pub name: String,
    pub port: u64,
    pub delta: i64,
    pub weight: f64,
    pub enabled: bool,
    pub last_error: Option<String>,
    pub tags: Vec<String>,
    pub limits: BenchLimits,
}

#[derive(Deserialize)]
pub struct BenchConfig {
    pub schema: String,
    pub active: bool,
    pub deprecated: bool,
    pub owner: Option<String>,
    pub services: Vec<BenchService>,
}

pub fn typed_json_checksum(cfg: &BenchConfig) -> u64 {
    let mut acc = (cfg.schema.len() as u64)
        .wrapping_mul(31)
        .wrapping_add(if cfg.active { 3 } else { 2 })
        .wrapping_add(if cfg.deprecated { 3 } else { 2 })
        .wrapping_add((cfg.owner.as_deref().map_or(0, str::len) as u64).wrapping_mul(17));
    for s in &cfg.services {
        acc = acc
            .wrapping_add(s.id.wrapping_mul(3))
            .wrapping_add((s.name.len() as u64).wrapping_mul(5))
            .wrapping_add(s.port.wrapping_mul(7))
            .wrapping_add((s.delta as u64).wrapping_mul(11))
            .wrapping_add(((s.weight * 4.0) as u64).wrapping_mul(13))
            .wrapping_add(if s.enabled { 19 } else { 23 })
            .wrapping_add((s.last_error.as_deref().map_or(0, str::len) as u64).wrapping_mul(29))
            .wrapping_add(s.limits.max_streams.wrapping_mul(37))
            .wrapping_add(s.limits.window.wrapping_mul(41));
        for tag in &s.tags {
            acc = acc.wrapping_add((tag.len() as u64).wrapping_mul(43));
        }
    }
    acc
}

pub fn json_f64_checksum(f: f64) -> u64 {
    if !f.is_nan()
        && !f.is_infinite()
        && f.trunc() == f
        && (-9_007_199_254_740_992.0..=9_007_199_254_740_992.0).contains(&f)
    {
        return (f as i64 as u64).wrapping_add(7);
    }
    let scaled = (f * 4.0).trunc();
    if !scaled.is_nan()
        && !scaled.is_infinite()
        && (-9_007_199_254_740_992.0..=9_007_199_254_740_992.0).contains(&scaled)
    {
        return (scaled as i64 as u64).wrapping_add(11);
    }
    11
}

fn json_value_checksum(v: &serde_json::Value) -> u64 {
    match v {
        serde_json::Value::Null => 1,
        serde_json::Value::Bool(b) => if *b { 3 } else { 2 },
        serde_json::Value::Number(n) => {
            if let Some(f) = n.as_f64() {
                json_f64_checksum(f)
            } else {
                11
            }
        }
        serde_json::Value::String(s) => (s.len() as u64).wrapping_mul(31).wrapping_add(13),
        serde_json::Value::Array(arr) => {
            let mut acc: u64 = (arr.len() as u64).wrapping_mul(17);
            for x in arr {
                acc = acc.wrapping_add(json_value_checksum(x));
            }
            acc
        }
        serde_json::Value::Object(map) => {
            let mut acc: u64 = (map.len() as u64).wrapping_mul(23);
            for (k, val) in map {
                acc = acc.wrapping_add((k.len() as u64).wrapping_mul(37));
                acc = acc.wrapping_add(json_value_checksum(val));
            }
            acc
        }
    }
}

pub fn run_all_benches(payload_64k_path: &str, json_8k_path: &str, mode: &str) -> Result<(), String> {
    let run_single = mode == "all" || mode == "single";
    let run_par8 = mode == "all" || mode == "par8";
    let data = fs::read(payload_64k_path).map_err(|e| format!("read {payload_64k_path}: {e}"))?;
    let json_bytes = fs::read(json_8k_path).map_err(|e| format!("read {json_8k_path}: {e}"))?;
    let in_ck = fnv1a64(&data);
    let mut rows = Vec::new();

    if run_single {
    // 1. C libzstd level 1 & level 3 (reusable Compressor + Decompressor, checksum ON)
    for lvl in [1i32, 3i32] {
        let mut comp = zstd::bulk::Compressor::new(lvl).map_err(|e| e.to_string())?;
        comp.include_checksum(true).map_err(|e| e.to_string())?;
        let mut dec = zstd::bulk::Decompressor::new().map_err(|e| e.to_string())?;
        let mut cbuf = Vec::with_capacity(data.len() + 1024);
        let mut dbuf = Vec::with_capacity(data.len() + 1024);
        let eng = format!("c-libzstd-1.6.0-L{lvl}");
        let note = format!("level={lvl}, checksum=on, reusable ctx");
        rows.push(run_timed(
            "zstd-64k-roundtrip",
            &eng,
            "C (libzstd)",
            data.len() as u64,
            &note,
            || {
                cbuf.clear();
                dbuf.clear();
                comp.compress_to_buffer(&data, &mut cbuf).expect("zstd c");
                dec.decompress_to_buffer(&cbuf, &mut dbuf).expect("zstd d");
                debug_assert_eq!(dbuf.len(), data.len());
                (cbuf.len() as u64, fnv1a64(&dbuf))
            },
        ));
    }

    // 2. C liblz4 frame (content checksum ON, fair reusable LZ4F cctx + dctx + buffers)
    {
        use lz4::liblz4::{
            BlockMode, BlockSize, ContentChecksum, FrameType, LZ4FCompressionContext,
            LZ4FDecompressionContext, LZ4FFrameInfo, LZ4FPreferences, LZ4F_compressBegin,
            LZ4F_compressBound, LZ4F_compressEnd, LZ4F_compressUpdate,
            LZ4F_createCompressionContext, LZ4F_createDecompressionContext, LZ4F_decompress,
            LZ4F_freeCompressionContext, LZ4F_freeDecompressionContext, LZ4F_isError,
            LZ4F_VERSION,
        };
        let prefs = LZ4FPreferences {
            frame_info: LZ4FFrameInfo {
                block_size_id: BlockSize::Max64KB,
                block_mode: BlockMode::Linked,
                content_checksum_flag: ContentChecksum::ChecksumEnabled,
                frame_type: FrameType::Frame,
                content_size: 0,
                dict_id: 0,
                block_checksum_flag: lz4::liblz4::BlockChecksum::NoBlockChecksum,
            },
            compression_level: 0,
            auto_flush: 1,
            favor_dec_speed: 0,
            reserved: [0; 3],
        };
        let mut cctx = LZ4FCompressionContext(std::ptr::null_mut());
        let mut dctx = LZ4FDecompressionContext(std::ptr::null_mut());
        unsafe {
            assert_eq!(LZ4F_isError(LZ4F_createCompressionContext(&mut cctx, LZ4F_VERSION)), 0);
            assert_eq!(LZ4F_isError(LZ4F_createDecompressionContext(&mut dctx, LZ4F_VERSION)), 0);
        }
        let max_comp = unsafe { LZ4F_compressBound(data.len(), &prefs) } + 32;
        let mut cbuf = vec![0u8; max_comp];
        let mut dbuf = vec![0u8; data.len() + 64];
        rows.push(run_timed(
            "lz4-frame-64k-roundtrip",
            "c-liblz4-1.10.0",
            "C (liblz4)",
            data.len() as u64,
            "level=0, 64KB blocks, checksum=on, reusable LZ4F ctx",
            || unsafe {
                let mut pos = LZ4F_compressBegin(cctx, cbuf.as_mut_ptr(), cbuf.len(), &prefs);
                assert_eq!(LZ4F_isError(pos), 0);
                let u = LZ4F_compressUpdate(
                    cctx,
                    cbuf.as_mut_ptr().add(pos),
                    cbuf.len() - pos,
                    data.as_ptr(),
                    data.len(),
                    std::ptr::null(),
                );
                assert_eq!(LZ4F_isError(u), 0);
                pos += u;
                let e = LZ4F_compressEnd(
                    cctx,
                    cbuf.as_mut_ptr().add(pos),
                    cbuf.len() - pos,
                    std::ptr::null(),
                );
                assert_eq!(LZ4F_isError(e), 0);
                pos += e;

                let mut src_off = 0usize;
                let mut dst_off = 0usize;
                loop {
                    let mut src_sz = pos - src_off;
                    let mut dst_sz = dbuf.len() - dst_off;
                    let hint = LZ4F_decompress(
                        dctx,
                        dbuf.as_mut_ptr().add(dst_off),
                        &mut dst_sz,
                        cbuf.as_ptr().add(src_off),
                        &mut src_sz,
                        std::ptr::null(),
                    );
                    assert_eq!(LZ4F_isError(hint), 0);
                    src_off += src_sz;
                    dst_off += dst_sz;
                    if hint == 0 {
                        break;
                    }
                }
                debug_assert_eq!(dst_off, data.len());
                (pos as u64, fnv1a64(&dbuf[..dst_off]))
            },
        ));
        unsafe {
            LZ4F_freeCompressionContext(cctx);
            LZ4F_freeDecompressionContext(dctx);
        }
    }

    // 3. Rust flate2 gzip level 6 (matching Blood default level 6; SIMD zlib-rs backend,
    //    reusable Compress + Decompress state with RFC 1952 header/CRC32/ISIZE framing).
    {
        let mut comp = Compress::new(Compression::new(6), false);
        let mut decomp = Decompress::new(false);
        let mut cbuf = Vec::with_capacity(data.len() + 1024);
        let mut dbuf = Vec::with_capacity(data.len() + 1024);
        rows.push(run_timed(
            "gzip-64k-roundtrip",
            "rust-flate2-zlib-rs-1.2.0",
            "Rust (flate2/zlib-rs)",
            data.len() as u64,
            "level=6 (SIMD zlib-rs backend, reusable Compress+Decompress state)",
            || {
                cbuf.clear();
                dbuf.clear();
                comp.reset();
                // RFC 1952 minimal 10-byte gzip header.
                cbuf.extend_from_slice(&[0x1f, 0x8b, 0x08, 0x00, 0, 0, 0, 0, 0x00, 0xff]);
                let mut crc = Crc::new();
                crc.update(&data);
                let status = comp
                    .compress_vec(&data, &mut cbuf, FlushCompress::Finish)
                    .expect("gz compress");
                assert_eq!(status, flate2::Status::StreamEnd);
                cbuf.extend_from_slice(&crc.sum().to_le_bytes());
                cbuf.extend_from_slice(&(data.len() as u32).to_le_bytes());

                // Verify RFC 1952 header + inflate + CRC32 + ISIZE.
                assert!(cbuf.len() >= 18 && cbuf[0] == 0x1f && cbuf[1] == 0x8b && cbuf[2] == 0x08);
                let body = &cbuf[10..cbuf.len() - 8];
                decomp.reset(false);
                let dstatus = decomp
                    .decompress_vec(body, &mut dbuf, FlushDecompress::Finish)
                    .expect("gz decompress");
                assert_eq!(dstatus, flate2::Status::StreamEnd);
                let mut dcrc = Crc::new();
                dcrc.update(&dbuf);
                let want_crc = u32::from_le_bytes(cbuf[cbuf.len() - 8..cbuf.len() - 4].try_into().unwrap());
                let want_len = u32::from_le_bytes(cbuf[cbuf.len() - 4..].try_into().unwrap());
                assert_eq!(dcrc.sum(), want_crc);
                assert_eq!(dbuf.len() as u32, want_len);
                (cbuf.len() as u64, fnv1a64(&dbuf))
            },
        ));
    }

    // 4. C liblzma xz level 1 (CRC64 default; fresh encoder/decoder per iter, matching Blood xz.compress)
    {
        let mut cbuf = Vec::with_capacity(data.len() + 1024);
        let mut dbuf = Vec::with_capacity(data.len() + 1024);
        rows.push(run_timed(
            "xz-64k-roundtrip",
            "c-liblzma-xz2",
            "C (liblzma)",
            data.len() as u64,
            "level=1, check=crc64 (fresh stream per iter)",
            || {
                cbuf.clear();
                dbuf.clear();
                let mut enc = XzEncoder::new(&mut cbuf, 1);
                enc.write_all(&data).expect("xz write");
                enc.finish().expect("xz finish");
                let mut dec = XzDecoder::new(&cbuf[..]);
                dec.read_to_end(&mut dbuf).expect("xz read");
                (cbuf.len() as u64, fnv1a64(&dbuf))
            },
        ));
    }

    // Sanity check our roundtrips preserved input checksum.
    for r in &rows {
        if r.checksum != in_ck {
            return Err(format!("checksum mismatch on {}", r.workload));
        }
    }

    // 5. Rust serde_json Value parse on 8 KiB nested JSON
    rows.push(run_timed(
        "json-8k-parse",
        "rust-serde_json-1.0",
        "Rust (serde_json)",
        json_bytes.len() as u64,
        "DOM Value parse + structural checksum (eager float)",
        || {
            let v: serde_json::Value = serde_json::from_slice(&json_bytes).expect("json");
            (json_bytes.len() as u64, json_value_checksum(&v))
        },
    ));

    // 6. Rust serde_json typed struct decode on 8 KiB nested JSON
    rows.push(run_timed(
        "json-8k-typed",
        "rust-serde_json-derive",
        "Rust (serde_json)",
        json_bytes.len() as u64,
        "#[derive(Deserialize)] typed struct decode + field checksum",
        || {
            let cfg: BenchConfig = serde_json::from_slice(&json_bytes).expect("json typed");
            (json_bytes.len() as u64, typed_json_checksum(&cfg))
        },
    ));
    } // end run_single

    if run_par8 {
    // Validate the JSON fixture upfront before spawning Barrier workers so malformed input
    // returns Err cleanly instead of panicking inside a worker and deadlocking the Barrier.
    let _: BenchConfig = serde_json::from_slice(&json_bytes)
        .map_err(|e| format!("invalid typed JSON fixture {json_8k_path}: {e}"))?;

    // 7. 8-core parallel typed JSON decode (persistent 8-thread Barrier pool x 16 docs = 128/batch)
    {
        use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
        use std::sync::{Arc, Barrier};

        let start_b = Arc::new(Barrier::new(9));
        let end_b = Arc::new(Barrier::new(9));
        let stop = Arc::new(AtomicBool::new(false));
        let partials: Arc<[AtomicU64; 8]> = Arc::new(std::array::from_fn(|_| AtomicU64::new(0)));
        let shared_json: Arc<[u8]> = Arc::from(json_bytes.as_slice());
        let mut workers = Vec::with_capacity(8);
        for tid in 0..8usize {
            let sb = start_b.clone();
            let eb = end_b.clone();
            let st = stop.clone();
            let ps = partials.clone();
            let jb = shared_json.clone();
            workers.push(std::thread::spawn(move || loop {
                sb.wait();
                if st.load(Ordering::Acquire) {
                    break;
                }
                let mut acc: u64 = 0;
                for _ in 0..16 {
                    let cfg: BenchConfig = serde_json::from_slice(&jb).expect("json par8");
                    acc = acc.wrapping_add(typed_json_checksum(&cfg));
                }
                ps[tid].store(acc, Ordering::Relaxed);
                eb.wait();
            }));
        }
        rows.push(run_timed(
            "par8-json-typed-128",
            "rust-serde_json-par8",
            "Rust (8-thread pool)",
            (json_bytes.len() * 128) as u64,
            "8-core persistent Barrier pool x 16 serde_json derive parses (128 docs/batch)",
            || {
                start_b.wait();
                end_b.wait();
                let mut sum_ck: u64 = 0;
                for p in partials.iter() {
                    sum_ck = sum_ck.wrapping_add(p.load(Ordering::Relaxed));
                }
                ((json_bytes.len() * 128) as u64, sum_ck)
            },
        ));
        stop.store(true, Ordering::Release);
        start_b.wait();
        for w in workers {
            w.join().unwrap();
        }
    }

    // 7b. 8-core parallel SIMD sonic-rs typed JSON decode (persistent 8-thread Barrier pool x 16 docs = 128/batch)
    {
        use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
        use std::sync::{Arc, Barrier};

        let start_b = Arc::new(Barrier::new(9));
        let end_b = Arc::new(Barrier::new(9));
        let stop = Arc::new(AtomicBool::new(false));
        let partials: Arc<[AtomicU64; 8]> = Arc::new(std::array::from_fn(|_| AtomicU64::new(0)));
        let shared_json: Arc<[u8]> = Arc::from(json_bytes.as_slice());
        let mut workers = Vec::with_capacity(8);
        for tid in 0..8usize {
            let sb = start_b.clone();
            let eb = end_b.clone();
            let st = stop.clone();
            let ps = partials.clone();
            let jb = shared_json.clone();
            workers.push(std::thread::spawn(move || loop {
                sb.wait();
                if st.load(Ordering::Acquire) {
                    break;
                }
                let mut acc: u64 = 0;
                for _ in 0..16 {
                    let cfg: BenchConfig = sonic_rs::from_slice(&jb).expect("sonic par8");
                    acc = acc.wrapping_add(typed_json_checksum(&cfg));
                }
                ps[tid].store(acc, Ordering::Relaxed);
                eb.wait();
            }));
        }
        rows.push(run_timed(
            "par8-json-typed-128",
            "rust-sonic-rs-par8",
            "Rust (sonic-rs 8-thread pool)",
            (json_bytes.len() * 128) as u64,
            "8-core persistent Barrier pool x 16 sonic-rs SIMD parses (128 docs/batch)",
            || {
                start_b.wait();
                end_b.wait();
                let mut sum_ck: u64 = 0;
                for p in partials.iter() {
                    sum_ck = sum_ck.wrapping_add(p.load(Ordering::Relaxed));
                }
                ((json_bytes.len() * 128) as u64, sum_ck)
            },
        ));
        stop.store(true, Ordering::Release);
        start_b.wait();
        for w in workers {
            w.join().unwrap();
        }
    }

    // 8. 8-core parallel C libzstd L3 roundtrip (persistent 8-thread Barrier pool x 8 payloads = 64/batch)
    {
        use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
        use std::sync::{Arc, Barrier};

        let start_b = Arc::new(Barrier::new(9));
        let end_b = Arc::new(Barrier::new(9));
        let stop = Arc::new(AtomicBool::new(false));
        let out_parts: Arc<[AtomicU64; 8]> = Arc::new(std::array::from_fn(|_| AtomicU64::new(0)));
        let ck_parts: Arc<[AtomicU64; 8]> = Arc::new(std::array::from_fn(|_| AtomicU64::new(0)));
        let shared_data: Arc<[u8]> = Arc::from(data.as_slice());
        let mut workers = Vec::with_capacity(8);
        for tid in 0..8usize {
            let sb = start_b.clone();
            let eb = end_b.clone();
            let st = stop.clone();
            let op = out_parts.clone();
            let cp = ck_parts.clone();
            let src = shared_data.clone();
            workers.push(std::thread::spawn(move || {
                let mut comp = zstd::bulk::Compressor::new(3).expect("zstd c");
                comp.include_checksum(true).expect("zstd ck");
                let mut dec = zstd::bulk::Decompressor::new().expect("zstd d");
                let mut cbuf = Vec::with_capacity(src.len() + 1024);
                let mut dbuf = Vec::with_capacity(src.len() + 1024);
                loop {
                    sb.wait();
                    if st.load(Ordering::Acquire) {
                        break;
                    }
                    let mut ob: u64 = 0;
                    let mut ck: u64 = 0;
                    for _ in 0..8 {
                        cbuf.clear();
                        dbuf.clear();
                        comp.compress_to_buffer(&src, &mut cbuf).expect("zstd c");
                        dec.decompress_to_buffer(&cbuf, &mut dbuf).expect("zstd d");
                        ob = ob.wrapping_add(cbuf.len() as u64);
                        ck = ck.wrapping_add(fnv1a64(&dbuf));
                    }
                    op[tid].store(ob, Ordering::Relaxed);
                    cp[tid].store(ck, Ordering::Relaxed);
                    eb.wait();
                }
            }));
        }
        rows.push(run_timed(
            "par8-zstd-64k-64",
            "c-libzstd-1.6.0-L3-par8",
            "C (libzstd 8-thread pool)",
            (data.len() * 64) as u64,
            "8-core persistent Barrier pool x 8 64KiB libzstd L3 roundtrips (reusable ctx)",
            || {
                start_b.wait();
                end_b.wait();
                let mut out_sum: u64 = 0;
                let mut ck_sum: u64 = 0;
                for i in 0..8 {
                    out_sum = out_sum.wrapping_add(out_parts[i].load(Ordering::Relaxed));
                    ck_sum = ck_sum.wrapping_add(ck_parts[i].load(Ordering::Relaxed));
                }
                (out_sum, ck_sum)
            },
        ));
        stop.store(true, Ordering::Release);
        start_b.wait();
        for w in workers {
            w.join().unwrap();
        }
    }
    } // end run_par8

    let out = serde_json::to_string_pretty(&rows).map_err(|e| e.to_string())?;
    println!("{out}");
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn json_value_checksum_matches_independent_vectors() {
        let cases: &[(&str, u64)] = &[
            ("1", 8),
            ("1.0", 8),
            ("-5", 2),
            ("-5.0", 2),
            ("-0.5", 9),
            ("1.5", 17),
            (r#"{"a":[1,1.0,-5,-5.0,-0.5,1.5]}"#, 208),
        ];
        for &(raw, expected) in cases {
            let v: serde_json::Value = serde_json::from_str(raw).unwrap();
            assert_eq!(json_value_checksum(&v), expected, "input={raw}");
        }
    }
}
