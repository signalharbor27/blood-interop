use crate::bench::{fnv1a64_update, json_f64_checksum, run_timed, BenchRow, FNV1A_OFFSET};
use serde::Deserialize;
use sonic_rs::{JsonContainerTrait, JsonValueTrait};
use std::fs;
use yaml_rust2::{Yaml, YamlLoader};

#[derive(Deserialize)]
struct SpecExample {
    markdown: String,
}

fn sonic_value_checksum(v: &sonic_rs::Value) -> u64 {
    if v.is_null() {
        1
    } else if let Some(b) = v.as_bool() {
        if b { 3 } else { 2 }
    } else if let Some(f) = v.as_f64() {
        json_f64_checksum(f)
    } else if let Some(s) = v.as_str() {
        (s.len() as u64).wrapping_mul(31).wrapping_add(13)
    } else if let Some(arr) = v.as_array() {
        let mut acc: u64 = (arr.len() as u64).wrapping_mul(17);
        for x in arr.iter() {
            acc = acc.wrapping_add(sonic_value_checksum(x));
        }
        acc
    } else if let Some(obj) = v.as_object() {
        let mut acc: u64 = (obj.len() as u64).wrapping_mul(23);
        for (k, val) in obj.iter() {
            acc = acc.wrapping_add((k.len() as u64).wrapping_mul(37));
            acc = acc.wrapping_add(sonic_value_checksum(val));
        }
        acc
    } else {
        11
    }
}

fn toml_value_checksum(v: &toml::Value) -> u64 {
    match v {
        toml::Value::Boolean(b) => if *b { 3 } else { 2 },
        toml::Value::Integer(n) => (*n as u64).wrapping_add(7),
        toml::Value::Float(_) => 11,
        toml::Value::String(s) => (s.len() as u64).wrapping_mul(31).wrapping_add(13),
        toml::Value::Datetime(_) => 19,
        toml::Value::Array(items) => {
            let mut acc: u64 = (items.len() as u64).wrapping_mul(17);
            for el in items {
                acc = acc.wrapping_add(toml_value_checksum(el));
            }
            acc
        }
        toml::Value::Table(map) => {
            let mut acc: u64 = (map.len() as u64).wrapping_mul(23);
            for (k, val) in map {
                acc = acc.wrapping_add((k.len() as u64).wrapping_mul(37));
                acc = acc.wrapping_add(toml_value_checksum(val));
            }
            acc
        }
    }
}

fn yaml_scalar_len_checksum(len: u64) -> u64 {
    len.wrapping_mul(31).wrapping_add(13)
}

fn i64_decimal_len(v: i64) -> u64 {
    let mut mag: u64 = v.unsigned_abs();
    let mut digits: u64 = if v < 0 { 2 } else { 1 };
    while mag >= 10 {
        mag /= 10;
        digits += 1;
    }
    digits
}

fn yaml_node_checksum(v: &Yaml) -> u64 {
    match v {
        Yaml::Real(s) | Yaml::String(s) => yaml_scalar_len_checksum(s.len() as u64),
        Yaml::Integer(i) => yaml_scalar_len_checksum(i64_decimal_len(*i)),
        Yaml::Boolean(b) => yaml_scalar_len_checksum(if *b { 4 } else { 5 }),
        Yaml::Null => yaml_scalar_len_checksum(4),
        Yaml::Array(arr) => {
            let mut acc: u64 = 17;
            for el in arr {
                acc = acc.wrapping_add(yaml_node_checksum(el));
            }
            acc
        }
        Yaml::Hash(map) => {
            let mut acc: u64 = 23;
            for (k, val) in map {
                acc = acc.wrapping_add(yaml_node_checksum(k));
                acc = acc.wrapping_add(yaml_node_checksum(val));
            }
            acc
        }
        Yaml::Alias(_) | Yaml::BadValue => 0,
    }
}

fn url_component_checksum(u: &url::Url) -> u64 {
    let host_len = u.host_str().map_or(0, str::len) as u64;
    let port_len: u64 = match u.port() {
        Some(p) => {
            if p >= 10000 { 5 } else if p >= 1000 { 4 } else if p >= 100 { 3 } else if p >= 10 { 2 } else { 1 }
        }
        None => 0,
    };
    let query_len = u.query().map_or(0, str::len) as u64;
    let frag_len = u.fragment().map_or(0, str::len) as u64;
    (u.scheme().len() as u64)
        .wrapping_mul(3)
        .wrapping_add(host_len.wrapping_mul(5))
        .wrapping_add(port_len.wrapping_mul(7))
        .wrapping_add((u.path().len() as u64).wrapping_mul(11))
        .wrapping_add(query_len.wrapping_mul(13))
        .wrapping_add(frag_len.wrapping_mul(17))
}

pub fn run_parser_benches(fix_dir: &str, cm_spec_json: &str, only: &str) -> Result<(), String> {
    let want = |k: &str| -> bool {
        only.is_empty() || only.split(',').any(|tok| tok == k)
    };
    let mut rows: Vec<BenchRow> = Vec::new();

    if want("json") {
        let json_path = format!("{fix_dir}/payload-8k.json");
        let json_bytes = fs::read(&json_path).map_err(|e| format!("read {json_path}: {e}"))?;
        rows.push(run_timed(
            "json-8k-parse",
            "rust-sonic-rs-0.5",
            "Rust (sonic-rs SIMD)",
            json_bytes.len() as u64,
            "SIMD DOM Value parse + structural checksum (eager float)",
            || {
                let v: sonic_rs::Value = sonic_rs::from_slice(&json_bytes).expect("sonic dom");
                (json_bytes.len() as u64, sonic_value_checksum(&v))
            },
        ));
        rows.push(run_timed(
            "json-8k-typed",
            "rust-sonic-rs-0.5-derive",
            "Rust (sonic-rs SIMD)",
            json_bytes.len() as u64,
            "SIMD #[derive(Deserialize)] typed struct decode + field checksum",
            || {
                let cfg: crate::bench::BenchConfig =
                    sonic_rs::from_slice(&json_bytes).expect("sonic typed");
                (json_bytes.len() as u64, crate::bench::typed_json_checksum(&cfg))
            },
        ));
    }

    if want("toml") {
        let toml_path = format!("{fix_dir}/payload-3k.toml");
        let toml_str = fs::read_to_string(&toml_path).map_err(|e| format!("read {toml_path}: {e}"))?;
        let toml_len = toml_str.len() as u64;
        rows.push(run_timed(
            "toml-3k-parse",
            "rust-toml-1.2",
            "Rust (toml crate)",
            toml_len,
            "full TOML 1.1 DOM decode + structural checksum",
            || {
                let v: toml::Value = toml::from_str(&toml_str).expect("toml parse");
                (toml_len, toml_value_checksum(&v))
            },
        ));
    }

    if want("yaml") {
        let yaml_path = format!("{fix_dir}/payload-4k.yaml");
        let yaml_str = fs::read_to_string(&yaml_path).map_err(|e| format!("read {yaml_path}: {e}"))?;
        let yaml_len = yaml_str.len() as u64;
        rows.push(run_timed(
            "yaml-4k-parse",
            "rust-yaml-rust2-0.13",
            "Rust (yaml-rust2)",
            yaml_len,
            "fresh YAML 1.2 DOM load + structural node checksum",
            || {
                let docs = YamlLoader::load_from_str(&yaml_str).expect("yaml parse");
                let mut acc: u64 = 0;
                for d in &docs {
                    acc = acc.wrapping_add(yaml_node_checksum(d));
                }
                (yaml_len, acc)
            },
        ));
    }

    if want("url") {
        let url_path = format!("{fix_dir}/urls-256.txt");
        let raw_lines = fs::read_to_string(&url_path).map_err(|e| format!("read {url_path}: {e}"))?;
        let urls: Vec<&str> = raw_lines
            .lines()
            .map(str::trim)
            .filter(|s| !s.is_empty())
            .collect();
        let total_in: u64 = urls.iter().map(|s| s.len() as u64).sum();
        rows.push(run_timed(
            "url-256-corpus",
            "rust-url-2.5",
            "Rust (Servo url)",
            total_in,
            "256 realistic URLs via url::Url::parse + 6-component checksum",
            || {
                let mut acc: u64 = 0;
                for s in &urls {
                    let u = url::Url::parse(s).expect("url parse");
                    acc = acc.wrapping_add(url_component_checksum(&u));
                }
                (urls.len() as u64, acc)
            },
        ));
    }

    if want("md") {
        let raw_spec = fs::read_to_string(cm_spec_json)
            .map_err(|e| format!("read {cm_spec_json}: {e}"))?;
        let examples: Vec<SpecExample> =
            serde_json::from_str(&raw_spec).map_err(|e| format!("decode spec.json: {e}"))?;
        let total_in: u64 = examples.iter().map(|e| e.markdown.len() as u64).sum();
        let mut opts = comrak::Options::default();
        opts.render.r#unsafe = true;
        opts.render.escape = false;
        let mut buf = String::with_capacity(4096);
        rows.push(run_timed(
            "commonmark-652-corpus",
            "rust-comrak-1.5",
            "Rust (comrak / cmark)",
            total_in,
            "all 652 official CommonMark 0.31.2 examples, reused String buffer",
            || {
                let mut out_n: u64 = 0;
                let mut h: u64 = FNV1A_OFFSET;
                for ex in &examples {
                    buf.clear();
                    let arena = comrak::Arena::new();
                    let root = comrak::parse_document(&arena, &ex.markdown, &opts);
                    comrak::format_html(root, &opts, &mut buf).expect("comrak html");
                    out_n += buf.len() as u64;
                    h = fnv1a64_update(h, buf.as_bytes());
                }
                (out_n, h)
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
    fn sonic_value_checksum_matches_independent_vectors() {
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
            let v: sonic_rs::Value = sonic_rs::from_str(raw).unwrap();
            assert_eq!(sonic_value_checksum(&v), expected, "input={raw}");
        }
    }

    #[test]
    fn i64_decimal_len_matches_formatted_length() {
        for v in [0i64, 1, 9, 10, 99, 100, -1, -9, -10, i64::MAX, i64::MIN] {
            assert_eq!(i64_decimal_len(v), v.to_string().len() as u64, "v={v}");
        }
    }
}
