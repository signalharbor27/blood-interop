use std::sync::Arc;

use arrow_array::builder::{Float64Builder, Int32Builder, Int64Builder, StringBuilder, UInt64Builder};
use arrow_array::{Array, RecordBatch};
use arrow_schema::{DataType, Field as ArrowField, Schema as ArrowSchema};
use base64::engine::general_purpose::STANDARD as B64;
use base64::Engine;
use bytes::Bytes;
use parquet::arrow::arrow_reader::ParquetRecordBatchReaderBuilder;
use parquet::arrow::ArrowWriter;
use parquet::basic::{Compression, Encoding, GzipLevel, ZstdLevel};
use parquet::column::reader::ColumnReader;
use parquet::data_type::{ByteArray, FixedLenByteArray};
use parquet::file::properties::{WriterProperties, WriterVersion};
use parquet::file::reader::{FileReader, SerializedFileReader};
use parquet::file::statistics::Statistics;
use parquet::schema::types::ColumnDescriptor;

use crate::protocol::{
    hex_encode, CanonicalColumn, FlatParquetRow, KvPair, ParquetChunkMeta, ParquetColStats,
    ParquetFlatTruth, ParquetReadResult,
};

#[derive(Debug)]
pub(crate) struct PageScanSummary {
    pub(crate) has_dict_page: bool,
    pub(crate) num_data_pages: usize,
    pub(crate) pages_with_crc: usize,
    pub(crate) total_pages: usize,
}

const MAX_THRIFT_SKIP_DEPTH: usize = 32;

// Minimal Thrift TCompactProtocol reader for Parquet PageHeader (fields 1..4) so we can
// independently verify PageHeader.crc presence, exact IEEE CRC-32 over compressed page bytes,
// dictionary page presence, and exact data-page count.
struct CompactCursor<'a> {
    data: &'a [u8],
    pos: usize,
}

impl<'a> CompactCursor<'a> {
    fn new(data: &'a [u8]) -> Self {
        Self { data, pos: 0 }
    }

    fn read_u8(&mut self) -> Result<u8, String> {
        if self.pos >= self.data.len() {
            return Err("unexpected EOF in Thrift PageHeader".to_string());
        }
        let b = self.data[self.pos];
        self.pos += 1;
        Ok(b)
    }

    fn read_varint(&mut self) -> Result<u64, String> {
        let mut out = 0u64;
        let mut shift = 0u32;
        loop {
            let b = self.read_u8()?;
            out |= ((b & 0x7f) as u64) << shift;
            if (b & 0x80) == 0 {
                return Ok(out);
            }
            shift += 7;
            if shift >= 64 {
                return Err("Thrift varint overflow".to_string());
            }
        }
    }

    fn read_zigzag_i32(&mut self) -> Result<i32, String> {
        let v = self.read_varint()? as u32;
        Ok(((v >> 1) as i32) ^ -((v & 1) as i32))
    }

    fn skip_bytes(&mut self, n: usize) -> Result<(), String> {
        if self.pos.checked_add(n).is_none_or(|e| e > self.data.len()) {
            return Err("Thrift binary/string exceeds chunk".to_string());
        }
        self.pos += n;
        Ok(())
    }

    fn skip_value(&mut self, ftype: u8, depth: usize) -> Result<(), String> {
        if depth > MAX_THRIFT_SKIP_DEPTH {
            return Err("Thrift PageHeader nesting depth exceeded".to_string());
        }
        match ftype {
            1 | 2 => Ok(()), // bool true/false encoded in field header
            3 => {
                self.read_u8()?;
                Ok(())
            }
            4 | 5 | 6 => {
                let _ = self.read_varint()?;
                Ok(())
            }
            7 => self.skip_bytes(8),
            8 => {
                let len = self.read_varint()? as usize;
                self.skip_bytes(len)
            }
            9 | 10 => {
                let header = self.read_u8()?;
                let elem_type = header & 0x0f;
                let mut count = (header >> 4) as usize;
                if count == 15 {
                    count = self.read_varint()? as usize;
                }
                for _ in 0..count {
                    self.skip_collection_elem(elem_type, depth + 1)?;
                }
                Ok(())
            }
            11 => {
                let count = self.read_varint()? as usize;
                if count > 0 {
                    let kv = self.read_u8()?;
                    let kt = kv >> 4;
                    let vt = kv & 0x0f;
                    for _ in 0..count {
                        self.skip_collection_elem(kt, depth + 1)?;
                        self.skip_collection_elem(vt, depth + 1)?;
                    }
                }
                Ok(())
            }
            12 => self.skip_struct(depth + 1),
            other => Err(format!("unknown Thrift compact type {other}")),
        }
    }

    fn skip_collection_elem(&mut self, etype: u8, depth: usize) -> Result<(), String> {
        match etype {
            1 | 2 => {
                // In collections, booleans occupy 1 byte.
                self.read_u8()?;
                Ok(())
            }
            _ => self.skip_value(etype, depth),
        }
    }

    fn skip_struct(&mut self, depth: usize) -> Result<(), String> {
        if depth > MAX_THRIFT_SKIP_DEPTH {
            return Err("Thrift PageHeader nesting depth exceeded".to_string());
        }
        loop {
            let b = self.read_u8()?;
            if b == 0 {
                return Ok(());
            }
            let ftype = b & 0x0f;
            if (b >> 4) == 0 {
                let _ = self.read_zigzag_i32()?;
            }
            self.skip_value(ftype, depth)?;
        }
    }
}

pub(crate) fn scan_chunk_pages(
    chunk: &[u8],
    validate_crc: bool,
) -> Result<PageScanSummary, String> {
    let mut cur = CompactCursor::new(chunk);
    let mut summary = PageScanSummary {
        has_dict_page: false,
        num_data_pages: 0,
        pages_with_crc: 0,
        total_pages: 0,
    };

    while cur.pos < chunk.len() {
        let mut last_fid: i16 = 0;
        let mut page_type: Option<i32> = None;
        let mut comp_size: Option<i32> = None;
        let mut crc_opt: Option<i32> = None;

        loop {
            let b = cur.read_u8()?;
            if b == 0 {
                break;
            }
            let ftype = b & 0x0f;
            let delta = (b >> 4) as i16;
            let fid = if delta != 0 {
                last_fid + delta
            } else {
                cur.read_zigzag_i32()? as i16
            };
            last_fid = fid;
            match (fid, ftype) {
                (1, 5) => page_type = Some(cur.read_zigzag_i32()?),
                (3, 5) => comp_size = Some(cur.read_zigzag_i32()?),
                (4, 5) => crc_opt = Some(cur.read_zigzag_i32()?),
                _ => cur.skip_value(ftype, 0)?,
            }
        }

        let pt = page_type.ok_or_else(|| "PageHeader missing type".to_string())?;
        let csz = comp_size.ok_or_else(|| "PageHeader missing compressed_page_size".to_string())?;
        if csz < 0 {
            return Err(format!("negative compressed_page_size {csz}"));
        }
        let payload_start = cur.pos;
        let payload_end = payload_start
            .checked_add(csz as usize)
            .ok_or_else(|| "compressed_page_size overflow".to_string())?;
        if payload_end > chunk.len() {
            return Err("page payload exceeds column chunk bounds".to_string());
        }
        let payload = &chunk[payload_start..payload_end];
        cur.pos = payload_end;

        summary.total_pages += 1;
        match pt {
            2 => summary.has_dict_page = true,
            0 | 3 => summary.num_data_pages += 1,
            _ => {}
        }
        if let Some(expected_crc) = crc_opt {
            summary.pages_with_crc += 1;
            let actual = crc32fast::hash(payload);
            if actual != expected_crc as u32 {
                return Err(format!(
                    "Page CRC checksum mismatch: expected={:#010x} actual={:#010x}",
                    expected_crc as u32, actual
                ));
            }
        } else if validate_crc {
            return Err("PageHeader missing required CRC checksum".to_string());
        }
    }

    if validate_crc && summary.total_pages == 0 {
        return Err("column chunk has 0 pages while validate_crc=true".to_string());
    }
    Ok(summary)
}

pub fn read_parquet_bytes(data_b64: &str, validate_crc: bool) -> Result<ParquetReadResult, String> {
    let raw = B64
        .decode(data_b64.as_bytes())
        .map_err(|e| format!("invalid base64: {e}"))?;
    let bytes = Bytes::from(raw);

    // 1. Validate raw Parquet format, metadata, page CRCs (enabled via parquet "crc" feature),
    // and physical column decoding via SerializedFileReader.
    let file_reader = SerializedFileReader::new(bytes.clone())
        .map_err(|e| format!("parquet open failed: {e}"))?;

    let meta = file_reader.metadata();
    let file_meta = meta.file_metadata();
    let num_row_groups = meta.num_row_groups();
    let schema_descr = file_meta.schema_descr();
    let num_cols = schema_descr.num_columns();

    let created_by = file_meta.created_by().unwrap_or("").to_string();
    let mut kv_metadata: Vec<KvPair> = Vec::new();
    if let Some(kvs) = file_meta.key_value_metadata() {
        for kv in kvs {
            kv_metadata.push(KvPair {
                key: kv.key.clone(),
                value: kv.value.clone().unwrap_or_default(),
            });
        }
    }

    let mut columns: Vec<CanonicalColumn> = (0..num_cols)
        .map(|ci| {
            let descr = schema_descr.column(ci);
            CanonicalColumn {
                name: descr.name().to_string(),
                type_label: format_col_type(descr.as_ref()),
                cells: Vec::new(),
            }
        })
        .collect();

    let mut stats: Vec<ParquetColStats> = Vec::new();
    let mut chunks: Vec<ParquetChunkMeta> = Vec::new();
    let mut total_rows: usize = 0;

    for rg_idx in 0..num_row_groups {
        let rg_meta = meta.row_group(rg_idx);
        let rg_rows = rg_meta.num_rows() as usize;
        total_rows += rg_rows;
        let rg_reader = file_reader
            .get_row_group(rg_idx)
            .map_err(|e| format!("row group {rg_idx} open failed: {e}"))?;

        for col_idx in 0..num_cols {
            let descr = schema_descr.column(col_idx);
            let col_meta = rg_meta.column(col_idx);
            stats.push(extract_stats(rg_idx, descr.name(), col_meta.statistics()));

            let (chunk_start, chunk_len) = col_meta.byte_range();
            let cs = chunk_start as usize;
            let ce = cs
                .checked_add(chunk_len as usize)
                .ok_or_else(|| "column chunk range overflow".to_string())?;
            if ce > bytes.len() {
                return Err(format!(
                    "rg {rg_idx} col '{}' chunk range {cs}..{ce} exceeds file len {}",
                    descr.name(),
                    bytes.len()
                ));
            }
            let scan = scan_chunk_pages(&bytes[cs..ce], validate_crc)
                .map_err(|e| format!("rg {rg_idx} col '{}' page scan failed: {e}", descr.name()))?;
            let encodings: Vec<String> = col_meta
                .encodings()
                .map(|enc| format!("{enc:?}"))
                .collect();
            chunks.push(ParquetChunkMeta {
                row_group: rg_idx,
                col_name: descr.name().to_string(),
                codec: canonical_codec_name(col_meta.compression()),
                encodings,
                has_dict_page: scan.has_dict_page,
                num_data_pages: scan.num_data_pages,
                pages_with_crc: scan.pages_with_crc,
                total_pages: scan.total_pages,
            });

            let col_reader = rg_reader
                .get_column_reader(col_idx)
                .map_err(|e| format!("rg {rg_idx} col '{}' reader failed: {e}", descr.name()))?;
            let decoded = decode_physical_column(col_reader, descr.as_ref(), rg_rows)
                .map_err(|e| format!("rg {rg_idx} col '{}' decode failed: {e}", descr.name()))?;
            columns[col_idx].cells.extend(decoded);
        }
    }

    // 2. Also verify Apache Arrow Parquet reader accepts the file cleanly when supported.
    // Note: arrow-rs supports all standard flat Parquet types (including JSON/BSON/UUID/Decimal).
    let arrow_builder = ParquetRecordBatchReaderBuilder::try_new(bytes)
        .map_err(|e| format!("parquet-arrow builder failed: {e}"))?;
    let arrow_reader = arrow_builder
        .build()
        .map_err(|e| format!("parquet-arrow reader build failed: {e}"))?;
    let mut arrow_rows = 0usize;
    for batch_res in arrow_reader {
        let batch = batch_res.map_err(|e| format!("parquet-arrow batch read failed: {e}"))?;
        arrow_rows += batch.num_rows();
    }
    if arrow_rows != total_rows {
        return Err(format!(
            "parquet-arrow row count mismatch: physical={total_rows}, arrow={arrow_rows}"
        ));
    }

    Ok(ParquetReadResult {
        num_rows: total_rows,
        num_row_groups,
        created_by,
        kv_metadata,
        columns,
        stats,
        chunks,
    })
}

fn canonical_codec_name(c: Compression) -> String {
    match c {
        Compression::UNCOMPRESSED => "UNCOMPRESSED".to_string(),
        Compression::SNAPPY => "SNAPPY".to_string(),
        Compression::GZIP(_) => "GZIP".to_string(),
        Compression::LZO => "LZO".to_string(),
        Compression::BROTLI(_) => "BROTLI".to_string(),
        Compression::LZ4 => "LZ4".to_string(),
        Compression::ZSTD(_) => "ZSTD".to_string(),
        Compression::LZ4_RAW => "LZ4_RAW".to_string(),
    }
}

fn format_col_type(descr: &ColumnDescriptor) -> String {
    use parquet::basic::{LogicalType, TimeUnit};
    let pt = format!("{:?}", descr.physical_type());
    let unit_str = |u: TimeUnit| match u {
        TimeUnit::MILLIS => "MILLIS",
        TimeUnit::MICROS => "MICROS",
        TimeUnit::NANOS => "NANOS",
    };
    match descr.logical_type_ref() {
        None => pt,
        Some(LogicalType::String) => format!("{pt}:STRING"),
        Some(LogicalType::Json) => format!("{pt}:JSON"),
        Some(LogicalType::Bson) => format!("{pt}:BSON"),
        Some(LogicalType::Uuid) => format!("{pt}:UUID"),
        Some(LogicalType::Date) => format!("{pt}:DATE"),
        Some(LogicalType::Integer(i)) => {
            format!("{pt}:INT({},signed={})", i.bit_width, i.is_signed)
        }
        Some(LogicalType::Decimal(d)) => {
            format!("{pt}:DECIMAL({},{})", d.precision, d.scale)
        }
        Some(LogicalType::Time(t)) => format!(
            "{pt}:TIME({},utc={})",
            unit_str(t.unit),
            t.is_adjusted_to_u_t_c
        ),
        Some(LogicalType::Timestamp(t)) => format!(
            "{pt}:TIMESTAMP({},utc={})",
            unit_str(t.unit),
            t.is_adjusted_to_u_t_c
        ),
        Some(other) => format!("{pt}:{other:?}"),
    }
}

fn extract_stats(rg_idx: usize, col_name: &str, st: Option<&Statistics>) -> ParquetColStats {
    let Some(s) = st else {
        return ParquetColStats {
            row_group: rg_idx,
            col_name: col_name.to_string(),
            has_stats: false,
            null_count: None,
            min_hex: String::new(),
            max_hex: String::new(),
            min_exact: None,
            max_exact: None,
        };
    };
    let min_hex = s.min_bytes_opt().map(hex_encode).unwrap_or_default();
    let max_hex = s.max_bytes_opt().map(hex_encode).unwrap_or_default();
    ParquetColStats {
        row_group: rg_idx,
        col_name: col_name.to_string(),
        has_stats: true,
        null_count: s.null_count_opt(),
        min_hex,
        max_hex,
        min_exact: Some(s.min_is_exact()),
        max_exact: Some(s.max_is_exact()),
    }
}

fn decode_physical_column(
    reader: ColumnReader,
    descr: &ColumnDescriptor,
    expected_rows: usize,
) -> Result<Vec<String>, String> {
    let max_def = descr.max_def_level();
    let is_optional = max_def > 0;
    let is_string_like = matches!(
        descr.logical_type_ref(),
        Some(parquet::basic::LogicalType::String | parquet::basic::LogicalType::Json)
    );

    let mut out = Vec::with_capacity(expected_rows);
    macro_rules! read_typed {
        ($typed:expr, $T:ty, $fmt:expr) => {{
            let mut r = $typed;
            let mut values: Vec<$T> = Vec::with_capacity(expected_rows);
            let mut def_levels: Vec<i16> = Vec::with_capacity(if is_optional { expected_rows } else { 0 });
            let mut read_total = 0usize;
            while read_total < expected_rows {
                let want = expected_rows - read_total;
                values.clear();
                def_levels.clear();
                let (_records_read, vals_read, levels_read) = r
                    .read_records(
                        want,
                        if is_optional {
                            Some(&mut def_levels)
                        } else {
                            None
                        },
                        None,
                        &mut values,
                    )
                    .map_err(|e| format!("{e}"))?;
                if levels_read == 0 {
                    break;
                }
                if is_optional {
                    let mut vi = 0usize;
                    for &dl in &def_levels[..levels_read] {
                        if dl == max_def {
                            out.push($fmt(&values[vi]));
                            vi += 1;
                        } else {
                            out.push("null".to_string());
                        }
                    }
                    if vi != vals_read {
                        return Err(format!("def_level non-null count {vi} != vals_read {vals_read}"));
                    }
                } else {
                    for v in &values[..vals_read] {
                        out.push($fmt(v));
                    }
                }
                read_total += levels_read;
            }
        }};
    }

    match reader {
        ColumnReader::BoolColumnReader(r) => {
            read_typed!(r, bool, |v: &bool| if *v { "true".to_string() } else { "false".to_string() });
        }
        ColumnReader::Int32ColumnReader(r) => {
            let is_unsigned = matches!(
                descr.logical_type_ref(),
                Some(parquet::basic::LogicalType::Integer(int_ty)) if !int_ty.is_signed
            );
            read_typed!(r, i32, |v: &i32| {
                if is_unsigned {
                    (*v as u32).to_string()
                } else {
                    v.to_string()
                }
            });
        }
        ColumnReader::Int64ColumnReader(r) => {
            let is_unsigned = matches!(
                descr.logical_type_ref(),
                Some(parquet::basic::LogicalType::Integer(int_ty)) if !int_ty.is_signed
            );
            read_typed!(r, i64, |v: &i64| {
                if is_unsigned {
                    (*v as u64).to_string()
                } else {
                    v.to_string()
                }
            });
        }
        ColumnReader::FloatColumnReader(r) => {
            read_typed!(r, f32, |v: &f32| format!("f32:{:08x}", v.to_bits()));
        }
        ColumnReader::DoubleColumnReader(r) => {
            read_typed!(r, f64, |v: &f64| format!("f64:{:016x}", v.to_bits()));
        }
        ColumnReader::ByteArrayColumnReader(r) => {
            read_typed!(r, ByteArray, |v: &ByteArray| {
                if is_string_like {
                    match std::str::from_utf8(v.data()) {
                        Ok(s) => format!("s:{s}"),
                        Err(_) => format!("b:{}", hex_encode(v.data())),
                    }
                } else {
                    format!("b:{}", hex_encode(v.data()))
                }
            });
        }
        ColumnReader::FixedLenByteArrayColumnReader(r) => {
            read_typed!(r, FixedLenByteArray, |v: &FixedLenByteArray| {
                format!("b:{}", hex_encode(v.data()))
            });
        }
        ColumnReader::Int96ColumnReader(_) => {
            return Err("unexpected INT96 column".to_string());
        }
    }

    if out.len() != expected_rows {
        return Err(format!(
            "decoded {} rows, expected {expected_rows}",
            out.len()
        ));
    }
    Ok(out)
}

pub fn write_parquet_flat(
    codec_name: &str,
    data_page_v2: bool,
    dictionary: bool,
    delta_encoding: bool,
    filter_eq_k: i64,
    rows: &[FlatParquetRow],
) -> Result<(String, ParquetFlatTruth), String> {
    let codec = match codec_name {
        "uncompressed" => Compression::UNCOMPRESSED,
        "snappy" => Compression::SNAPPY,
        "gzip" => Compression::GZIP(GzipLevel::default()),
        "zstd" => Compression::ZSTD(ZstdLevel::default()),
        other => return Err(format!("unsupported codec '{other}'")),
    };

    let schema = Arc::new(ArrowSchema::new(vec![
        ArrowField::new("k", DataType::Int32, true),
        ArrowField::new("v", DataType::Int64, true),
        ArrowField::new("u", DataType::UInt64, true),
        ArrowField::new("d", DataType::Float64, true),
        ArrowField::new("s", DataType::Utf8, true),
    ]));

    let mut kb = Int32Builder::with_capacity(rows.len());
    let mut vb = Int64Builder::with_capacity(rows.len());
    let mut ub = UInt64Builder::with_capacity(rows.len());
    let mut db = Float64Builder::with_capacity(rows.len());
    let mut sb = StringBuilder::with_capacity(rows.len(), rows.len() * 8);

    let mut k_count = 0u64;
    let mut k_nulls = 0u64;
    let mut k_sum: i128 = 0;
    let mut v_count = 0u64;
    let mut v_nulls = 0u64;
    let mut v_sum: i128 = 0;
    let mut u_count = 0u64;
    let mut u_nulls = 0u64;
    let mut u_sum: i128 = 0;
    let mut u_min = u64::MAX;
    let mut u_max = 0u64;
    let mut d_count = 0u64;
    let mut d_nulls = 0u64;
    let mut d_min: Option<f64> = None;
    let mut d_max: Option<f64> = None;
    let mut s_count = 0u64;
    let mut s_nulls = 0u64;
    let mut s_min: Option<String> = None;
    let mut s_max: Option<String> = None;
    let mut filter_matched = 0u64;
    let mut filter_v_has_val = false;
    let mut filter_v_sum: i128 = 0;

    for r in rows {
        match r.k {
            Some(x) => {
                kb.append_value(x);
                k_count += 1;
                k_sum += x as i128;
            }
            None => {
                kb.append_null();
                k_nulls += 1;
            }
        }
        match r.v {
            Some(x) => {
                vb.append_value(x);
                v_count += 1;
                v_sum += x as i128;
            }
            None => {
                vb.append_null();
                v_nulls += 1;
            }
        }
        match r.u {
            Some(x) => {
                ub.append_value(x);
                u_count += 1;
                u_sum += x as i128;
                if x < u_min {
                    u_min = x;
                }
                if x > u_max {
                    u_max = x;
                }
            }
            None => {
                ub.append_null();
                u_nulls += 1;
            }
        }
        match r.d {
            Some(x) => {
                db.append_value(x);
                d_count += 1;
                if !x.is_nan() {
                    d_min = Some(match d_min {
                        Some(m) if m <= x => m,
                        _ => x,
                    });
                    d_max = Some(match d_max {
                        Some(m) if m >= x => m,
                        _ => x,
                    });
                }
            }
            None => {
                db.append_null();
                d_nulls += 1;
            }
        }
        match &r.s {
            Some(x) => {
                sb.append_value(x);
                s_count += 1;
                s_min = Some(match &s_min {
                    Some(m) if m.as_bytes() <= x.as_bytes() => m.clone(),
                    _ => x.clone(),
                });
                s_max = Some(match &s_max {
                    Some(m) if m.as_bytes() >= x.as_bytes() => m.clone(),
                    _ => x.clone(),
                });
            }
            None => {
                sb.append_null();
                s_nulls += 1;
            }
        }
        if r.k.map(|kv| kv as i64 == filter_eq_k).unwrap_or(false) {
            filter_matched += 1;
            if let Some(vv) = r.v {
                filter_v_has_val = true;
                filter_v_sum += vv as i128;
            }
        }
    }

    let batch = RecordBatch::try_new(
        schema.clone(),
        vec![
            Arc::new(kb.finish()) as Arc<dyn Array>,
            Arc::new(vb.finish()) as Arc<dyn Array>,
            Arc::new(ub.finish()) as Arc<dyn Array>,
            Arc::new(db.finish()) as Arc<dyn Array>,
            Arc::new(sb.finish()) as Arc<dyn Array>,
        ],
    )
    .map_err(|e| format!("record batch build failed: {e}"))?;

    let mut props_builder = WriterProperties::builder()
        .set_compression(codec)
        .set_dictionary_enabled(dictionary)
        .set_writer_version(if data_page_v2 {
            WriterVersion::PARQUET_2_0
        } else {
            WriterVersion::PARQUET_1_0
        })
        .set_max_row_group_row_count(Some(4.max(rows.len() / 2)));

    // Blood's pkg/parquet/README.md documents DELTA_BYTE_ARRAY / DELTA_LENGTH_BYTE_ARRAY
    // as out-of-scope for the reader. Under PARQUET_2_0 with dictionary=false, parquet-rs
    // defaults BYTE_ARRAY columns to DELTA_BYTE_ARRAY unless PLAIN is requested explicitly.
    if data_page_v2 && !dictionary {
        props_builder = props_builder.set_column_encoding("s".into(), Encoding::PLAIN);
    }

    if delta_encoding {
        props_builder = props_builder
            .set_dictionary_enabled(false)
            .set_column_encoding("k".into(), Encoding::DELTA_BINARY_PACKED)
            .set_column_encoding("v".into(), Encoding::DELTA_BINARY_PACKED)
            .set_column_encoding("s".into(), Encoding::PLAIN);
    }

    let props = props_builder.build();
    let mut buf: Vec<u8> = Vec::new();
    {
        let mut writer = ArrowWriter::try_new(&mut buf, schema, Some(props))
            .map_err(|e| format!("arrow parquet writer init failed: {e}"))?;
        writer
            .write(&batch)
            .map_err(|e| format!("arrow parquet write failed: {e}"))?;
        writer
            .close()
            .map_err(|e| format!("arrow parquet close failed: {e}"))?;
    }

    let truth = ParquetFlatTruth {
        num_rows: rows.len() as u64,
        k_count,
        k_nulls,
        k_sum: k_sum.to_string(),
        v_count,
        v_nulls,
        v_sum: v_sum.to_string(),
        u_count,
        u_nulls,
        u_sum: u_sum.to_string(),
        u_has_bounds: u_count > 0,
        u_min: if u_count > 0 { u_min } else { 0 },
        u_max: if u_count > 0 { u_max } else { 0 },
        d_count,
        d_nulls,
        d_has_bounds: d_min.is_some(),
        d_min_bits: d_min.map(|v| format!("{:016x}", v.to_bits())).unwrap_or_default(),
        d_max_bits: d_max.map(|v| format!("{:016x}", v.to_bits())).unwrap_or_default(),
        s_count,
        s_nulls,
        s_min: s_min.unwrap_or_default(),
        s_max: s_max.unwrap_or_default(),
        filter_eq_k,
        filter_matched,
        filter_v_has_val,
        filter_v_sum: filter_v_sum.to_string(),
    };
    Ok((B64.encode(&buf), truth))
}
