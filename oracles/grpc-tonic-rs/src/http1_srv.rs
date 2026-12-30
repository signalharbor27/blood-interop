use bytes::Bytes;
use http::{Request, Response, StatusCode};
use http_body_util::{BodyExt as _, Full};
use hyper::body::Incoming;
use hyper::server::conn::http1;
use hyper::service::service_fn;
use hyper_util::rt::TokioIo;
use std::convert::Infallible;
use tokio::net::TcpListener;

fn bench_body_256() -> Bytes {
    let mut v = Vec::with_capacity(256);
    for i in 0..256usize {
        v.push(((i * 37 + 11) & 0xff) as u8);
    }
    Bytes::from(v)
}

fn fnv1a64(bytes: &[u8]) -> u64 {
    let mut h: u64 = 0xcbf2_9ce4_8422_2325;
    for &b in bytes {
        h ^= b as u64;
        h = h.wrapping_mul(0x0100_0000_01b3);
    }
    h
}

pub async fn serve_http1(listener: TcpListener) -> Result<(), Box<dyn std::error::Error>> {
    let bench_body = bench_body_256();
    loop {
        let (stream, _) = listener.accept().await?;
        let _ = stream.set_nodelay(true);
        let io = TokioIo::new(stream);
        let body_clone = bench_body.clone();
        tokio::spawn(async move {
            let svc = service_fn(move |req: Request<Incoming>| {
                let b = body_clone.clone();
                async move {
                    let path = req.uri().path().to_string();
                    let method = req.method().as_str().to_string();
                    if path == "/bench" && method == "GET" {
                        let resp = Response::builder()
                            .status(StatusCode::OK)
                            .header("content-type", "application/octet-stream")
                            .body(Full::new(b))
                            .unwrap();
                        return Ok::<_, Infallible>(resp);
                    }
                    if path == "/echo" {
                        match req.into_body().collect().await {
                            Ok(collected) => {
                                let bytes = collected.to_bytes();
                                let ck = fnv1a64(&bytes);
                                let text = format!("{method}|{path}|{}|{ck:016x}", bytes.len());
                                let resp = Response::builder()
                                    .status(StatusCode::OK)
                                    .header("content-type", "text/plain")
                                    .body(Full::new(Bytes::from(text)))
                                    .unwrap();
                                return Ok::<_, Infallible>(resp);
                            }
                            Err(_) => {
                                let resp = Response::builder()
                                    .status(StatusCode::BAD_REQUEST)
                                    .body(Full::new(Bytes::from_static(b"bad body")))
                                    .unwrap();
                                return Ok::<_, Infallible>(resp);
                            }
                        }
                    }
                    let resp = Response::builder()
                        .status(StatusCode::NOT_FOUND)
                        .body(Full::new(Bytes::from_static(b"not found")))
                        .unwrap();
                    Ok::<_, Infallible>(resp)
                }
            });
            let _ = http1::Builder::new().serve_connection(io, svc).await;
        });
    }
}
