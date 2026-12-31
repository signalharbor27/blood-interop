mod arrow_ops;
mod bench;
mod parquet_ops;
mod protocol;

use std::io::{self, BufRead, Write};

use protocol::{Request, Response, ORACLE_VERSION};

fn handle_request(req: Request) -> Response {
    match req {
        Request::Version => Response::version(),
        Request::ReadParquet {
            data_b64,
            validate_crc,
        } => match parquet_ops::read_parquet_bytes(&data_b64, validate_crc) {
            Ok(res) => Response {
                ok: true,
                error: String::new(),
                oracle_version: ORACLE_VERSION.to_string(),
                data_b64: String::new(),
                parquet_read: Some(res),
                parquet_truth: None,
                arrow_read: None,
            },
            Err(e) => Response::err(e),
        },
        Request::WriteParquetFlat {
            codec,
            data_page_v2,
            dictionary,
            delta_encoding,
            filter_eq_k,
            rows,
        } => match parquet_ops::write_parquet_flat(
            &codec,
            data_page_v2,
            dictionary,
            delta_encoding,
            filter_eq_k,
            &rows,
        ) {
            Ok((data_b64, truth)) => Response {
                ok: true,
                error: String::new(),
                oracle_version: ORACLE_VERSION.to_string(),
                data_b64,
                parquet_read: None,
                parquet_truth: Some(truth),
                arrow_read: None,
            },
            Err(e) => Response::err(e),
        },
        Request::ReadArrowIpc { format, data_b64 } => {
            match arrow_ops::read_arrow_ipc(&format, &data_b64) {
                Ok(res) => Response {
                    ok: true,
                    error: String::new(),
                    oracle_version: ORACLE_VERSION.to_string(),
                    data_b64: String::new(),
                    parquet_read: None,
                    parquet_truth: None,
                    arrow_read: Some(res),
                },
                Err(e) => Response::err(e),
            }
        }
        Request::WriteArrowIpc {
            format,
            codec,
            alignment,
            profile,
        } => match arrow_ops::write_arrow_ipc(&format, &codec, alignment, &profile) {
            Ok(data_b64) => Response {
                ok: true,
                error: String::new(),
                oracle_version: ORACLE_VERSION.to_string(),
                data_b64,
                parquet_read: None,
                parquet_truth: None,
                arrow_read: None,
            },
            Err(e) => Response::err(e),
        },
    }
}

fn main() {
    let arg1 = std::env::args().nth(1);
    if matches!(arg1.as_deref(), Some("--help" | "-h")) {
        println!("parquet-arrow-rs: Apache parquet-rs & arrow-rs differential oracle and benchmark");
        println!("usage: parquet-arrow-rs [--bench [analytics-64k.parquet]]");
        return;
    }
    if arg1.as_deref() == Some("--bench") {
        let analytics_path = std::env::args().nth(2);
        if let Err(e) = bench::run_all_benches(analytics_path.as_deref()) {
            eprintln!("bench error: {e}");
            std::process::exit(2);
        }
        return;
    }
    let stdin = io::stdin();
    let stdout = io::stdout();
    let mut out = stdout.lock();

    for line_res in stdin.lock().lines() {
        let line = match line_res {
            Ok(l) => l,
            Err(_) => break,
        };
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let resp = match serde_json::from_str::<Request>(trimmed) {
            Ok(req) => handle_request(req),
            Err(e) => Response::err(format!("malformed request JSON: {e}")),
        };
        let encoded = serde_json::to_string(&resp).expect("serialize response");
        if writeln!(out, "{encoded}").is_err() || out.flush().is_err() {
            break;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use protocol::FlatParquetRow;

    #[test]
    fn parquet_flat_roundtrip_all_codecs() {
        let rows = vec![
            FlatParquetRow {
                k: Some(1),
                v: Some(-100),
                u: Some(u64::MAX),
                d: Some(-0.0),
                s: Some("alpha".into()),
            },
            FlatParquetRow {
                k: None,
                v: Some(42),
                u: None,
                d: Some(f64::NAN),
                s: None,
            },
            FlatParquetRow {
                k: Some(1),
                v: Some(500),
                u: Some(0),
                d: Some(2.5),
                s: Some("zeta".into()),
            },
        ];
        for codec in ["uncompressed", "snappy", "gzip", "zstd"] {
            let (b64, truth) =
                parquet_ops::write_parquet_flat(codec, false, true, false, 1, &rows)
                    .expect("write parquet");
            assert_eq!(truth.k_sum, "2");
            assert_eq!(truth.filter_matched, 2);
            assert_eq!(truth.filter_v_sum, "400");
            assert_eq!(truth.u_max, u64::MAX);

            let read = parquet_ops::read_parquet_bytes(&b64, false).expect("read parquet");
            assert_eq!(read.num_rows, 3);
            assert_eq!(read.columns[3].cells[0], "f64:8000000000000000");
            assert_eq!(read.columns[4].cells[1], "null");
            assert!(!read.chunks.is_empty());
        }
    }

    #[test]
    fn parquet_crc_verification_rejects_missing_and_corrupt_crc() {
        use arrow_array::Int32Array;
        use arrow_schema::{DataType, Field, Schema};
        use base64::engine::general_purpose::STANDARD as B64;
        use base64::Engine;
        use parquet::arrow::ArrowWriter;
        use parquet::file::properties::WriterProperties;
        use std::sync::Arc;

        // 1. parquet-rs without CRC must be rejected when validate_crc=true, accepted when false.
        let schema = Arc::new(Schema::new(vec![Field::new("x", DataType::Int32, false)]));
        let batch = arrow_array::RecordBatch::try_new(
            schema.clone(),
            vec![Arc::new(Int32Array::from(vec![10, 20, 30, 40]))],
        )
        .unwrap();
        let props = WriterProperties::builder().set_dictionary_enabled(false).build();
        let mut buf = Vec::new();
        {
            let mut w = ArrowWriter::try_new(&mut buf, schema, Some(props)).unwrap();
            w.write(&batch).unwrap();
            w.close().unwrap();
        }
        let b64 = B64.encode(&buf);
        let no_crc_err = parquet_ops::read_parquet_bytes(&b64, true)
            .expect_err("missing CRC must fail when validate_crc=true");
        assert!(no_crc_err.contains("CRC"), "unexpected err: {no_crc_err}");
        assert!(parquet_ops::read_parquet_bytes(&b64, false).is_ok());

        // 2. Construct a valid Thrift PageHeader (DATA_PAGE) with IEEE CRC-32 and prove
        //    scan_chunk_pages accepts intact bytes and rejects a 1-bit payload flip.
        fn push_zigzag_i32(out: &mut Vec<u8>, v: i32) {
            let mut zz = ((v << 1) ^ (v >> 31)) as u32;
            loop {
                let mut b = (zz & 0x7f) as u8;
                zz >>= 7;
                if zz != 0 {
                    b |= 0x80;
                }
                out.push(b);
                if zz == 0 {
                    break;
                }
            }
        }
        let payload = [10u8, 0, 0, 0, 20, 0, 0, 0];
        let crc = crc32fast::hash(&payload) as i32;
        let mut chunk = Vec::new();
        chunk.push((1 << 4) | 5); // field 1: type (i32) = 0 (DATA_PAGE)
        push_zigzag_i32(&mut chunk, 0);
        chunk.push((1 << 4) | 5); // field 2: uncompressed_page_size
        push_zigzag_i32(&mut chunk, payload.len() as i32);
        chunk.push((1 << 4) | 5); // field 3: compressed_page_size
        push_zigzag_i32(&mut chunk, payload.len() as i32);
        chunk.push((1 << 4) | 5); // field 4: crc
        push_zigzag_i32(&mut chunk, crc);
        chunk.push(0); // stop
        let payload_off = chunk.len();
        chunk.extend_from_slice(&payload);

        let ok = parquet_ops::scan_chunk_pages(&chunk, true).expect("valid CRC page");
        assert_eq!(ok.total_pages, 1);
        assert_eq!(ok.pages_with_crc, 1);
        assert_eq!(ok.num_data_pages, 1);

        let mut corrupt = chunk.clone();
        corrupt[payload_off] ^= 0x01;
        let bad_err = parquet_ops::scan_chunk_pages(&corrupt, true)
            .expect_err("corrupted payload must fail CRC verification");
        assert!(
            bad_err.contains("CRC checksum mismatch"),
            "unexpected err: {bad_err}"
        );

        // 3. Deeply nested malformed Thrift structs must fail cleanly at the depth bound.
        let deep = vec![0x1cu8; 64]; // field delta +1, type 12 (STRUCT) repeated 64 times
        let depth_err = parquet_ops::scan_chunk_pages(&deep, false)
            .expect_err("deep Thrift nesting must be rejected");
        assert!(
            depth_err.contains("nesting depth"),
            "unexpected err: {depth_err}"
        );
    }

    #[test]
    fn arrow_ipc_roundtrip_stream_and_file() {
        for format in ["stream", "file"] {
            for codec in ["none", "lz4", "zstd"] {
                for profile in ["flat", "nested_dict"] {
                    let b64 = arrow_ops::write_arrow_ipc(format, codec, 64, profile)
                        .expect("write arrow");
                    let decoded =
                        arrow_ops::read_arrow_ipc(format, &b64).expect("read arrow");
                    assert_eq!(decoded.batches.len(), 1);
                    if profile == "flat" {
                        assert_eq!(decoded.batches[0].num_rows, 4);
                        assert_eq!(
                            decoded.batches[0].columns[6].cells[0],
                            "f64:8000000000000000"
                        );
                    } else {
                        assert_eq!(decoded.batches[0].num_rows, 3);
                        assert_eq!(decoded.batches[0].columns[0].cells[0], "[10,null,30]");
                    }
                }
            }
        }
    }
}
