mod bench;
mod bench_parsers;

use base64::engine::general_purpose::STANDARD as B64;
use base64::Engine;
use flate2::read::MultiGzDecoder;
use flate2::write::GzEncoder;
use flate2::Compression;
use serde::{Deserialize, Serialize};
use std::io::{self, BufRead, Read, Write};
use xz2::read::XzDecoder;
use xz2::write::XzEncoder;

const ORACLE_VERSION: &str = "libzstd+liblz4+liblzma+flate2";

#[derive(Deserialize)]
struct Req {
    op: String,
    #[serde(default)]
    codec: String,
    #[serde(default)]
    level: i32,
    #[serde(default = "default_max_out")]
    max_out: usize,
    #[serde(default)]
    data_b64: String,
}

fn default_max_out() -> usize {
    4 * 1024 * 1024
}

#[derive(Serialize)]
struct Resp {
    ok: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    version: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    out_b64: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
}

fn read_bounded<R: Read>(mut reader: R, max_out: usize) -> Result<Vec<u8>, String> {
    let mut out = Vec::new();
    let mut limited = reader.by_ref().take((max_out as u64).saturating_add(1));
    limited
        .read_to_end(&mut out)
        .map_err(|e| format!("decompress error: {e}"))?;
    if out.len() > max_out {
        return Err(format!("decompressed output exceeded max_out={max_out}"));
    }
    Ok(out)
}

fn do_compress(codec: &str, level: i32, input: &[u8]) -> Result<Vec<u8>, String> {
    match codec {
        "zstd" => {
            let lvl = if level == 0 { 3 } else { level.clamp(1, 19) };
            zstd::bulk::compress(input, lvl).map_err(|e| format!("zstd compress: {e}"))
        }
        "lz4-frame" => {
            let mut enc = lz4::EncoderBuilder::new()
                .level(level.clamp(0, 12) as u32)
                .checksum(lz4::ContentChecksum::ChecksumEnabled)
                .build(Vec::new())
                .map_err(|e| format!("lz4-frame builder: {e}"))?;
            enc.write_all(input)
                .map_err(|e| format!("lz4-frame write: {e}"))?;
            let (out, res) = enc.finish();
            res.map_err(|e| format!("lz4-frame finish: {e}"))?;
            Ok(out)
        }
        "lz4-block" => {
            lz4::block::compress(input, None, false).map_err(|e| format!("lz4-block compress: {e}"))
        }
        "xz" => {
            let lvl = level.clamp(0, 6) as u32;
            let mut enc = XzEncoder::new(Vec::new(), lvl);
            enc.write_all(input)
                .map_err(|e| format!("xz write: {e}"))?;
            enc.finish().map_err(|e| format!("xz finish: {e}"))
        }
        "gzip" => {
            let lvl = level.clamp(0, 9) as u32;
            let mut enc = GzEncoder::new(Vec::new(), Compression::new(lvl));
            enc.write_all(input)
                .map_err(|e| format!("gzip write: {e}"))?;
            enc.finish().map_err(|e| format!("gzip finish: {e}"))
        }
        other => Err(format!("unknown codec '{other}'")),
    }
}

fn do_decompress(codec: &str, input: &[u8], max_out: usize) -> Result<Vec<u8>, String> {
    match codec {
        "zstd" => {
            let dec = zstd::stream::read::Decoder::new(input)
                .map_err(|e| format!("zstd decoder init: {e}"))?;
            read_bounded(dec, max_out)
        }
        "lz4-frame" => {
            let dec = lz4::Decoder::new(input).map_err(|e| format!("lz4-frame init: {e}"))?;
            read_bounded(dec, max_out)
        }
        "lz4-block" => {
            if input.is_empty() {
                return Ok(Vec::new());
            }
            let cap = i32::try_from(max_out).map_err(|_| "max_out exceeds i32".to_string())?;
            lz4::block::decompress(input, Some(cap))
                .map_err(|e| format!("lz4-block decompress: {e}"))
        }
        "xz" => {
            let dec = XzDecoder::new_multi_decoder(input);
            read_bounded(dec, max_out)
        }
        "gzip" => {
            let dec = MultiGzDecoder::new(input);
            read_bounded(dec, max_out)
        }
        other => Err(format!("unknown codec '{other}'")),
    }
}

fn handle_line(line: &str) -> Resp {
    let req: Req = match serde_json::from_str(line) {
        Ok(r) => r,
        Err(e) => {
            return Resp {
                ok: false,
                version: None,
                out_b64: None,
                error: Some(format!("bad request json: {e}")),
            }
        }
    };
    if req.op == "version" {
        return Resp {
            ok: true,
            version: Some(ORACLE_VERSION.to_string()),
            out_b64: None,
            error: None,
        };
    }
    let data = match B64.decode(req.data_b64.as_bytes()) {
        Ok(d) => d,
        Err(e) => {
            return Resp {
                ok: false,
                version: None,
                out_b64: None,
                error: Some(format!("bad data_b64: {e}")),
            }
        }
    };
    let res = match req.op.as_str() {
        "compress" => do_compress(&req.codec, req.level, &data),
        "decompress" => do_decompress(&req.codec, &data, req.max_out),
        other => Err(format!("unknown op '{other}'")),
    };
    match res {
        Ok(out) => Resp {
            ok: true,
            version: None,
            out_b64: Some(B64.encode(&out)),
            error: None,
        },
        Err(e) => Resp {
            ok: false,
            version: None,
            out_b64: None,
            error: Some(e),
        },
    }
}

fn main() {
    let args: Vec<String> = std::env::args().collect();
    let flag = args.get(1).map(|s| s.as_str());
    if flag == Some("--help") || flag == Some("-h") {
        println!("compress-rs: C/Rust compression & SOTA parser differential oracle and benchmark");
        println!("usage: compress-rs [--bench|--bench-single|--bench-par8 <payload-64k.bin> <payload-8k.json> | --bench-parsers <fix_dir> <cm_spec_json> [only]]");
        return;
    }
    if flag == Some("--bench-parsers") {
        let fix_dir = args.get(2).map(|s| s.as_str()).unwrap_or("");
        let cm_spec = args.get(3).map(|s| s.as_str()).unwrap_or("");
        let only = args.get(4).map(|s| s.as_str()).unwrap_or("");
        if fix_dir.is_empty() || cm_spec.is_empty() {
            eprintln!("usage: compress-rs --bench-parsers <fix_dir> <cm_spec_json> [only]");
            std::process::exit(2);
        }
        if let Err(e) = bench_parsers::run_parser_benches(fix_dir, cm_spec, only) {
            eprintln!("bench-parsers error: {e}");
            std::process::exit(2);
        }
        return;
    }
    if matches!(flag, Some("--bench" | "--bench-single" | "--bench-par8")) {
        let mode = match flag {
            Some("--bench-single") => "single",
            Some("--bench-par8") => "par8",
            _ => "all",
        };
        let p64 = args.get(2).map(|s| s.as_str()).unwrap_or("");
        let j8 = args.get(3).map(|s| s.as_str()).unwrap_or("");
        if p64.is_empty() || j8.is_empty() {
            eprintln!("usage: compress-rs --bench|--bench-single|--bench-par8 <payload-64k.bin> <payload-8k.json>");
            std::process::exit(2);
        }
        if let Err(e) = bench::run_all_benches(p64, j8, mode) {
            eprintln!("bench error: {e}");
            std::process::exit(2);
        }
        return;
    }
    let stdin = io::stdin();
    let stdout = io::stdout();
    let mut out = io::BufWriter::new(stdout.lock());
    for line_res in stdin.lock().lines() {
        let line = match line_res {
            Ok(l) => l,
            Err(_) => break,
        };
        let trimmed = line.trim();
        if trimmed.is_empty() {
            continue;
        }
        let resp = handle_line(trimmed);
        if serde_json::to_writer(&mut out, &resp).is_err()
            || out.write_all(b"\n").is_err()
            || out.flush().is_err()
        {
            break;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn all_five_c_reference_codecs_roundtrip_and_detect_corruption() {
        let payload = b"blood-interop differential compression oracle payload ".repeat(64);
        for codec in ["zstd", "lz4-frame", "lz4-block", "xz", "gzip"] {
            let compressed = do_compress(codec, 3, &payload).expect(codec);
            let round = do_decompress(codec, &compressed, payload.len() + 64).expect(codec);
            assert_eq!(round, payload, "roundtrip mismatch for {codec}");

            if codec != "lz4-block" {
                let mut corrupted = compressed.clone();
                let last = corrupted.len() - 1;
                corrupted[last] ^= 0xff;
                assert!(
                    do_decompress(codec, &corrupted, payload.len() + 64).is_err(),
                    "expected checksum corruption rejection for {codec}"
                );
            }
        }
    }

    #[test]
    fn bounded_decompression_rejects_oversize_payload() {
        let big = vec![b'A'; 4096];
        for codec in ["zstd", "lz4-frame", "xz", "gzip"] {
            let compressed = do_compress(codec, 1, &big).expect(codec);
            assert!(
                do_decompress(codec, &compressed, 128).is_err(),
                "expected max_out rejection for {codec}"
            );
        }
    }
}
