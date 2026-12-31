use arrow_array::{Float64Array, Int64Array, RecordBatch, StringArray};
use arrow_ipc::reader::StreamReader;
use arrow_ipc::writer::{IpcWriteOptions, StreamWriter};
use arrow_ipc::{CompressionType, MetadataVersion};
use arrow_schema::{DataType, Field, Schema};
use bytes::{BufMut, Bytes, BytesMut};
use parquet::arrow::ArrowWriter;
use parquet::basic::{Compression, ZstdLevel};
use parquet::column::reader::ColumnReader;
use parquet::data_type::ByteArray;
use parquet::file::properties::WriterProperties;
use parquet::file::reader::{FileReader, SerializedFileReader};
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

    // 1. Apache parquet-rs 4,096 rows Zstd + dictionary write + direct low-level ColumnReader scan
    //    (reused BytesMut + zero-copy Bytes handoff via try_into_mut, no Arrow RecordBatch materialization).
    {
        let props = WriterProperties::builder()
            .set_compression(Compression::ZSTD(ZstdLevel::default()))
            .set_dictionary_enabled(true)
            .build();
        let mut buf: BytesMut = BytesMut::with_capacity(65536);
        let mut id_vals: Vec<i64> = Vec::with_capacity(N);
        let mut sc_vals: Vec<f64> = Vec::with_capacity(N);
        let mut tag_vals: Vec<ByteArray> = Vec::with_capacity(N);
        rows.push(run_timed(
            "parquet-4096-zstd",
            "rust-parquet-rs-60.3.0",
            "Rust (parquet-rs)",
            raw_pq_bytes,
            "4096 rows x 3 cols, Zstd+dict, write+3-col direct ColumnReader scan",
            || {
                buf.clear();
                {
                    let mut w = (&mut buf).writer();
                    let mut writer = ArrowWriter::try_new(&mut w, pq_schema.clone(), Some(props.clone()))
                        .expect("pq writer");
                    writer.write(&pq_batch).expect("pq write");
                    writer.close().expect("pq close");
                }
                let frozen: Bytes = std::mem::take(&mut buf).freeze();
                let file_len = frozen.len() as u64;

                let reader = SerializedFileReader::new(frozen.clone()).expect("pq reader");
                let mut id_sum: u64 = 0;
                let mut score_count: u64 = 0;
                let mut min_score: f64 = f64::INFINITY;
                let mut max_score: f64 = f64::NEG_INFINITY;
                let mut tag_count: u64 = 0;
                let mut min_tag: Option<Vec<u8>> = None;
                let mut max_tag: Option<Vec<u8>> = None;

                for rg_i in 0..reader.num_row_groups() {
                    let rg = reader.get_row_group(rg_i).expect("pq rg");
                    if let ColumnReader::Int64ColumnReader(mut cr) = rg.get_column_reader(0).expect("id col") {
                        loop {
                            id_vals.clear();
                            let (n, _, _) = cr.read_records(N, None, None, &mut id_vals).expect("read id");
                            if n == 0 { break; }
                            for &v in &id_vals {
                                id_sum = id_sum.wrapping_add(v as u64);
                            }
                        }
                    }
                    if let ColumnReader::DoubleColumnReader(mut cr) = rg.get_column_reader(1).expect("score col") {
                        loop {
                            sc_vals.clear();
                            let (n, _, _) = cr.read_records(N, None, None, &mut sc_vals).expect("read score");
                            if n == 0 { break; }
                            score_count += sc_vals.len() as u64;
                            for &sc in &sc_vals {
                                if sc < min_score { min_score = sc; }
                                if sc > max_score { max_score = sc; }
                            }
                        }
                    }
                    if let ColumnReader::ByteArrayColumnReader(mut cr) = rg.get_column_reader(2).expect("tag col") {
                        loop {
                            tag_vals.clear();
                            let (n, _, _) = cr.read_records(N, None, None, &mut tag_vals).expect("read tag");
                            if n == 0 { break; }
                            tag_count += tag_vals.len() as u64;
                            for ba in &tag_vals {
                                let b = ba.data();
                                if min_tag.as_deref().map_or(true, |m| b < m) {
                                    min_tag = Some(b.to_vec());
                                }
                                if max_tag.as_deref().map_or(true, |m| b > m) {
                                    max_tag = Some(b.to_vec());
                                }
                            }
                        }
                    }
                }
                drop(reader);
                buf = frozen
                    .try_into_mut()
                    .expect("parquet bench buffer must retain exclusive ownership for reuse");
                buf.clear();
                let ck = id_sum
                    .wrapping_mul(31)
                    .wrapping_add(score_count.wrapping_mul(17))
                    .wrapping_add(((min_score * 4.0) as u64).wrapping_mul(13))
                    .wrapping_add(((max_score * 4.0) as u64).wrapping_mul(11))
                    .wrapping_add(tag_count.wrapping_mul(7))
                    .wrapping_add((min_tag.as_ref().map_or(0, Vec::len) as u64).wrapping_mul(5))
                    .wrapping_add(max_tag.as_ref().map_or(0, Vec::len) as u64);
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

    // 3. Analytical Parquet pruning + direct ColumnReader scan: 65,536 rows (8 RGs, 7 pruned via stats)
    //    WHERE k == 542 SUM(v), matching Blood's direct column scan without Arrow RecordBatch materialization.
    if let Some(pq_path) = analytics_parquet_path {
        let pq_raw = Bytes::from(
            fs::read(pq_path).map_err(|e| format!("read {pq_path}: {e}"))?,
        );
        let pq_len = pq_raw.len() as u64;
        let mut k_buf: Vec<i32> = Vec::with_capacity(8192);
        let mut v_buf: Vec<i64> = Vec::with_capacity(8192);
        rows.push(run_timed(
            "parquet-64k-filter-sum",
            "rust-parquet-rs-60.3.0",
            "Rust (parquet-rs)",
            pq_len,
            "65536 rows (8 RGs, 7 pruned via stats) direct ColumnReader WHERE k=542 SUM(v)",
            || {
                let reader = SerializedFileReader::new(pq_raw.clone()).expect("pq analytics reader");
                let meta = reader.metadata();
                let mut count: u64 = 0;
                let mut sum_v: i64 = 0;
                for (rg_i, rg_meta) in meta.row_groups().iter().enumerate() {
                    let keep = match rg_meta.column(0).statistics() {
                        Some(Statistics::Int32(st)) => {
                            if let (Some(&lo), Some(&hi)) = (st.min_opt(), st.max_opt()) {
                                lo <= 542 && 542 <= hi
                            } else {
                                true
                            }
                        }
                        _ => true,
                    };
                    if !keep {
                        continue;
                    }
                    let rg = reader.get_row_group(rg_i).expect("pq analytics rg");
                    let ColumnReader::Int32ColumnReader(mut k_cr) = rg.get_column_reader(0).expect("k col") else {
                        panic!("expected Int32 k col");
                    };
                    let ColumnReader::Int64ColumnReader(mut v_cr) = rg.get_column_reader(1).expect("v col") else {
                        panic!("expected Int64 v col");
                    };
                    loop {
                        k_buf.clear();
                        v_buf.clear();
                        let (nk, _, _) = k_cr.read_records(8192, None, None, &mut k_buf).expect("read k");
                        if nk == 0 {
                            break;
                        }
                        let (nv, _, _) = v_cr.read_records(nk, None, None, &mut v_buf).expect("read v");
                        debug_assert_eq!(nk, nv);
                        for i in 0..k_buf.len() {
                            if k_buf[i] == 542 {
                                count += 1;
                                sum_v = sum_v.wrapping_add(v_buf[i]);
                            }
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parquet_bench_buffer_reclaims_without_reallocation() {
        let schema = Arc::new(Schema::new(vec![Field::new("id", DataType::Int64, false)]));
        let batch = RecordBatch::try_new(
            schema.clone(),
            vec![Arc::new(Int64Array::from(vec![1i64, 2, 3, 4]))],
        )
        .unwrap();
        let props = WriterProperties::builder().build();
        let mut buf = BytesMut::with_capacity(16384);
        let initial_ptr = buf.as_ptr();
        for _ in 0..3 {
            buf.clear();
            {
                let mut w = (&mut buf).writer();
                let mut writer = ArrowWriter::try_new(&mut w, schema.clone(), Some(props.clone())).unwrap();
                writer.write(&batch).unwrap();
                writer.close().unwrap();
            }
            let frozen = std::mem::take(&mut buf).freeze();
            let reader = SerializedFileReader::new(frozen.clone()).unwrap();
            assert_eq!(reader.num_row_groups(), 1);
            drop(reader);
            buf = frozen
                .try_into_mut()
                .expect("exclusive ownership must allow zero-copy BytesMut reclamation");
            assert_eq!(buf.as_ptr(), initial_ptr);
        }
    }
}
