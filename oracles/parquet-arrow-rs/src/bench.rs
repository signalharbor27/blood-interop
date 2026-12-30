use arrow_array::{Float64Array, Int32Array, Int64Array, RecordBatch, StringArray};
use arrow_ipc::reader::StreamReader;
use arrow_ipc::writer::{IpcWriteOptions, StreamWriter};
use arrow_ipc::{CompressionType, MetadataVersion};
use arrow_schema::{DataType, Field, Schema};
use bytes::Bytes;
use parquet::arrow::arrow_reader::ParquetRecordBatchReaderBuilder;
use parquet::arrow::{ArrowWriter, ProjectionMask};
use parquet::basic::{Compression, ZstdLevel};
use parquet::file::properties::WriterProperties;
use parquet::file::statistics::Statistics;
use serde::Serialize;
use std::fs;
use std::io::Cursor;
use std::sync::Arc;
use std::time::{Duration, Instant};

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

fn read_vm_hwm_kib() -> u64 {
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

fn run_timed<F>(
    workload: &str,
    engine: &str,
    lang: &str,
    input_bytes: u64,
    note: &str,
    mut f: F,
) -> BenchRow
where
    F: FnMut() -> (u64, u64),
{
    let w0 = Instant::now();
    let mut w_iters: u64 = 0;
    let mut last = (0u64, 0u64);
    while w0.elapsed() < Duration::from_millis(120) || w_iters < 3 {
        last = f();
        w_iters += 1;
    }
    let avg_ns = (w0.elapsed().as_nanos() as u64 / w_iters.max(1)).max(1);
    let iters = (180_000_000u64 / avg_ns).clamp(1, 100_000);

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
        per_iter_ns.push((t0.elapsed().as_nanos() as u64) / iters);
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

pub fn run_all_benches(analytics_parquet_path: Option<&str>) -> Result<(), String> {
    const N: usize = 4096;
    let ids: Vec<i64> = (0..N as i64).collect();
    let scores: Vec<f64> = (0..N).map(|i| ((i % 97) as f64) * 0.25).collect();
    let tags: Vec<&str> = (0..N)
        .map(|i| match i & 3 {
            0 => "alpha",
            1 => "beta",
            2 => "gamma",
            _ => "delta",
        })
        .collect();

    let pq_schema = Arc::new(Schema::new(vec![
        Field::new("id", DataType::Int64, false),
        Field::new("score", DataType::Float64, false),
        Field::new("tag", DataType::Utf8, false),
    ]));
    let pq_batch = RecordBatch::try_new(
        pq_schema.clone(),
        vec![
            Arc::new(Int64Array::from(ids.clone())),
            Arc::new(Float64Array::from(scores.clone())),
            Arc::new(StringArray::from(tags)),
        ],
    )
    .map_err(|e| e.to_string())?;
    let raw_pq_bytes: u64 = (N * (8 + 8 + 5)) as u64;

    let mut rows = Vec::new();

    // 1. Apache parquet-rs 4,096 rows Zstd + dictionary + page CRC write + 3-col scan
    {
        let props = WriterProperties::builder()
            .set_compression(Compression::ZSTD(ZstdLevel::default()))
            .set_dictionary_enabled(true)
            .build();
        let mut buf: Vec<u8> = Vec::with_capacity(65536);
        rows.push(run_timed(
            "parquet-4096-zstd",
            "rust-parquet-rs-60.3.0",
            "Rust (parquet-rs)",
            raw_pq_bytes,
            "4096 rows x 3 cols, Zstd+dict, write+3-col agg scan",
            || {
                buf.clear();
                let mut writer = ArrowWriter::try_new(&mut buf, pq_schema.clone(), Some(props.clone()))
                    .expect("pq writer");
                writer.write(&pq_batch).expect("pq write");
                writer.close().expect("pq close");
                let file_len = buf.len() as u64;

                let reader = ParquetRecordBatchReaderBuilder::try_new(Bytes::copy_from_slice(&buf))
                    .expect("pq reader")
                    .with_batch_size(N)
                    .build()
                    .expect("pq build");
                let mut id_sum: u64 = 0;
                let mut score_count: u64 = 0;
                let mut min_score: f64 = f64::INFINITY;
                let mut max_score: f64 = f64::NEG_INFINITY;
                let mut tag_count: u64 = 0;
                let mut min_tag: Option<String> = None;
                let mut max_tag: Option<String> = None;
                for rb_res in reader {
                    let rb = rb_res.expect("pq batch");
                    let id_col = rb.column(0).as_any().downcast_ref::<Int64Array>().unwrap();
                    let sc_col = rb.column(1).as_any().downcast_ref::<Float64Array>().unwrap();
                    let tag_col = rb.column(2).as_any().downcast_ref::<StringArray>().unwrap();
                    for i in 0..rb.num_rows() {
                        id_sum = id_sum.wrapping_add(id_col.value(i) as u64);
                        let sc = sc_col.value(i);
                        score_count += 1;
                        if sc < min_score { min_score = sc; }
                        if sc > max_score { max_score = sc; }
                        let t = tag_col.value(i);
                        tag_count += 1;
                        if min_tag.as_deref().map_or(true, |m| t < m) {
                            min_tag = Some(t.to_string());
                        }
                        if max_tag.as_deref().map_or(true, |m| t > m) {
                            max_tag = Some(t.to_string());
                        }
                    }
                }
                let ck = id_sum
                    .wrapping_mul(31)
                    .wrapping_add(score_count.wrapping_mul(17))
                    .wrapping_add(((min_score * 4.0) as u64).wrapping_mul(13))
                    .wrapping_add(((max_score * 4.0) as u64).wrapping_mul(11))
                    .wrapping_add(tag_count.wrapping_mul(7))
                    .wrapping_add((min_tag.map_or(0, |s| s.len()) as u64).wrapping_mul(5))
                    .wrapping_add(max_tag.map_or(0, |s| s.len()) as u64);
                (file_len, ck)
            },
        ));
    }

    // 2. Apache arrow-rs 4,096 rows 64B-aligned LZ4Frame IPC Stream write + read
    {
        let ar_schema = Arc::new(Schema::new(vec![
            Field::new("id", DataType::Int64, false),
            Field::new("score", DataType::Float64, false),
        ]));
        let ar_batch = RecordBatch::try_new(
            ar_schema.clone(),
            vec![Arc::new(Int64Array::from(ids)), Arc::new(Float64Array::from(scores))],
        )
        .map_err(|e| e.to_string())?;
        let opts = IpcWriteOptions::try_new(64, false, MetadataVersion::V5)
            .map_err(|e| e.to_string())?
            .try_with_compression(Some(CompressionType::LZ4_FRAME))
            .map_err(|e| e.to_string())?;
        let raw_ar_bytes: u64 = (N * (8 + 8)) as u64;
        let mut buf: Vec<u8> = Vec::with_capacity(65536);

        rows.push(run_timed(
            "arrow-ipc-4096-lz4",
            "rust-arrow-rs-60.3.0",
            "Rust (arrow-rs)",
            raw_ar_bytes,
            "4096 rows x 2 cols, 64B align, LZ4Frame, write+read",
            || {
                buf.clear();
                {
                    let mut sw = StreamWriter::try_new_with_options(&mut buf, &ar_schema, opts.clone())
                        .expect("arrow writer");
                    sw.write(&ar_batch).expect("arrow write");
                    sw.finish().expect("arrow finish");
                }
                let wire_len = buf.len() as u64;
                let reader = StreamReader::try_new(Cursor::new(&buf), None).expect("arrow reader");
                let mut id_sum: u64 = 0;
                let mut score_sum_q: u64 = 0;
                for rb_res in reader {
                    let rb = rb_res.expect("arrow batch");
                    let id_col = rb.column(0).as_any().downcast_ref::<Int64Array>().unwrap();
                    let sc_col = rb.column(1).as_any().downcast_ref::<Float64Array>().unwrap();
                    for i in 0..rb.num_rows() {
                        id_sum = id_sum.wrapping_add(id_col.value(i) as u64);
                        score_sum_q = score_sum_q.wrapping_add((sc_col.value(i) * 4.0) as u64);
                    }
                }
                (wire_len, id_sum.wrapping_mul(31).wrapping_add(score_sum_q))
            },
        ));
    }

    // 3. Analytical Parquet pruning + projection: 65,536 rows (8 RGs, 7 pruned via stats)
    //    WHERE k == 542 SUM(v), using full Parquet footer statistics pruning + ProjectionMask.
    if let Some(pq_path) = analytics_parquet_path {
        let pq_raw = Bytes::from(
            fs::read(pq_path).map_err(|e| format!("read {pq_path}: {e}"))?,
        );
        let pq_len = pq_raw.len() as u64;
        rows.push(run_timed(
            "parquet-64k-filter-sum",
            "rust-parquet-rs-60.3.0",
            "Rust (parquet-rs)",
            pq_len,
            "65536 rows (8 RGs, 7 pruned via stats) + ProjectionMask[k,v] WHERE k=542 SUM(v)",
            || {
                let builder = ParquetRecordBatchReaderBuilder::try_new(pq_raw.clone())
                    .expect("pq analytics reader");
                let meta = builder.metadata();
                let mut keep_rgs = Vec::new();
                for (rg_i, rg) in meta.row_groups().iter().enumerate() {
                    let keep = match rg.column(0).statistics() {
                        Some(Statistics::Int32(st)) => {
                            if let (Some(&lo), Some(&hi)) = (st.min_opt(), st.max_opt()) {
                                lo <= 542 && 542 <= hi
                            } else {
                                true
                            }
                        }
                        _ => true,
                    };
                    if keep {
                        keep_rgs.push(rg_i);
                    }
                }
                let mask = ProjectionMask::roots(builder.parquet_schema(), [0, 1]);
                let reader = builder
                    .with_row_groups(keep_rgs)
                    .with_projection(mask)
                    .with_batch_size(8192)
                    .build()
                    .expect("pq analytics build");
                let mut count: u64 = 0;
                let mut sum_v: i64 = 0;
                for rb_res in reader {
                    let rb = rb_res.expect("pq analytics batch");
                    let k_col = rb.column(0).as_any().downcast_ref::<Int32Array>().unwrap();
                    let v_col = rb.column(1).as_any().downcast_ref::<Int64Array>().unwrap();
                    for i in 0..rb.num_rows() {
                        if k_col.value(i) == 542 {
                            count += 1;
                            sum_v = sum_v.wrapping_add(v_col.value(i));
                        }
                    }
                }
                let ck = count.wrapping_mul(31).wrapping_add(sum_v as u64);
                (count, ck)
            },
        ));
    }

    let out = serde_json::to_string_pretty(&rows).map_err(|e| e.to_string())?;
    println!("{out}");
    Ok(())
}
