use std::collections::HashMap;
use std::io::Cursor;
use std::sync::Arc;

use arrow_array::builder::{
    BinaryBuilder, BooleanBuilder, Decimal128Builder, FixedSizeBinaryBuilder, Float32Builder,
    Float64Builder, Int32Builder, Int64Builder, ListBuilder, StringBuilder, StringDictionaryBuilder,
    UInt32Builder, UInt64Builder,
};
use arrow_array::cast::AsArray;
use arrow_array::types::{
    Date32Type, Date64Type, Decimal128Type, DurationMicrosecondType, DurationMillisecondType,
    DurationNanosecondType, DurationSecondType, Float32Type, Float64Type, Int16Type, Int32Type,
    Int64Type, Int8Type, Time32MillisecondType, Time32SecondType, Time64MicrosecondType,
    Time64NanosecondType, TimestampMicrosecondType, TimestampMillisecondType,
    TimestampNanosecondType, TimestampSecondType, UInt16Type, UInt32Type, UInt64Type, UInt8Type,
};
use arrow_array::{Array, ArrayRef, RecordBatch, StructArray};
use arrow_buffer::NullBuffer;
use arrow_ipc::reader::{FileReader, StreamReader};
use arrow_ipc::writer::{FileWriter, IpcWriteOptions, StreamWriter};
use arrow_ipc::CompressionType;
use arrow_schema::{DataType, Field, Fields, Schema, TimeUnit};
use base64::engine::general_purpose::STANDARD as B64;
use base64::Engine;

use crate::protocol::{
    hex_encode, ArrowBatchCanonical, ArrowReadResult, CanonicalColumn, KvPair,
};

pub fn format_arrow_type(dt: &DataType) -> String {
    let tu = |u: &TimeUnit| match u {
        TimeUnit::Second => "Second",
        TimeUnit::Millisecond => "Millisecond",
        TimeUnit::Microsecond => "Microsecond",
        TimeUnit::Nanosecond => "Nanosecond",
    };
    match dt {
        DataType::Null => "Null".to_string(),
        DataType::Boolean => "Boolean".to_string(),
        DataType::Int8 => "Int8".to_string(),
        DataType::Int16 => "Int16".to_string(),
        DataType::Int32 => "Int32".to_string(),
        DataType::Int64 => "Int64".to_string(),
        DataType::UInt8 => "UInt8".to_string(),
        DataType::UInt16 => "UInt16".to_string(),
        DataType::UInt32 => "UInt32".to_string(),
        DataType::UInt64 => "UInt64".to_string(),
        DataType::Float32 => "Float32".to_string(),
        DataType::Float64 => "Float64".to_string(),
        DataType::Utf8 => "Utf8".to_string(),
        DataType::LargeUtf8 => "LargeUtf8".to_string(),
        DataType::Binary => "Binary".to_string(),
        DataType::LargeBinary => "LargeBinary".to_string(),
        DataType::FixedSizeBinary(w) => format!("FixedSizeBinary({w})"),
        DataType::Date32 => "Date32".to_string(),
        DataType::Date64 => "Date64".to_string(),
        DataType::Time32(u) => format!("Time32({})", tu(u)),
        DataType::Time64(u) => format!("Time64({})", tu(u)),
        DataType::Timestamp(u, tz) => match tz {
            Some(z) => format!("Timestamp({},tz={z})", tu(u)),
            None => format!("Timestamp({})", tu(u)),
        },
        DataType::Duration(u) => format!("Duration({})", tu(u)),
        DataType::Decimal128(p, s) => format!("Decimal128({p},{s})"),
        DataType::List(f) => format!("List({})", format_arrow_type(f.data_type())),
        DataType::LargeList(f) => format!("LargeList({})", format_arrow_type(f.data_type())),
        DataType::FixedSizeList(f, n) => {
            format!("FixedSizeList({},{n})", format_arrow_type(f.data_type()))
        }
        DataType::Struct(fs) => {
            let parts: Vec<String> = fs
                .iter()
                .map(|f| format!("{}:{}", f.name(), format_arrow_type(f.data_type())))
                .collect();
            format!("Struct({})", parts.join(","))
        }
        DataType::Dictionary(k, v) => {
            format!("Dictionary({},{})", format_arrow_type(k), format_arrow_type(v))
        }
        other => format!("{other:?}"),
    }
}

pub fn read_arrow_ipc(format: &str, data_b64: &str) -> Result<ArrowReadResult, String> {
    let raw = B64
        .decode(data_b64.as_bytes())
        .map_err(|e| format!("invalid base64: {e}"))?;

    let (schema, batches): (Arc<Schema>, Vec<RecordBatch>) = match format {
        "stream" => {
            let reader = StreamReader::try_new(Cursor::new(raw), None)
                .map_err(|e| format!("arrow-ipc stream open failed: {e}"))?;
            let schema = reader.schema();
            let mut out = Vec::new();
            for b in reader {
                out.push(b.map_err(|e| format!("arrow-ipc stream batch failed: {e}"))?);
            }
            (schema, out)
        }
        "file" => {
            let reader = FileReader::try_new(Cursor::new(raw), None)
                .map_err(|e| format!("arrow-ipc file open failed: {e}"))?;
            let schema = reader.schema();
            let mut out = Vec::new();
            for b in reader {
                out.push(b.map_err(|e| format!("arrow-ipc file batch failed: {e}"))?);
            }
            (schema, out)
        }
        other => return Err(format!("unsupported arrow ipc format '{other}'")),
    };

    let mut schema_metadata: Vec<KvPair> = schema
        .metadata()
        .iter()
        .map(|(k, v)| KvPair {
            key: k.clone(),
            value: v.clone(),
        })
        .collect();
    schema_metadata.sort_by(|a, b| a.key.cmp(&b.key).then_with(|| a.value.cmp(&b.value)));

    let field_names: Vec<String> = schema.fields().iter().map(|f| f.name().clone()).collect();
    let field_types: Vec<String> = schema
        .fields()
        .iter()
        .map(|f| format_arrow_type(f.data_type()))
        .collect();
    let mut canonical_batches = Vec::with_capacity(batches.len());
    for batch in &batches {
        let mut cols = Vec::with_capacity(batch.num_columns());
        for (i, col) in batch.columns().iter().enumerate() {
            let f = schema.field(i);
            let mut cells = Vec::with_capacity(col.len());
            for row in 0..col.len() {
                cells.push(format_arrow_cell(col.as_ref(), row)?);
            }
            cols.push(CanonicalColumn {
                name: f.name().clone(),
                type_label: format!("{:?}", f.data_type()),
                cells,
            });
        }
        canonical_batches.push(ArrowBatchCanonical {
            num_rows: batch.num_rows(),
            columns: cols,
        });
    }

    Ok(ArrowReadResult {
        schema_metadata,
        field_names,
        field_types,
        batches: canonical_batches,
    })
}

pub fn format_arrow_cell(arr: &dyn Array, row: usize) -> Result<String, String> {
    if arr.is_null(row) {
        return Ok("null".to_string());
    }
    Ok(match arr.data_type() {
        DataType::Null => "null".to_string(),
        DataType::Boolean => {
            if arr.as_boolean().value(row) {
                "true".to_string()
            } else {
                "false".to_string()
            }
        }
        DataType::Int8 => arr.as_primitive::<Int8Type>().value(row).to_string(),
        DataType::Int16 => arr.as_primitive::<Int16Type>().value(row).to_string(),
        DataType::Int32 => arr.as_primitive::<Int32Type>().value(row).to_string(),
        DataType::Int64 => arr.as_primitive::<Int64Type>().value(row).to_string(),
        DataType::UInt8 => arr.as_primitive::<UInt8Type>().value(row).to_string(),
        DataType::UInt16 => arr.as_primitive::<UInt16Type>().value(row).to_string(),
        DataType::UInt32 => arr.as_primitive::<UInt32Type>().value(row).to_string(),
        DataType::UInt64 => arr.as_primitive::<UInt64Type>().value(row).to_string(),
        DataType::Float32 => format!("f32:{:08x}", arr.as_primitive::<Float32Type>().value(row).to_bits()),
        DataType::Float64 => format!("f64:{:016x}", arr.as_primitive::<Float64Type>().value(row).to_bits()),
        DataType::Date32 => arr.as_primitive::<Date32Type>().value(row).to_string(),
        DataType::Date64 => arr.as_primitive::<Date64Type>().value(row).to_string(),
        DataType::Time32(TimeUnit::Second) => arr.as_primitive::<Time32SecondType>().value(row).to_string(),
        DataType::Time32(TimeUnit::Millisecond) => arr.as_primitive::<Time32MillisecondType>().value(row).to_string(),
        DataType::Time64(TimeUnit::Microsecond) => arr.as_primitive::<Time64MicrosecondType>().value(row).to_string(),
        DataType::Time64(TimeUnit::Nanosecond) => arr.as_primitive::<Time64NanosecondType>().value(row).to_string(),
        DataType::Timestamp(TimeUnit::Second, _) => arr.as_primitive::<TimestampSecondType>().value(row).to_string(),
        DataType::Timestamp(TimeUnit::Millisecond, _) => arr.as_primitive::<TimestampMillisecondType>().value(row).to_string(),
        DataType::Timestamp(TimeUnit::Microsecond, _) => arr.as_primitive::<TimestampMicrosecondType>().value(row).to_string(),
        DataType::Timestamp(TimeUnit::Nanosecond, _) => arr.as_primitive::<TimestampNanosecondType>().value(row).to_string(),
        DataType::Duration(TimeUnit::Second) => arr.as_primitive::<DurationSecondType>().value(row).to_string(),
        DataType::Duration(TimeUnit::Millisecond) => arr.as_primitive::<DurationMillisecondType>().value(row).to_string(),
        DataType::Duration(TimeUnit::Microsecond) => arr.as_primitive::<DurationMicrosecondType>().value(row).to_string(),
        DataType::Duration(TimeUnit::Nanosecond) => arr.as_primitive::<DurationNanosecondType>().value(row).to_string(),
        DataType::Decimal128(_, _) => arr.as_primitive::<Decimal128Type>().value(row).to_string(),
        DataType::Utf8 => format!("s:{}", arr.as_string::<i32>().value(row)),
        DataType::LargeUtf8 => format!("s:{}", arr.as_string::<i64>().value(row)),
        DataType::Binary => format!("b:{}", hex_encode(arr.as_binary::<i32>().value(row))),
        DataType::LargeBinary => format!("b:{}", hex_encode(arr.as_binary::<i64>().value(row))),
        DataType::FixedSizeBinary(_) => format!("b:{}", hex_encode(arr.as_fixed_size_binary().value(row))),
        DataType::List(_) => {
            let sub = arr.as_list::<i32>().value(row);
            format_list_items(sub.as_ref())?
        }
        DataType::LargeList(_) => {
            let sub = arr.as_list::<i64>().value(row);
            format_list_items(sub.as_ref())?
        }
        DataType::FixedSizeList(_, _) => {
            let sub = arr.as_fixed_size_list().value(row);
            format_list_items(sub.as_ref())?
        }
        DataType::Struct(_) => {
            let sa = arr.as_struct();
            let mut parts = Vec::with_capacity(sa.num_columns());
            for ci in 0..sa.num_columns() {
                parts.push(format_arrow_cell(sa.column(ci).as_ref(), row)?);
            }
            format!("{{{}}}", parts.join(","))
        }
        DataType::Dictionary(kt, _) => match kt.as_ref() {
            DataType::Int8 => format_dict_cell::<Int8Type>(arr, row)?,
            DataType::Int16 => format_dict_cell::<Int16Type>(arr, row)?,
            DataType::Int32 => format_dict_cell::<Int32Type>(arr, row)?,
            DataType::Int64 => format_dict_cell::<Int64Type>(arr, row)?,
            DataType::UInt8 => format_dict_cell::<UInt8Type>(arr, row)?,
            DataType::UInt16 => format_dict_cell::<UInt16Type>(arr, row)?,
            DataType::UInt32 => format_dict_cell::<UInt32Type>(arr, row)?,
            DataType::UInt64 => format_dict_cell::<UInt64Type>(arr, row)?,
            other => return Err(format!("unsupported dict key type {other:?}")),
        },
        other => return Err(format!("unsupported arrow type {other:?}")),
    })
}

fn format_list_items(sub: &dyn Array) -> Result<String, String> {
    let mut items = Vec::with_capacity(sub.len());
    for i in 0..sub.len() {
        items.push(format_arrow_cell(sub, i)?);
    }
    Ok(format!("[{}]", items.join(",")))
}

fn format_dict_cell<K: arrow_array::types::ArrowDictionaryKeyType>(
    arr: &dyn Array,
    row: usize,
) -> Result<String, String>
where
    K::Native: TryInto<usize>,
{
    let da = arr.as_dictionary::<K>();
    let key = da.keys().value(row);
    let idx: usize = key
        .try_into()
        .map_err(|_| "negative dictionary key".to_string())?;
    format_arrow_cell(da.values().as_ref(), idx)
}

pub fn write_arrow_ipc(
    format: &str,
    codec: &str,
    alignment: u64,
    profile: &str,
) -> Result<String, String> {
    let (schema, batches) = match profile {
        "flat" => build_flat_batches()?,
        "nested_dict" => build_nested_dict_batches()?,
        other => return Err(format!("unknown arrow write profile '{other}'")),
    };

    let align = if alignment == 64 { 64usize } else { 8usize };
    let mut opts = IpcWriteOptions::try_new(align, false, arrow_ipc::MetadataVersion::V5)
        .map_err(|e| format!("ipc options failed: {e}"))?;
    match codec {
        "none" => {}
        "lz4" => {
            opts = opts
                .try_with_compression(Some(CompressionType::LZ4_FRAME))
                .map_err(|e| format!("lz4 option failed: {e}"))?;
        }
        "zstd" => {
            opts = opts
                .try_with_compression(Some(CompressionType::ZSTD))
                .map_err(|e| format!("zstd option failed: {e}"))?;
        }
        other => return Err(format!("unsupported arrow codec '{other}'")),
    }

    let mut out = Vec::new();
    match format {
        "stream" => {
            let mut w = StreamWriter::try_new_with_options(&mut out, schema.as_ref(), opts)
                .map_err(|e| format!("stream writer init failed: {e}"))?;
            for b in &batches {
                w.write(b).map_err(|e| format!("stream write failed: {e}"))?;
            }
            w.finish().map_err(|e| format!("stream finish failed: {e}"))?;
        }
        "file" => {
            let mut w = FileWriter::try_new_with_options(&mut out, schema.as_ref(), opts)
                .map_err(|e| format!("file writer init failed: {e}"))?;
            for b in &batches {
                w.write(b).map_err(|e| format!("file write failed: {e}"))?;
            }
            w.finish().map_err(|e| format!("file finish failed: {e}"))?;
        }
        other => return Err(format!("unsupported format '{other}'")),
    }

    Ok(B64.encode(&out))
}

fn build_flat_batches() -> Result<(Arc<Schema>, Vec<RecordBatch>), String> {
    let mut meta = HashMap::new();
    meta.insert("producer".to_string(), "arrow-rs-oracle".to_string());
    let schema = Arc::new(Schema::new_with_metadata(
        vec![
            Field::new("b", DataType::Boolean, true),
            Field::new("i32", DataType::Int32, true),
            Field::new("i64", DataType::Int64, true),
            Field::new("u32", DataType::UInt32, false),
            Field::new("u64", DataType::UInt64, true),
            Field::new("f32", DataType::Float32, true),
            Field::new("f64", DataType::Float64, true),
            Field::new("s", DataType::Utf8, true),
            Field::new("bin", DataType::Binary, true),
            Field::new("fsb", DataType::FixedSizeBinary(4), true),
            Field::new("dec", DataType::Decimal128(18, 2), true),
        ],
        meta,
    ));

    let mut b_bld = BooleanBuilder::new();
    b_bld.append_value(true);
    b_bld.append_null();
    b_bld.append_value(false);
    b_bld.append_value(true);

    let mut i32_bld = Int32Builder::new();
    i32_bld.append_value(i32::MIN);
    i32_bld.append_value(0);
    i32_bld.append_null();
    i32_bld.append_value(i32::MAX);

    let mut i64_bld = Int64Builder::new();
    i64_bld.append_value(i64::MIN);
    i64_bld.append_null();
    i64_bld.append_value(-42);
    i64_bld.append_value(i64::MAX);

    let mut u32_bld = UInt32Builder::new();
    u32_bld.append_value(0);
    u32_bld.append_value(1);
    u32_bld.append_value(65536);
    u32_bld.append_value(u32::MAX);

    let mut u64_bld = UInt64Builder::new();
    u64_bld.append_value(0);
    u64_bld.append_null();
    u64_bld.append_value(1_000_000_000_000);
    u64_bld.append_value(u64::MAX);

    let mut f32_bld = Float32Builder::new();
    f32_bld.append_value(-0.0f32);
    f32_bld.append_value(1.5f32);
    f32_bld.append_null();
    f32_bld.append_value(f32::INFINITY);

    let mut f64_bld = Float64Builder::new();
    f64_bld.append_value(-0.0f64);
    f64_bld.append_value(f64::from_bits(0x7ff8_0000_0000_0001));
    f64_bld.append_value(f64::NEG_INFINITY);
    f64_bld.append_null();

    let mut s_bld = StringBuilder::new();
    s_bld.append_value("");
    s_bld.append_value("hello-blood");
    s_bld.append_null();
    s_bld.append_value("cafe\u{00e9}");

    let mut bin_bld = BinaryBuilder::new();
    bin_bld.append_value(b"\x00\xff\x10");
    bin_bld.append_null();
    bin_bld.append_value(b"");
    bin_bld.append_value(b"raw");

    let mut fsb_bld = FixedSizeBinaryBuilder::new(4);
    fsb_bld.append_value(b"abcd").map_err(|e| format!("{e}"))?;
    fsb_bld.append_null();
    fsb_bld.append_value(b"\x00\x01\x02\x03").map_err(|e| format!("{e}"))?;
    fsb_bld.append_value(b"zzzz").map_err(|e| format!("{e}"))?;

    let mut dec_bld = Decimal128Builder::new()
        .with_precision_and_scale(18, 2)
        .map_err(|e| format!("{e}"))?;
    dec_bld.append_value(-123_456_789_012i128);
    dec_bld.append_value(0i128);
    dec_bld.append_null();
    dec_bld.append_value(999_999_999_999i128);

    let batch = RecordBatch::try_new(
        schema.clone(),
        vec![
            Arc::new(b_bld.finish()),
            Arc::new(i32_bld.finish()),
            Arc::new(i64_bld.finish()),
            Arc::new(u32_bld.finish()),
            Arc::new(u64_bld.finish()),
            Arc::new(f32_bld.finish()),
            Arc::new(f64_bld.finish()),
            Arc::new(s_bld.finish()),
            Arc::new(bin_bld.finish()),
            Arc::new(fsb_bld.finish()),
            Arc::new(dec_bld.finish()),
        ],
    )
    .map_err(|e| format!("flat batch failed: {e}"))?;

    Ok((schema, vec![batch]))
}

fn build_nested_dict_batches() -> Result<(Arc<Schema>, Vec<RecordBatch>), String> {
    let list_item = Arc::new(Field::new("item", DataType::Int32, true));
    let struct_fields: Fields = vec![
        Arc::new(Field::new("x", DataType::Int64, false)),
        Arc::new(Field::new("tag", DataType::Utf8, true)),
    ]
    .into();
    let schema = Arc::new(Schema::new(vec![
        Field::new("nums", DataType::List(list_item), true),
        Field::new("pair", DataType::Struct(struct_fields.clone()), true),
        Field::new(
            "cat",
            DataType::Dictionary(Box::new(DataType::Int32), Box::new(DataType::Utf8)),
            true,
        ),
    ]));

    let mut lb = ListBuilder::new(Int32Builder::new());
    lb.values().append_value(10);
    lb.values().append_null();
    lb.values().append_value(30);
    lb.append(true);
    lb.append_null();
    lb.append(true); // empty list

    let mut sx = Int64Builder::new();
    sx.append_value(1);
    sx.append_value(2);
    sx.append_value(3);
    let mut stag = StringBuilder::new();
    stag.append_value("a");
    stag.append_null();
    stag.append_value("c");
    let struct_arr = StructArray::try_new(
        struct_fields,
        vec![Arc::new(sx.finish()) as ArrayRef, Arc::new(stag.finish()) as ArrayRef],
        Some(NullBuffer::from(vec![true, false, true])),
    )
    .map_err(|e| format!("struct build failed: {e}"))?;

    let mut db = StringDictionaryBuilder::<Int32Type>::new();
    db.append_value("alpha");
    db.append_null();
    db.append_value("alpha");

    let batch = RecordBatch::try_new(
        schema.clone(),
        vec![
            Arc::new(lb.finish()),
            Arc::new(struct_arr),
            Arc::new(db.finish()),
        ],
    )
    .map_err(|e| format!("nested batch failed: {e}"))?;

    Ok((schema, vec![batch]))
}
