use std::collections::HashMap;
use std::io::{self, Read, Write};
use std::net::{TcpListener, TcpStream};
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::thread;
use std::time::{Duration, Instant};

use argon2::{Algorithm, Argon2, Params, Version};
use aws_lc_rs::aead::{self, Aad, LessSafeKey, Nonce, UnboundKey};
use aws_lc_rs::digest;
use aws_lc_rs::signature::{Ed25519KeyPair, KeyPair, UnparsedPublicKey, ED25519};
use rustls::client::danger::ServerCertVerifier;
use rustls::server::{ClientHello, ResolvesServerCert};
use rustls::sign::CertifiedKey;
use rustls::time_provider::TimeProvider;
use rustls::{ClientConfig, ClientConnection, RootCertStore, ServerConfig, ServerConnection, StreamOwned};
use rustls_pki_types::pem::PemObject;
use rustls_pki_types::{CertificateDer, PrivateKeyDer, ServerName, UnixTime};
use serde::Serialize;

const MAX_FRAME_LEN: usize = 4 * 1024 * 1024;
const PKI_NOW_SECS: u64 = 1_780_272_000; // 2026-06-01T00:00:00Z
const FNV_OFFSET: u64 = 0xcbf29ce484222325;
const FNV_PRIME: u64 = 0x0100000001b3;

#[derive(Debug)]
struct FixedTimeProvider;

impl TimeProvider for FixedTimeProvider {
    fn current_time(&self) -> Option<UnixTime> {
        Some(UnixTime::since_unix_epoch(Duration::from_secs(PKI_NOW_SECS)))
    }
}

#[derive(Serialize)]
struct CaseOut {
    id: String,
    outcome: String,
    detail: String,
    oracle_ref: String,
}

#[derive(Serialize)]
struct PayloadOut {
    oracle_version: String,
    cases: Vec<CaseOut>,
}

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

fn fnv1a_update(mut h: u64, b: &[u8]) -> u64 {
    for &c in b {
        h ^= c as u64;
        h = h.wrapping_mul(FNV_PRIME);
    }
    h
}

fn fnv1a64(b: &[u8]) -> u64 {
    fnv1a_update(FNV_OFFSET, b)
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
                    return Err(format!("{workload}/{engine}: checksum drift during timed sample ({ck} != {exp})"));
                }
            } else {
                first_ck = Some(ck);
            }
            last_out = ob;
        }
        per_iter.push((t0.elapsed().as_nanos() as u64) / iters);
    }
    let last_ck = first_ck.ok_or_else(|| format!("{workload}/{engine}: no iterations recorded"))?;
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

fn write_frame<W: Write>(w: &mut W, payload: &[u8]) -> io::Result<()> {
    let hdr = (payload.len() as u32).to_be_bytes();
    w.write_all(&hdr)?;
    if !payload.is_empty() {
        w.write_all(payload)?;
    }
    w.flush()
}

fn read_frame<R: Read>(r: &mut R) -> io::Result<Vec<u8>> {
    let mut hdr = [0u8; 4];
    r.read_exact(&mut hdr)?;
    let n = u32::from_be_bytes(hdr) as usize;
    if n > MAX_FRAME_LEN {
        return Err(io::Error::new(
            io::ErrorKind::InvalidData,
            format!("frame too large: {n}"),
        ));
    }
    let mut buf = vec![0u8; n];
    if n > 0 {
        r.read_exact(&mut buf)?;
    }
    Ok(buf)
}

fn deterministic_payload(n: usize, seed: u8) -> Vec<u8> {
    (0..n)
        .map(|i| ((i * 131 + (seed as usize) * 17 + 29) & 0xff) as u8)
        .collect()
}

#[derive(Debug)]
struct SniResolver {
    by_name: HashMap<String, Arc<CertifiedKey>>,
    wildcard: Arc<CertifiedKey>,
    fallback: Arc<CertifiedKey>,
}

impl ResolvesServerCert for SniResolver {
    fn resolve(&self, ch: ClientHello<'_>) -> Option<Arc<CertifiedKey>> {
        if let Some(sni) = ch.server_name() {
            let lower = sni.to_ascii_lowercase();
            if let Some(ck) = self.by_name.get(&lower) {
                return Some(Arc::clone(ck));
            }
            if lower.ends_with(".wild.test") {
                return Some(Arc::clone(&self.wildcard));
            }
        }
        Some(Arc::clone(&self.fallback))
    }
}

fn load_certified_key(dir: &Path, stem: &str) -> Result<Arc<CertifiedKey>, String> {
    let cert_path = dir.join(format!("{stem}-cert.pem"));
    let key_path = dir.join(format!("{stem}-key.pem"));
    let certs: Vec<CertificateDer<'static>> = CertificateDer::pem_file_iter(&cert_path)
        .map_err(|e| format!("open {}: {e}", cert_path.display()))?
        .collect::<Result<Vec<_>, _>>()
        .map_err(|e| format!("parse {}: {e}", cert_path.display()))?;
    let key = PrivateKeyDer::from_pem_file(&key_path)
        .map_err(|e| format!("parse {}: {e}", key_path.display()))?;
    let provider = rustls::crypto::aws_lc_rs::default_provider();
    let signing_key = provider
        .key_provider
        .load_private_key(key)
        .map_err(|e| format!("load key {stem}: {e}"))?;
    Ok(Arc::new(CertifiedKey::new(certs, signing_key)))
}

fn build_server_config(fixtures_dir: &Path) -> Result<Arc<ServerConfig>, String> {
    let ed = load_certified_key(fixtures_dir, "ed25519")?;
    let p256 = load_certified_key(fixtures_dir, "p256")?;
    let p384 = load_certified_key(fixtures_dir, "p384")?;
    let rsa = load_certified_key(fixtures_dir, "rsa")?;
    let exp = load_certified_key(fixtures_dir, "expired")?;
    let ws = load_certified_key(fixtures_dir, "wrongsan")?;
    let cal = load_certified_key(fixtures_dir, "caleaf")?;
    let ut = load_certified_key(fixtures_dir, "untrusted")?;

    let mut by_name = HashMap::new();
    by_name.insert("ed25519.test".to_string(), Arc::clone(&ed));
    by_name.insert("p256.test".to_string(), Arc::clone(&p256));
    by_name.insert("example.test".to_string(), Arc::clone(&p256));
    by_name.insert("p384.test".to_string(), Arc::clone(&p384));
    by_name.insert("rsa.test".to_string(), Arc::clone(&rsa));
    by_name.insert("expired.test".to_string(), Arc::clone(&exp));
    by_name.insert("wrongsan.test".to_string(), Arc::clone(&ws));
    by_name.insert("caleaf.test".to_string(), Arc::clone(&cal));
    by_name.insert("untrusted.test".to_string(), Arc::clone(&ut));

    let resolver = Arc::new(SniResolver {
        by_name,
        wildcard: Arc::clone(&p256),
        fallback: p256,
    });

    let provider = Arc::new(rustls::crypto::aws_lc_rs::default_provider());
    let mut cfg = ServerConfig::builder_with_details(provider, Arc::new(FixedTimeProvider))
        .with_protocol_versions(&[&rustls::version::TLS13])
        .map_err(|e| format!("server versions: {e}"))?
        .with_no_client_auth()
        .with_cert_resolver(resolver);
    cfg.alpn_protocols = vec![b"h2".to_vec(), b"http/1.1".to_vec()];
    Ok(Arc::new(cfg))
}

fn handle_server_conn(cfg: Arc<ServerConfig>, tcp: TcpStream) {
    let _ = tcp.set_nodelay(true);
    let _ = tcp.set_read_timeout(Some(Duration::from_secs(30)));
    let _ = tcp.set_write_timeout(Some(Duration::from_secs(30)));
    let Ok(conn) = ServerConnection::new(cfg) else {
        return;
    };
    let mut tls = StreamOwned::new(conn, tcp);
    loop {
        let msg = match read_frame(&mut tls) {
            Ok(m) => m,
            Err(_) => {
                tls.conn.send_close_notify();
                let _ = tls.flush();
                return;
            }
        };
        if write_frame(&mut tls, &msg).is_err() {
            return;
        }
    }
}

fn run_server(addr: &str, fixtures_dir: &Path, watch_stdin: bool) -> Result<(), String> {
    let cfg = build_server_config(fixtures_dir)?;
    let listener = TcpListener::bind(addr).map_err(|e| format!("bind {addr}: {e}"))?;
    let port = listener
        .local_addr()
        .map_err(|e| format!("local_addr: {e}"))?
        .port();
    if watch_stdin {
        thread::spawn(move || {
            let mut sink = io::sink();
            let _ = io::copy(&mut io::stdin().lock(), &mut sink);
            std::process::exit(0);
        });
    }
    println!("READY {port} rustls-0.23.49");
    let _ = io::stdout().flush();
    for stream in listener.incoming() {
        let Ok(tcp) = stream else { break };
        let c = Arc::clone(&cfg);
        thread::spawn(move || handle_server_conn(c, tcp));
    }
    Ok(())
}

fn build_client_config(ca_path: &Path, alpn: &[&[u8]]) -> Result<Arc<ClientConfig>, String> {
    let mut roots = RootCertStore::empty();
    let certs: Vec<CertificateDer<'static>> = CertificateDer::pem_file_iter(ca_path)
        .map_err(|e| format!("open {}: {e}", ca_path.display()))?
        .collect::<Result<Vec<_>, _>>()
        .map_err(|e| format!("parse {}: {e}", ca_path.display()))?;
    for c in certs {
        roots.add(c).map_err(|e| format!("add root: {e}"))?;
    }
    let provider = Arc::new(rustls::crypto::aws_lc_rs::default_provider());
    let verifier: Arc<dyn ServerCertVerifier> =
        rustls::client::WebPkiServerVerifier::builder_with_provider(Arc::new(roots), Arc::clone(&provider))
            .build()
            .map_err(|e| format!("build verifier: {e}"))?;
    let mut cfg = ClientConfig::builder_with_details(provider, Arc::new(FixedTimeProvider))
        .with_protocol_versions(&[&rustls::version::TLS13])
        .map_err(|e| format!("client versions: {e}"))?
        .dangerous()
        .with_custom_certificate_verifier(verifier)
        .with_no_client_auth();
    cfg.alpn_protocols = alpn.iter().map(|p| p.to_vec()).collect();
    Ok(Arc::new(cfg))
}

fn run_client_suite(target: &str, ca_path: &Path) -> Result<PayloadOut, String> {
    let oracle_ref = "Rust rustls 0.23.49 + aws-lc-rs 1.20 (RFC 8446)".to_string();
    let mut cases = Vec::new();

    let echo_case = |id: &str, sni: &str, alpn: &[&[u8]], want_alpn: &str, frames: Vec<Vec<u8>>| -> CaseOut {
        let cfg = match build_client_config(ca_path, alpn) {
            Ok(c) => c,
            Err(e) => {
                return CaseOut {
                    id: id.to_string(),
                    outcome: "oracle-bug".to_string(),
                    detail: e,
                    oracle_ref: oracle_ref.clone(),
                };
            }
        };
        let server_name = match ServerName::try_from(sni.to_string()) {
            Ok(n) => n,
            Err(e) => {
                return CaseOut {
                    id: id.to_string(),
                    outcome: "oracle-bug".to_string(),
                    detail: format!("invalid SNI {sni}: {e}"),
                    oracle_ref: oracle_ref.clone(),
                };
            }
        };
        let tcp = match TcpStream::connect(target) {
            Ok(s) => s,
            Err(e) => {
                return CaseOut {
                    id: id.to_string(),
                    outcome: "divergence".to_string(),
                    detail: format!("connect {target}: {e}"),
                    oracle_ref: oracle_ref.clone(),
                };
            }
        };
        let _ = tcp.set_nodelay(true);
        let _ = tcp.set_read_timeout(Some(Duration::from_secs(10)));
        let _ = tcp.set_write_timeout(Some(Duration::from_secs(10)));
        let conn = match ClientConnection::new(cfg, server_name) {
            Ok(c) => c,
            Err(e) => {
                return CaseOut {
                    id: id.to_string(),
                    outcome: "oracle-bug".to_string(),
                    detail: format!("ClientConnection::new: {e}"),
                    oracle_ref: oracle_ref.clone(),
                };
            }
        };
        let mut tls = StreamOwned::new(conn, tcp);
        let mut total_bytes = 0usize;
        for (idx, f) in frames.iter().enumerate() {
            if let Err(e) = write_frame(&mut tls, f) {
                return CaseOut {
                    id: id.to_string(),
                    outcome: "divergence".to_string(),
                    detail: format!("write frame {idx}: {e}"),
                    oracle_ref: oracle_ref.clone(),
                };
            }
            match read_frame(&mut tls) {
                Ok(got) => {
                    if got != *f {
                        return CaseOut {
                            id: id.to_string(),
                            outcome: "divergence".to_string(),
                            detail: format!("frame {idx} mismatch ({} vs {} bytes)", got.len(), f.len()),
                            oracle_ref: oracle_ref.clone(),
                        };
                    }
                    total_bytes += f.len();
                }
                Err(e) => {
                    return CaseOut {
                        id: id.to_string(),
                        outcome: "divergence".to_string(),
                        detail: format!("read frame {idx}: {e}"),
                        oracle_ref: oracle_ref.clone(),
                    };
                }
            }
        }
        let neg_alpn = tls
            .conn
            .alpn_protocol()
            .map(|b| String::from_utf8_lossy(b).into_owned())
            .unwrap_or_default();
        if !want_alpn.is_empty() && neg_alpn != want_alpn {
            return CaseOut {
                id: id.to_string(),
                outcome: "divergence".to_string(),
                detail: format!("ALPN={neg_alpn:?}, want {want_alpn:?}"),
                oracle_ref: oracle_ref.clone(),
            };
        }
        let suite = tls
            .conn
            .negotiated_cipher_suite()
            .map(|s| format!("{:?}", s.suite()))
            .unwrap_or_else(|| "none".to_string());
        tls.conn.send_close_notify();
        if let Err(e) = tls.flush() {
            return CaseOut {
                id: id.to_string(),
                outcome: "divergence".to_string(),
                detail: format!("close_notify flush: {e}"),
                oracle_ref: oracle_ref.clone(),
            };
        }
        let mut eof_buf = [0u8; 1];
        match tls.read(&mut eof_buf) {
            Ok(0) => CaseOut {
                id: id.to_string(),
                outcome: "pass".to_string(),
                detail: format!("TLS 1.3 suite={suite} alpn={neg_alpn:?} echoed {total_bytes} bytes + clean close_notify"),
                oracle_ref: oracle_ref.clone(),
            },
            Ok(n) => CaseOut {
                id: id.to_string(),
                outcome: "divergence".to_string(),
                detail: format!("expected clean EOF after close_notify, read {n} extra bytes"),
                oracle_ref: oracle_ref.clone(),
            },
            Err(e) => CaseOut {
                id: id.to_string(),
                outcome: "divergence".to_string(),
                detail: format!("expected clean EOF after close_notify, got {e}"),
                oracle_ref: oracle_ref.clone(),
            },
        }
    };

    cases.push(echo_case("sni-exact-alpn-h2", "example.test", &[b"h2", b"http/1.1"], "h2", vec![deterministic_payload(256, 1)]));
    cases.push(echo_case("sni-wildcard-alpn-http1", "a.wild.test", &[b"http/1.1"], "http/1.1", vec![deterministic_payload(512, 2)]));
    cases.push(echo_case("sni-ed25519-cert", "ed25519.test", &[b"h2"], "h2", vec![deterministic_payload(128, 3)]));
    cases.push(echo_case("sni-p384-cert", "p384.test", &[b"h2"], "h2", vec![deterministic_payload(128, 4)]));
    cases.push(echo_case("sni-rsa-pss-cert", "rsa.test", &[b"h2"], "h2", vec![deterministic_payload(128, 5)]));
    cases.push(echo_case("multi-record-64k-echo", "example.test", &[b"h2"], "h2", vec![deterministic_payload(65536, 10)]));
    let seq: Vec<Vec<u8>> = (0..16).map(|i| deterministic_payload(4096, 20 + i as u8)).collect();
    cases.push(echo_case("multi-frame-16x4k", "example.test", &[b"http/1.1"], "http/1.1", seq));

    // Negative: ALPN mismatch must be rejected with TLS no_application_protocol alert
    let neg_cfg = build_client_config(ca_path, &[b"no-such-alpn"])?;
    let neg_name = ServerName::try_from("example.test".to_string()).map_err(|e| e.to_string())?;
    match TcpStream::connect(target) {
        Err(e) => cases.push(CaseOut {
            id: "neg-alpn-mismatch".to_string(),
            outcome: "oracle-bug".to_string(),
            detail: format!("connect {target}: {e}"),
            oracle_ref,
        }),
        Ok(neg_tcp) => {
            let _ = neg_tcp.set_read_timeout(Some(Duration::from_secs(5)));
            let _ = neg_tcp.set_write_timeout(Some(Duration::from_secs(5)));
            let neg_conn = ClientConnection::new(neg_cfg, neg_name).map_err(|e| e.to_string())?;
            let mut neg_tls = StreamOwned::new(neg_conn, neg_tcp);
            let neg_res = write_frame(&mut neg_tls, b"hi").and_then(|_| read_frame(&mut neg_tls));
            match neg_res {
                Ok(_) => cases.push(CaseOut {
                    id: "neg-alpn-mismatch".to_string(),
                    outcome: "divergence".to_string(),
                    detail: "server accepted disjoint ALPN list ['no-such-alpn']".to_string(),
                    oracle_ref,
                }),
                Err(e) => {
                    let is_alpn_alert = e
                        .get_ref()
                        .and_then(|inner| inner.downcast_ref::<rustls::Error>())
                        .is_some_and(|re| {
                            matches!(
                                re,
                                rustls::Error::AlertReceived(rustls::AlertDescription::NoApplicationProtocol)
                            )
                        });
                    if is_alpn_alert {
                        cases.push(CaseOut {
                            id: "neg-alpn-mismatch".to_string(),
                            outcome: "pass".to_string(),
                            detail: format!("server rejected disjoint ALPN with no_application_protocol alert: {e}"),
                            oracle_ref,
                        });
                    } else {
                        cases.push(CaseOut {
                            id: "neg-alpn-mismatch".to_string(),
                            outcome: "divergence".to_string(),
                            detail: format!("expected no_application_protocol alert, got: {e}"),
                            oracle_ref,
                        });
                    }
                }
            }
        }
    }

    Ok(PayloadOut {
        oracle_version: "rustls-0.23.49".to_string(),
        cases,
    })
}

fn run_bench_crypto(bench_dir: &Path) -> Result<Vec<BenchRow>, String> {
    let mut raw = std::fs::read(bench_dir.join("payload-64k.bin"))
        .map_err(|e| format!("read payload-64k.bin: {e}"))?;
    if raw.len() > 65536 {
        raw.truncate(65536);
    }

    let mut key32 = [0u8; 32];
    let mut nonce12 = [0u8; 12];
    for (i, b) in key32.iter_mut().enumerate() {
        *b = ((i * 7 + 3) & 0xff) as u8;
    }
    for (i, b) in nonce12.iter_mut().enumerate() {
        *b = ((i * 11 + 5) & 0xff) as u8;
    }
    let aad = b"blood-interop-aes256-gcm-aad";

    let aes_key = LessSafeKey::new(
        UnboundKey::new(&aead::AES_256_GCM, &key32).map_err(|_| "aes key".to_string())?,
    );
    let mut buf = Vec::with_capacity(raw.len() + 16);
    let aes_row = run_timed(
        "aes256-gcm-64k",
        "rust-awslc-aes256gcm",
        "Rust (aws-lc-rs 1.20)",
        raw.len() as u64,
        "64KiB AES-256-GCM seal+open with reusable key & buffer",
        3,
        || {
            buf.clear();
            buf.extend_from_slice(&raw);
            let n1 = Nonce::assume_unique_for_key(nonce12);
            aes_key
                .seal_in_place_append_tag(n1, Aad::from(&aad[..]), &mut buf)
                .map_err(|_| "aes seal".to_string())?;
            let ct_len = buf.len() as u64;
            let ct_ck = fnv1a64(&buf);
            let n2 = Nonce::assume_unique_for_key(nonce12);
            let pt = aes_key
                .open_in_place(n2, Aad::from(&aad[..]), &mut buf)
                .map_err(|_| "aes open".to_string())?;
            Ok((ct_len, ct_ck ^ fnv1a64(pt)))
        },
    )?;

    let chacha_key = LessSafeKey::new(
        UnboundKey::new(&aead::CHACHA20_POLY1305, &key32).map_err(|_| "chacha key".to_string())?,
    );
    let chacha_row = run_timed(
        "chacha20-poly1305-64k",
        "rust-awslc-chacha20",
        "Rust (aws-lc-rs 1.20)",
        raw.len() as u64,
        "64KiB ChaCha20-Poly1305 seal+open with reusable key & buffer",
        3,
        || {
            buf.clear();
            buf.extend_from_slice(&raw);
            let n1 = Nonce::assume_unique_for_key(nonce12);
            chacha_key
                .seal_in_place_append_tag(n1, Aad::from(&aad[..]), &mut buf)
                .map_err(|_| "chacha seal".to_string())?;
            let ct_len = buf.len() as u64;
            let ct_ck = fnv1a64(&buf);
            let n2 = Nonce::assume_unique_for_key(nonce12);
            let pt = chacha_key
                .open_in_place(n2, Aad::from(&aad[..]), &mut buf)
                .map_err(|_| "chacha open".to_string())?;
            Ok((ct_len, ct_ck ^ fnv1a64(pt)))
        },
    )?;

    let sha_row = run_timed(
        "sha256-64k",
        "rust-awslc-sha256",
        "Rust (aws-lc-rs 1.20)",
        raw.len() as u64,
        "64KiB SHA-256 digest",
        3,
        || {
            let d = digest::digest(&digest::SHA256, &raw);
            Ok((32, fnv1a64(d.as_ref())))
        },
    )?;

    let ed_kp = Ed25519KeyPair::from_seed_unchecked(&key32).map_err(|_| "ed25519 seed".to_string())?;
    let ed_pub = UnparsedPublicKey::new(&ED25519, ed_kp.public_key().as_ref());
    let msg = &raw[..1024];
    let ed_row = run_timed(
        "ed25519-sign-verify",
        "rust-awslc-ed25519",
        "Rust (aws-lc-rs 1.20)",
        msg.len() as u64,
        "1KiB Ed25519 RFC 8032 sign+verify",
        3,
        || {
            let sig = ed_kp.sign(msg);
            ed_pub
                .verify(msg, sig.as_ref())
                .map_err(|_| "ed25519 verify".to_string())?;
            Ok((sig.as_ref().len() as u64, fnv1a64(sig.as_ref())))
        },
    )?;

    let argon_params = Params::new(4096, 1, 1, Some(32)).map_err(|e| format!("argon2 params: {e}"))?;
    let argon = Argon2::new(Algorithm::Argon2id, Version::V0x13, argon_params);
    let pw = b"blood-interop-argon2id-password";
    let salt = b"blood-interop-salt-16b";
    let mut out32 = [0u8; 32];
    let argon_row = run_timed(
        "argon2id-4m",
        "rust-argon2-0.5",
        "Rust (argon2 crate)",
        pw.len() as u64,
        "Argon2id v0x13 m=4096KiB t=1 p=1 -> 32B",
        2,
        || {
            argon
                .hash_password_into(pw, salt, &mut out32)
                .map_err(|e| format!("argon2: {e}"))?;
            Ok((32, fnv1a64(&out32)))
        },
    )?;

    Ok(vec![aes_row, chacha_row, sha_row, ed_row, argon_row])
}

fn run_bench_tls(
    target: &str,
    ca_path: &Path,
    workload: &str,
    engine: &str,
    lang: &str,
) -> Result<Vec<BenchRow>, String> {
    let cfg = build_client_config(ca_path, &[b"h2"])?;
    let server_name = ServerName::try_from("example.test".to_string()).map_err(|e| e.to_string())?;
    let tcp = TcpStream::connect(target).map_err(|e| format!("connect {target}: {e}"))?;
    let _ = tcp.set_nodelay(true);
    let _ = tcp.set_read_timeout(Some(Duration::from_secs(10)));
    let _ = tcp.set_write_timeout(Some(Duration::from_secs(10)));
    let conn = ClientConnection::new(cfg, server_name).map_err(|e| e.to_string())?;
    let mut tls = StreamOwned::new(conn, tcp);

    const FRAMES: usize = 100;
    const FRAME_BYTES: usize = 16384;
    let msg = deterministic_payload(FRAME_BYTES, 42);
    let row = run_timed(
        workload,
        engine,
        lang,
        (FRAMES * FRAME_BYTES) as u64,
        "100 x 16KiB framed echo over warm loopback TLS 1.3",
        2,
        || {
            let mut h = FNV_OFFSET;
            for _ in 0..FRAMES {
                write_frame(&mut tls, &msg).map_err(|e| format!("write: {e}"))?;
                let got = read_frame(&mut tls).map_err(|e| format!("read: {e}"))?;
                if got.len() != FRAME_BYTES {
                    return Err(format!("short echo {}", got.len()));
                }
                h ^= fnv1a64(&got);
                h = h.wrapping_mul(FNV_PRIME);
            }
            Ok(((FRAMES * FRAME_BYTES) as u64, h))
        },
    )?;
    tls.conn.send_close_notify();
    let _ = tls.flush();
    Ok(vec![row])
}

fn main() {
    let args: Vec<String> = std::env::args().collect();
    let mut server = false;
    let mut client = false;
    let mut bench_crypto = false;
    let mut bench_tls = false;
    let mut watch_stdin = false;
    let mut addr = "127.0.0.1:0".to_string();
    let mut fixtures = PathBuf::new();
    let mut target = String::new();
    let mut ca = PathBuf::new();
    let mut bench_dir = PathBuf::from("target/bench-fixtures");
    let mut workload = "tls13-echo-100x16k".to_string();
    let mut engine = "rust-rustls-0.23".to_string();
    let mut lang = "Rust (rustls 0.23)".to_string();

    let mut i = 1;
    while i < args.len() {
        match args[i].as_str() {
            "-h" | "--help" => {
                println!("tls-rustls-rs: --server | --client | --bench-crypto | --bench-tls");
                return;
            }
            "--server" => server = true,
            "--client" => client = true,
            "--bench-crypto" => bench_crypto = true,
            "--bench-tls" => bench_tls = true,
            "--watch-stdin" => watch_stdin = true,
            "--addr" => { i += 1; addr = args.get(i).cloned().unwrap_or_default(); }
            "--fixtures" => { i += 1; fixtures = PathBuf::from(args.get(i).cloned().unwrap_or_default()); }
            "--target" => { i += 1; target = args.get(i).cloned().unwrap_or_default(); }
            "--ca" => { i += 1; ca = PathBuf::from(args.get(i).cloned().unwrap_or_default()); }
            "--bench-dir" => { i += 1; bench_dir = PathBuf::from(args.get(i).cloned().unwrap_or_default()); }
            "--workload" => { i += 1; workload = args.get(i).cloned().unwrap_or_default(); }
            "--engine" => { i += 1; engine = args.get(i).cloned().unwrap_or_default(); }
            "--lang" => { i += 1; lang = args.get(i).cloned().unwrap_or_default(); }
            other => {
                eprintln!("error: unknown flag '{other}'");
                std::process::exit(2);
            }
        }
        i += 1;
    }

    let res = if server {
        run_server(&addr, &fixtures, watch_stdin)
    } else if client {
        run_client_suite(&target, &ca).and_then(|p| {
            serde_json::to_writer(io::stdout(), &p).map_err(|e| e.to_string())?;
            println!();
            Ok(())
        })
    } else if bench_crypto {
        run_bench_crypto(&bench_dir).and_then(|rows| {
            serde_json::to_writer_pretty(io::stdout(), &rows).map_err(|e| e.to_string())?;
            println!();
            Ok(())
        })
    } else if bench_tls {
        run_bench_tls(&target, &ca, &workload, &engine, &lang).and_then(|rows| {
            serde_json::to_writer_pretty(io::stdout(), &rows).map_err(|e| e.to_string())?;
            println!();
            Ok(())
        })
    } else {
        Err("specify one of --server, --client, --bench-crypto, --bench-tls".to_string())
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
    fn crypto_rfc_vectors_match_independent_expected_values() {
        // FIPS 180-4 SHA-256("abc")
        let d = digest::digest(&digest::SHA256, b"abc");
        let hex: String = d.as_ref().iter().map(|b| format!("{b:02x}")).collect();
        assert_eq!(hex, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");

        // RFC 8032 Ed25519 Test Vector 1 (empty message)
        let seed: [u8; 32] = [
            0x9d, 0x61, 0xb1, 0x9d, 0xef, 0xfd, 0x5a, 0x60, 0xba, 0x84, 0x4a, 0xf4, 0x92, 0xec, 0x2c, 0xc4,
            0x44, 0x49, 0xc5, 0x69, 0x7b, 0x32, 0x69, 0x19, 0x70, 0x3b, 0xac, 0x03, 0x1c, 0xae, 0x7f, 0x60,
        ];
        let kp = Ed25519KeyPair::from_seed_unchecked(&seed).unwrap();
        let sig = kp.sign(b"");
        let sig_hex: String = sig.as_ref().iter().map(|b| format!("{b:02x}")).collect();
        assert!(sig_hex.starts_with("e5564300c360ac729086e2cc806e828a"));

        // PHC reference Argon2id v0x13 KAT (password="password", salt="somesalt", m=256KiB, t=2, p=1)
        let params = Params::new(256, 2, 1, Some(32)).unwrap();
        let argon = Argon2::new(Algorithm::Argon2id, Version::V0x13, params);
        let mut out = [0u8; 32];
        argon.hash_password_into(b"password", b"somesalt", &mut out).unwrap();
        let a2_hex: String = out.iter().map(|b| format!("{b:02x}")).collect();
        assert_eq!(a2_hex, "9dfeb910e80bad0311fee20f9c0e2b12c17987b4cac90c2ef54d5b3021c68bfe");
    }

    #[test]
    fn run_timed_rejects_checksum_drift() {
        let mut calls = 0u64;
        let res = run_timed("drift-test", "test", "Rust", 8, "drift", 2, || {
            calls += 1;
            let ck = if calls == 2 { 0xdead } else { 0xbeef };
            Ok((8, ck))
        });
        assert!(res.is_err(), "expected checksum drift to fail run_timed");
    }

    #[test]
    fn frame_codec_rejects_oversize_and_roundtrips() {
        let mut wire = Vec::new();
        write_frame(&mut wire, b"hello tls13").unwrap();
        let got = read_frame(&mut &wire[..]).unwrap();
        assert_eq!(got, b"hello tls13");

        let bad_hdr = ((MAX_FRAME_LEN as u32) + 1).to_be_bytes();
        assert!(read_frame(&mut &bad_hdr[..]).is_err());
    }
}
