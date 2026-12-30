use serde::{Deserialize, Serialize};

pub const ORACLE_VERSION: &str = "apache-arrow-rs-60.3.0";

#[derive(Debug, Deserialize)]
#[serde(tag = "op", rename_all = "snake_case")]
pub enum Request {
    Version,
    ReadParquet {
        data_b64: String,
        #[serde(default = "default_true")]
        validate_crc: bool,
    },
    WriteParquetFlat {
        codec: String,
        #[serde(default)]
        data_page_v2: bool,
        #[serde(default)]
        dictionary: bool,
        #[serde(default)]
        delta_encoding: bool,
        #[serde(default = "default_filter_eq")]
        filter_eq_k: i64,
        rows: Vec<FlatParquetRow>,
    },
    ReadArrowIpc {
        format: String,
        data_b64: String,
    },
    WriteArrowIpc {
        format: String,
        codec: String,
        alignment: u64,
        profile: String,
    },
}

fn default_true() -> bool {
    true
}

fn default_filter_eq() -> i64 {
    1
}

#[derive(Debug, Clone, Deserialize, Serialize)]
pub struct FlatParquetRow {
    pub k: Option<i32>,
    pub v: Option<i64>,
    pub u: Option<u64>,
    pub d: Option<f64>,
    pub s: Option<String>,
}

#[derive(Debug, Serialize)]
pub struct Response {
    pub ok: bool,
    pub error: String,
    pub oracle_version: String,
    pub data_b64: String,
    pub parquet_read: Option<ParquetReadResult>,
    pub parquet_truth: Option<ParquetFlatTruth>,
    pub arrow_read: Option<ArrowReadResult>,
}

impl Response {
    pub fn err(msg: impl Into<String>) -> Self {
        Self {
            ok: false,
            error: msg.into(),
            oracle_version: ORACLE_VERSION.to_string(),
            data_b64: String::new(),
            parquet_read: None,
            parquet_truth: None,
            arrow_read: None,
        }
    }

    pub fn version() -> Self {
        Self {
            ok: true,
            error: String::new(),
            oracle_version: ORACLE_VERSION.to_string(),
            data_b64: String::new(),
            parquet_read: None,
            parquet_truth: None,
            arrow_read: None,
        }
    }
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct KvPair {
    pub key: String,
    pub value: String,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct ParquetColStats {
    pub row_group: usize,
    pub col_name: String,
    pub has_stats: bool,
    pub null_count: Option<u64>,
    pub min_hex: String,
    pub max_hex: String,
    pub min_exact: Option<bool>,
    pub max_exact: Option<bool>,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct CanonicalColumn {
    pub name: String,
    pub type_label: String,
    /// Canonical per-row string encodings:
    /// - null -> "null"
    /// - bool -> "true" | "false"
    /// - ints/uints/dates/times/timestamps/durations/decimal128 -> decimal integer string
    /// - f32 -> "f32:xxxxxxxx" (8-char lowercase IEEE-754 hex bits)
    /// - f64 -> "f64:xxxxxxxxxxxxxxxx" (16-char lowercase IEEE-754 hex bits)
    /// - string/json -> "s:<utf8>"
    /// - binary/bson/fixed/uuid/decimal_fixed -> "b:<lowercase-hex>"
    /// - nested/dict -> canonical JSON-like bracketed encoding
    pub cells: Vec<String>,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct ParquetChunkMeta {
    pub row_group: usize,
    pub col_name: String,
    pub codec: String,
    pub encodings: Vec<String>,
    pub has_dict_page: bool,
    pub num_data_pages: usize,
    pub pages_with_crc: usize,
    pub total_pages: usize,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct ParquetReadResult {
    pub num_rows: usize,
    pub num_row_groups: usize,
    pub created_by: String,
    pub kv_metadata: Vec<KvPair>,
    pub columns: Vec<CanonicalColumn>,
    pub stats: Vec<ParquetColStats>,
    pub chunks: Vec<ParquetChunkMeta>,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct ParquetFlatTruth {
    pub num_rows: u64,
    pub k_count: u64,
    pub k_nulls: u64,
    pub k_sum: String,
    pub v_count: u64,
    pub v_nulls: u64,
    pub v_sum: String,
    pub u_count: u64,
    pub u_nulls: u64,
    pub u_sum: String,
    pub u_has_bounds: bool,
    pub u_min: u64,
    pub u_max: u64,
    pub d_count: u64,
    pub d_nulls: u64,
    pub d_has_bounds: bool,
    pub d_min_bits: String,
    pub d_max_bits: String,
    pub s_count: u64,
    pub s_nulls: u64,
    pub s_min: String,
    pub s_max: String,
    pub filter_eq_k: i64,
    pub filter_matched: u64,
    pub filter_v_has_val: bool,
    pub filter_v_sum: String,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct ArrowBatchCanonical {
    pub num_rows: usize,
    pub columns: Vec<CanonicalColumn>,
}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
pub struct ArrowReadResult {
    pub schema_metadata: Vec<KvPair>,
    pub field_names: Vec<String>,
    pub field_types: Vec<String>,
    pub batches: Vec<ArrowBatchCanonical>,
}

pub fn hex_encode(bytes: &[u8]) -> String {
    const HEX: &[u8; 16] = b"0123456789abcdef";
    let mut out = String::with_capacity(bytes.len() * 2);
    for &b in bytes {
        out.push(HEX[(b >> 4) as usize] as char);
        out.push(HEX[(b & 0x0f) as usize] as char);
    }
    out
}
