mod http1_srv;
mod inspect;
mod proto;

use base64::Engine as _;
use bytes::Bytes;
use flate2::read::{GzDecoder, ZlibDecoder};
use http::header::{HeaderName, HeaderValue};
use http::{HeaderMap, Request as HttpRequest, Response as HttpResponse};
use http_body_util::{BodyExt as _, Full};
use inspect::{H2InspectIncoming, TrailingMetaBody};
use prost::Message as _;
use proto::{
    EchoRequest, EchoResponse, ErrorRequest, ProtoAny, RpcStatusProto, SleepRequest, StreamRequest,
    StreamSummary,
};
use std::convert::Infallible;
use std::future::Future;
use std::io::{self, Read as _};
use std::net::SocketAddr;
use std::pin::Pin;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;
use std::task::{Context, Poll};
use std::time::Duration;
use tokio::net::TcpListener;
use tokio::sync::mpsc;
use tokio_stream::wrappers::ReceiverStream;
use tonic::body::Body as TonicBody;
use tonic::codec::CompressionEncoding;
use tonic::metadata::MetadataValue;
use tonic::server::{
    ClientStreamingService, Grpc, NamedService, ServerStreamingService, StreamingService,
    UnaryService,
};
use tonic::{Code, Request, Response, Status, Streaming};
use tonic_prost::ProstCodec;
use tower::Service;

const ORACLE_VERSION: &str = "tonic-0.14.11";
const MAX_STREAM_COUNT: u32 = 128;
const MAX_STREAM_PAYLOAD_BYTES: u32 = 1 << 20;

fn parse_grpc_timeout(val: &str) -> Option<Duration> {
    if val.len() < 2 {
        return None;
    }
    let unit = val.as_bytes()[val.len() - 1];
    let n: u64 = val[..val.len() - 1].parse().ok()?;
    match unit {
        b'H' => Some(Duration::from_secs(n.saturating_mul(3600))),
        b'M' => Some(Duration::from_secs(n.saturating_mul(60))),
        b'S' => Some(Duration::from_secs(n)),
        b'm' => Some(Duration::from_millis(n)),
        b'u' => Some(Duration::from_micros(n)),
        b'n' => Some(Duration::from_nanos(n)),
        _ => None,
    }
}

fn parse_encoding(raw: &str) -> Option<CompressionEncoding> {
    match raw {
        "gzip" => Some(CompressionEncoding::Gzip),
        "deflate" => Some(CompressionEncoding::Deflate),
        "zstd" => Some(CompressionEncoding::Zstd),
        _ => None,
    }
}

fn fnv1a_update(mut h: u64, data: &[u8]) -> u64 {
    const PRIME: u64 = 1099511628211;
    for &b in data {
        h ^= b as u64;
        h = h.wrapping_mul(PRIME);
    }
    h
}

fn extract_meta(headers: &HeaderMap) -> (String, Vec<u8>, String, Option<Duration>) {
    let ascii = headers
        .get_all("x-interop-ascii")
        .iter()
        .filter_map(|v| v.to_str().ok())
        .collect::<Vec<_>>()
        .join(",");
    let mut bin = Vec::new();
    for v in headers.get_all("x-interop-bin").iter() {
        if let Ok(s) = v.to_str() {
            if let Ok(decoded) = base64::engine::general_purpose::STANDARD
                .decode(s)
                .or_else(|_| base64::engine::general_purpose::STANDARD_NO_PAD.decode(s))
            {
                bin.extend_from_slice(&decoded);
            }
        }
    }
    let enc = headers
        .get("grpc-encoding")
        .and_then(|v| v.to_str().ok())
        .filter(|s| !s.is_empty())
        .unwrap_or("identity")
        .to_string();
    let timeout = headers
        .get("grpc-timeout")
        .and_then(|v| v.to_str().ok())
        .and_then(parse_grpc_timeout);
    (ascii, bin, enc, timeout)
}

/// Peeks `EchoRequest.response_encoding` from a raw gRPC unary frame so `tonic::server::Grpc`
/// can select response compression independently of the incoming request `grpc-encoding` header.
fn peek_echo_response_encoding(raw_body: &[u8], req_enc: &str) -> Option<String> {
    if raw_body.len() < 5 {
        return None;
    }
    let compressed = raw_body[0] != 0;
    let msg_len = u32::from_be_bytes([raw_body[1], raw_body[2], raw_body[3], raw_body[4]]) as usize;
    if raw_body.len() < 5 + msg_len {
        return None;
    }
    let payload = &raw_body[5..5 + msg_len];
    let decoded_buf: Vec<u8> = if !compressed {
        payload.to_vec()
    } else {
        match req_enc {
            "gzip" => {
                let mut dec = GzDecoder::new(payload);
                let mut out = Vec::new();
                dec.read_to_end(&mut out).ok()?;
                out
            }
            "deflate" => {
                let mut dec = ZlibDecoder::new(payload);
                let mut out = Vec::new();
                dec.read_to_end(&mut out).ok()?;
                out
            }
            "zstd" => zstd::stream::decode_all(payload).ok()?,
            _ => return None,
        }
    };
    let req = EchoRequest::decode(decoded_buf.as_slice()).ok()?;
    Some(req.response_encoding)
}

#[derive(Clone)]
struct InteropSvc {
    cancel_resets: Arc<AtomicU64>,
    last_resp_wire_flag: Arc<AtomicU64>,
    last_resp_wire_bytes: Arc<AtomicU64>,
}

impl NamedService for InteropSvc {
    const NAME: &'static str = "interop.v1.InteropService";
}

struct UnaryHandler {
    cancel_resets: Arc<AtomicU64>,
    last_resp_wire_flag: Arc<AtomicU64>,
    last_resp_wire_bytes: Arc<AtomicU64>,
    wire_bytes: u32,
    ascii: String,
    bin: Vec<u8>,
    enc: String,
    timeout: Option<Duration>,
}

impl UnaryService<EchoRequest> for UnaryHandler {
    type Response = EchoResponse;
    type Future = Pin<Box<dyn Future<Output = Result<Response<Self::Response>, Status>> + Send>>;

    fn call(&mut self, request: Request<EchoRequest>) -> Self::Future {
        let req = request.into_inner();
        let cancel_resets = Arc::clone(&self.cancel_resets);
        let prev_flag = self.last_resp_wire_flag.load(Ordering::Relaxed);
        let prev_bytes = self.last_resp_wire_bytes.load(Ordering::Relaxed);
        let payload_wire = self.wire_bytes;
        let ascii = self.ascii.clone();
        let bin = self.bin.clone();
        let enc = self.enc.clone();
        let timeout = self.timeout;
        Box::pin(async move {
            let raw_bytes = req.encoded_len() as u32;
            let (has_deadline, deadline_remaining_ms) = match timeout {
                Some(d) => (true, d.as_millis() as i64),
                None => (false, 0),
            };
            let mut resp = Response::new(EchoResponse {
                payload: req.payload,
                seq: req.seq,
                has_deadline,
                deadline_remaining_ms,
                observed_request_encoding: enc,
                observed_ascii_meta: ascii.clone(),
                observed_bin_meta: bin.clone(),
                observed_request_wire_bytes: payload_wire,
                observed_request_raw_bytes: raw_bytes,
                observed_peer_cancels: cancel_resets.load(Ordering::Relaxed),
            });
            resp.metadata_mut()
                .insert("x-echo-init", MetadataValue::from_static("ok"));
            if let Ok(v) = MetadataValue::try_from(prev_flag.to_string().as_str()) {
                resp.metadata_mut().insert("x-prev-resp-wire-flag", v);
            }
            if let Ok(v) = MetadataValue::try_from(prev_bytes.to_string().as_str()) {
                resp.metadata_mut().insert("x-prev-resp-wire-bytes", v);
            }
            if !ascii.is_empty() {
                if let Ok(v) = MetadataValue::try_from(ascii.as_str()) {
                    resp.metadata_mut().insert("x-interop-ascii", v);
                }
            }
            if !bin.is_empty() {
                resp.metadata_mut()
                    .insert_bin("x-interop-bin", MetadataValue::from_bytes(&bin));
            }
            Ok(resp)
        })
    }
}

struct ServerStreamHandler {
    ascii: String,
    bin: Vec<u8>,
}

impl ServerStreamingService<StreamRequest> for ServerStreamHandler {
    type Response = EchoResponse;
    type ResponseStream = ReceiverStream<Result<EchoResponse, Status>>;
    type Future =
        Pin<Box<dyn Future<Output = Result<Response<Self::ResponseStream>, Status>> + Send>>;

    fn call(&mut self, request: Request<StreamRequest>) -> Self::Future {
        let req = request.into_inner();
        let ascii = self.ascii.clone();
        let bin = self.bin.clone();
        Box::pin(async move {
            if req.count > MAX_STREAM_COUNT || req.payload_size > MAX_STREAM_PAYLOAD_BYTES {
                return Err(Status::invalid_argument(format!(
                    "stream request exceeds limits (count={} max={} payload_size={} max={})",
                    req.count, MAX_STREAM_COUNT, req.payload_size, MAX_STREAM_PAYLOAD_BYTES
                )));
            }
            let (tx, rx) = mpsc::channel(16);
            tokio::spawn(async move {
                for i in 1..=req.count {
                    let mut payload = vec![0u8; req.payload_size as usize];
                    for (j, b) in payload.iter_mut().enumerate() {
                        *b = ((j as u32 + i) & 0xff) as u8;
                    }
                    let msg = EchoResponse {
                        payload,
                        seq: i,
                        observed_ascii_meta: ascii.clone(),
                        observed_bin_meta: bin.clone(),
                        ..Default::default()
                    };
                    if tx.send(Ok(msg)).await.is_err() {
                        return;
                    }
                    if req.fail_after > 0 && i == req.fail_after {
                        let code = Code::from_i32(req.fail_code as i32);
                        let _ = tx.send(Err(Status::new(code, req.fail_message))).await;
                        return;
                    }
                }
            });
            let mut resp = Response::new(ReceiverStream::new(rx));
            resp.metadata_mut()
                .insert("x-stream-init", MetadataValue::from_static("started"));
            Ok(resp)
        })
    }
}

struct ClientStreamHandler;

impl ClientStreamingService<EchoRequest> for ClientStreamHandler {
    type Response = StreamSummary;
    type Future = Pin<Box<dyn Future<Output = Result<Response<Self::Response>, Status>> + Send>>;

    fn call(&mut self, request: Request<Streaming<EchoRequest>>) -> Self::Future {
        let mut stream = request.into_inner();
        Box::pin(async move {
            const FNV_OFFSET: u64 = 14695981039346656037;
            let mut count: u32 = 0;
            let mut total: u64 = 0;
            let mut checksum: u64 = FNV_OFFSET;
            while let Some(req) = stream.message().await? {
                count += 1;
                total += req.payload.len() as u64;
                checksum = fnv1a_update(checksum, &req.payload);
            }
            Ok(Response::new(StreamSummary {
                message_count: count,
                total_bytes: total,
                checksum,
            }))
        })
    }
}

struct BidiHandler;

impl StreamingService<EchoRequest> for BidiHandler {
    type Response = EchoResponse;
    type ResponseStream = ReceiverStream<Result<EchoResponse, Status>>;
    type Future =
        Pin<Box<dyn Future<Output = Result<Response<Self::ResponseStream>, Status>> + Send>>;

    fn call(&mut self, request: Request<Streaming<EchoRequest>>) -> Self::Future {
        let mut inbound = request.into_inner();
        Box::pin(async move {
            let (tx, rx) = mpsc::channel(16);
            tokio::spawn(async move {
                while let Ok(Some(req)) = inbound.message().await {
                    let out: Vec<u8> = req.payload.iter().map(|b| b ^ 0x5A).collect();
                    let resp = EchoResponse {
                        payload: out,
                        seq: req.seq,
                        ..Default::default()
                    };
                    if tx.send(Ok(resp)).await.is_err() {
                        break;
                    }
                }
            });
            Ok(Response::new(ReceiverStream::new(rx)))
        })
    }
}

struct ErrorStatusHandler;

impl UnaryService<ErrorRequest> for ErrorStatusHandler {
    type Response = EchoResponse;
    type Future = Pin<Box<dyn Future<Output = Result<Response<Self::Response>, Status>> + Send>>;

    fn call(&mut self, request: Request<ErrorRequest>) -> Self::Future {
        let req = request.into_inner();
        Box::pin(async move {
            let code = Code::from_i32(req.code as i32);
            let mut st_proto = RpcStatusProto {
                code: req.code as i32,
                message: req.message.clone(),
                details: Vec::new(),
            };
            if !req.detail_type_url.is_empty() {
                st_proto.details.push(ProtoAny {
                    type_url: req.detail_type_url,
                    value: req.detail_value,
                });
                let details_bytes = Bytes::from(st_proto.encode_to_vec());
                return Err(Status::with_details(code, req.message, details_bytes));
            }
            Err(Status::new(code, req.message))
        })
    }
}

struct SleepHandler {
    timeout: Option<Duration>,
}

impl UnaryService<SleepRequest> for SleepHandler {
    type Response = EchoResponse;
    type Future = Pin<Box<dyn Future<Output = Result<Response<Self::Response>, Status>> + Send>>;

    fn call(&mut self, request: Request<SleepRequest>) -> Self::Future {
        let req = request.into_inner();
        let timeout = self.timeout;
        Box::pin(async move {
            let sleep_fut = tokio::time::sleep(Duration::from_millis(req.sleep_ms as u64));
            if let Some(dl) = timeout {
                if tokio::time::timeout(dl, sleep_fut).await.is_err() {
                    return Err(Status::deadline_exceeded("deadline exceeded"));
                }
                Ok(Response::new(EchoResponse {
                    has_deadline: true,
                    deadline_remaining_ms: 0,
                    ..Default::default()
                }))
            } else {
                sleep_fut.await;
                Ok(Response::new(EchoResponse::default()))
            }
        })
    }
}

fn wrap_response_trailers(resp: HttpResponse<TonicBody>, trailers: HeaderMap) -> HttpResponse<TonicBody> {
    if trailers.is_empty() {
        return resp;
    }
    let (parts, body) = resp.into_parts();
    HttpResponse::from_parts(
        parts,
        TonicBody::new(TrailingMetaBody {
            inner: body,
            extra_trailers: Some(trailers),
        }),
    )
}

impl Service<HttpRequest<TonicBody>> for InteropSvc {
    type Response = HttpResponse<TonicBody>;
    type Error = Infallible;
    type Future = Pin<Box<dyn Future<Output = Result<Self::Response, Self::Error>> + Send>>;

    fn poll_ready(&mut self, _cx: &mut Context<'_>) -> Poll<Result<(), Self::Error>> {
        Poll::Ready(Ok(()))
    }

    fn call(&mut self, req: HttpRequest<TonicBody>) -> Self::Future {
        let path = req.uri().path().to_string();
        let (ascii, bin, enc, timeout) = extract_meta(req.headers());
        let cancel_resets = Arc::clone(&self.cancel_resets);
        let last_resp_wire_flag = Arc::clone(&self.last_resp_wire_flag);
        let last_resp_wire_bytes = Arc::clone(&self.last_resp_wire_bytes);

        Box::pin(async move {
            match path.as_str() {
                "/interop.v1.InteropService/Unary" => {
                    let (parts, body) = req.into_parts();
                    let raw_bytes = match body.collect().await {
                        Ok(collected) => collected.to_bytes(),
                        Err(e) => {
                            return Ok(Status::internal(format!("collect request body: {e}")).into_http());
                        }
                    };
                    let payload_wire = raw_bytes.len().saturating_sub(5) as u32;
                    let requested_resp_enc = peek_echo_response_encoding(&raw_bytes, &enc).unwrap_or_default();
                    if !requested_resp_enc.is_empty()
                        && requested_resp_enc != "identity"
                        && parse_encoding(&requested_resp_enc).is_none()
                    {
                        return Ok(Status::invalid_argument(format!(
                            "bad response_encoding {requested_resp_enc:?}"
                        ))
                        .into_http());
                    }
                    let replay_body = Full::new(raw_bytes).map_err(|never| -> Status { match never {} });
                    let replay_req = HttpRequest::from_parts(parts, TonicBody::new(replay_body));
                    let mut grpc = Grpc::new(ProstCodec::<EchoResponse, EchoRequest>::default())
                        .accept_compressed(CompressionEncoding::Gzip)
                        .accept_compressed(CompressionEncoding::Deflate)
                        .accept_compressed(CompressionEncoding::Zstd);
                    if let Some(send_enc) = parse_encoding(&requested_resp_enc) {
                        grpc = grpc.send_compressed(send_enc);
                    }
                    let mut extra = HeaderMap::new();
                    extra.insert(HeaderName::from_static("x-echo-trail"), HeaderValue::from_static("done"));
                    if !ascii.is_empty() {
                        if let Ok(v) = HeaderValue::from_str(&ascii) {
                            extra.insert(HeaderName::from_static("x-interop-trail-ascii"), v);
                        }
                    }
                    if !bin.is_empty() {
                        let encoded = base64::engine::general_purpose::STANDARD_NO_PAD.encode(&bin);
                        if let Ok(v) = HeaderValue::from_str(&encoded) {
                            extra.insert(HeaderName::from_static("x-interop-trail-bin"), v);
                        }
                    }
                    let handler = UnaryHandler {
                        cancel_resets,
                        last_resp_wire_flag,
                        last_resp_wire_bytes,
                        wire_bytes: payload_wire,
                        ascii,
                        bin,
                        enc,
                        timeout,
                    };
                    let resp = grpc.unary(handler, replay_req).await;
                    Ok(wrap_response_trailers(resp, extra))
                }
                "/interop.v1.InteropService/ServerStream" => {
                    let mut grpc = Grpc::new(ProstCodec::<EchoResponse, StreamRequest>::default())
                        .accept_compressed(CompressionEncoding::Gzip)
                        .accept_compressed(CompressionEncoding::Deflate)
                        .accept_compressed(CompressionEncoding::Zstd);
                    let mut extra = HeaderMap::new();
                    extra.insert(
                        HeaderName::from_static("x-stream-trail"),
                        HeaderValue::from_static("finished"),
                    );
                    let resp = grpc
                        .server_streaming(ServerStreamHandler { ascii, bin }, req)
                        .await;
                    Ok(wrap_response_trailers(resp, extra))
                }
                "/interop.v1.InteropService/ClientStream" => {
                    let mut grpc = Grpc::new(ProstCodec::<StreamSummary, EchoRequest>::default())
                        .accept_compressed(CompressionEncoding::Gzip)
                        .accept_compressed(CompressionEncoding::Deflate)
                        .accept_compressed(CompressionEncoding::Zstd);
                    Ok(grpc.client_streaming(ClientStreamHandler, req).await)
                }
                "/interop.v1.InteropService/BidiPingPong" => {
                    let mut grpc = Grpc::new(ProstCodec::<EchoResponse, EchoRequest>::default())
                        .accept_compressed(CompressionEncoding::Gzip)
                        .accept_compressed(CompressionEncoding::Deflate)
                        .accept_compressed(CompressionEncoding::Zstd);
                    Ok(grpc.streaming(BidiHandler, req).await)
                }
                "/interop.v1.InteropService/ErrorStatus" => {
                    let mut grpc = Grpc::new(ProstCodec::<EchoResponse, ErrorRequest>::default())
                        .accept_compressed(CompressionEncoding::Gzip)
                        .accept_compressed(CompressionEncoding::Deflate)
                        .accept_compressed(CompressionEncoding::Zstd);
                    Ok(grpc.unary(ErrorStatusHandler, req).await)
                }
                "/interop.v1.InteropService/Sleep" => {
                    let mut grpc = Grpc::new(ProstCodec::<EchoResponse, SleepRequest>::default())
                        .accept_compressed(CompressionEncoding::Gzip)
                        .accept_compressed(CompressionEncoding::Deflate)
                        .accept_compressed(CompressionEncoding::Zstd);
                    Ok(grpc.unary(SleepHandler { timeout }, req).await)
                }
                _ => {
                    let resp = Status::unimplemented(format!("unknown method {path}")).into_http();
                    Ok(resp)
                }
            }
        })
    }
}

#[derive(Clone, Default)]
struct BenchInteropSvc;

impl NamedService for BenchInteropSvc {
    const NAME: &'static str = "interop.v1.InteropService";
}

#[derive(Clone, Default)]
struct BenchUnaryHandler;

impl UnaryService<EchoRequest> for BenchUnaryHandler {
    type Response = EchoResponse;
    type Future = Pin<Box<dyn Future<Output = Result<Response<Self::Response>, Status>> + Send>>;

    fn call(&mut self, request: Request<EchoRequest>) -> Self::Future {
        let req = request.into_inner();
        Box::pin(async move {
            Ok(Response::new(EchoResponse {
                payload: req.payload,
                seq: req.seq,
                ..Default::default()
            }))
        })
    }
}

impl Service<HttpRequest<TonicBody>> for BenchInteropSvc {
    type Response = HttpResponse<TonicBody>;
    type Error = Infallible;
    type Future = Pin<Box<dyn Future<Output = Result<Self::Response, Self::Error>> + Send>>;

    fn poll_ready(&mut self, _cx: &mut Context<'_>) -> Poll<Result<(), Self::Error>> {
        Poll::Ready(Ok(()))
    }

    fn call(&mut self, req: HttpRequest<TonicBody>) -> Self::Future {
        Box::pin(async move {
            if req.uri().path() != "/interop.v1.InteropService/Unary" {
                return Ok(Status::unimplemented("bench server only implements Unary").into_http());
            }
            let mut grpc = Grpc::new(ProstCodec::<EchoResponse, EchoRequest>::default());
            Ok(grpc.unary(BenchUnaryHandler, req).await)
        })
    }
}

async fn serve_bench_on(
    listener: TcpListener,
    shutdown: impl Future<Output = ()> + Send + 'static,
) -> Result<(), tonic::transport::Error> {
    let incoming = tonic::transport::server::TcpIncoming::from(listener).with_nodelay(Some(true));
    tonic::transport::Server::builder()
        .add_service(BenchInteropSvc)
        .serve_with_incoming_shutdown(incoming, shutdown)
        .await
}

async fn serve_on(listener: TcpListener, shutdown: impl Future<Output = ()> + Send + 'static) -> Result<(), tonic::transport::Error> {
    let cancel_resets = Arc::new(AtomicU64::new(0));
    let last_resp_wire_flag = Arc::new(AtomicU64::new(0));
    let last_resp_wire_bytes = Arc::new(AtomicU64::new(0));
    let incoming = H2InspectIncoming {
        listener,
        cancel_resets: Arc::clone(&cancel_resets),
        last_resp_wire_flag: Arc::clone(&last_resp_wire_flag),
        last_resp_wire_bytes: Arc::clone(&last_resp_wire_bytes),
    };
    let svc = InteropSvc {
        cancel_resets,
        last_resp_wire_flag,
        last_resp_wire_bytes,
    };
    tonic::transport::Server::builder()
        .add_service(svc)
        .serve_with_incoming_shutdown(incoming, shutdown)
        .await
}

#[tokio::main]
async fn main() {
    let mut addr = "127.0.0.1:0".to_string();
    let mut watch_stdin = false;
    let mut http1_serve = false;
    let mut bench_serve = false;
    let args: Vec<String> = std::env::args().skip(1).collect();
    let mut i = 0;
    while i < args.len() {
        match args[i].as_str() {
            "--addr" => {
                if i + 1 < args.len() {
                    addr = args[i + 1].clone();
                    i += 2;
                } else {
                    eprintln!("--addr requires a value");
                    std::process::exit(2);
                }
            }
            "--watch-stdin" => {
                watch_stdin = true;
                i += 1;
            }
            "--http1-serve" => {
                http1_serve = true;
                i += 1;
            }
            "--bench-serve" => {
                bench_serve = true;
                i += 1;
            }
            other => {
                eprintln!("unknown flag: {other}");
                std::process::exit(2);
            }
        }
    }

    let sock_addr: SocketAddr = match addr.parse() {
        Ok(a) => a,
        Err(e) => {
            eprintln!("invalid --addr {addr}: {e}");
            std::process::exit(2);
        }
    };
    let listener = match TcpListener::bind(sock_addr).await {
        Ok(l) => l,
        Err(e) => {
            eprintln!("bind failed: {e}");
            std::process::exit(2);
        }
    };
    let port = listener.local_addr().unwrap().port();
    if http1_serve {
        println!("READY {port} hyper-1.13.1");
        let _ = io::Write::flush(&mut io::stdout());
        if let Err(e) = http1_srv::serve_http1(listener).await {
            eprintln!("hyper http1 serve failed: {e}");
            std::process::exit(1);
        }
        return;
    }
    println!("READY {port} {ORACLE_VERSION}");
    let _ = io::Write::flush(&mut io::stdout());

    let (tx, rx) = tokio::sync::oneshot::channel::<()>();
    if watch_stdin {
        std::thread::spawn(move || {
            let mut stdin = io::stdin();
            let _ = io::copy(&mut stdin, &mut io::sink());
            let _ = tx.send(());
        });
    }
    let shutdown = async move {
        let _ = rx.await;
    };

    let serve_res = if bench_serve {
        serve_bench_on(listener, shutdown).await
    } else {
        serve_on(listener, shutdown).await
    };
    if let Err(e) = serve_res {
        eprintln!("tonic serve failed: {e}");
        std::process::exit(1);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use tonic::client::Grpc as ClientGrpc;
    use tonic::transport::Endpoint;

    #[tokio::test]
    async fn tonic_self_test_unary_and_error_status() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let port = listener.local_addr().unwrap().port();
        let (tx, rx) = tokio::sync::oneshot::channel::<()>();
        let srv = tokio::spawn(async move {
            let _ = serve_on(listener, async move {
                let _ = rx.await;
            })
            .await;
        });

        let chan = Endpoint::from_shared(format!("http://127.0.0.1:{port}"))
            .unwrap()
            .connect()
            .await
            .unwrap();
        let mut client = ClientGrpc::new(chan)
            .send_compressed(CompressionEncoding::Gzip)
            .accept_compressed(CompressionEncoding::Gzip);
        client.ready().await.unwrap();

        let payload = b"tonic-self-test-payload-repeated-".repeat(64);
        let mut req = Request::new(EchoRequest {
            payload: payload.clone(),
            response_encoding: "gzip".to_string(),
            seq: 7,
        });
        req.metadata_mut()
            .insert("x-interop-ascii", MetadataValue::from_static("hello"));
        let path: http::uri::PathAndQuery = "/interop.v1.InteropService/Unary".parse().unwrap();
        let resp = client
            .unary(req, path, ProstCodec::<EchoRequest, EchoResponse>::default())
            .await
            .unwrap();
        assert_eq!(resp.metadata().get("x-echo-init").unwrap(), "ok");
        let inner = resp.into_inner();
        assert_eq!(inner.payload, payload);
        assert_eq!(inner.observed_request_encoding, "gzip");
        assert!(inner.observed_request_wire_bytes > 0);
        assert!(inner.observed_request_wire_bytes < inner.observed_request_raw_bytes);

        // Asymmetric check: uncompressed request asking for gzip response must compress on wire.
        let mut asym_client = ClientGrpc::new(
            Endpoint::from_shared(format!("http://127.0.0.1:{port}"))
                .unwrap()
                .connect()
                .await
                .unwrap(),
        )
        .accept_compressed(CompressionEncoding::Gzip);
        asym_client.ready().await.unwrap();
        let asym_resp = asym_client
            .unary(
                Request::new(EchoRequest {
                    payload: payload.clone(),
                    response_encoding: "gzip".to_string(),
                    seq: 8,
                }),
                "/interop.v1.InteropService/Unary".parse().unwrap(),
                ProstCodec::<EchoRequest, EchoResponse>::default(),
            )
            .await
            .unwrap();
        assert_eq!(asym_resp.into_inner().observed_request_encoding, "identity");
        asym_client.ready().await.unwrap();
        let probe_resp = asym_client
            .unary(
                Request::new(EchoRequest::default()),
                "/interop.v1.InteropService/Unary".parse().unwrap(),
                ProstCodec::<EchoRequest, EchoResponse>::default(),
            )
            .await
            .unwrap();
        assert_eq!(probe_resp.metadata().get("x-prev-resp-wire-flag").unwrap(), "1");
        let resp_wire: usize = probe_resp
            .metadata()
            .get("x-prev-resp-wire-bytes")
            .unwrap()
            .to_str()
            .unwrap()
            .parse()
            .unwrap();
        assert!(resp_wire > 0 && resp_wire < payload.len());

        let err_path: http::uri::PathAndQuery =
            "/interop.v1.InteropService/ErrorStatus".parse().unwrap();
        let err_req = Request::new(ErrorRequest {
            code: 7,
            message: "denied".to_string(),
            detail_type_url: "type.googleapis.com/interop.v1.ErrInfo".to_string(),
            detail_value: b"detail-bytes".to_vec(),
        });
        client.ready().await.unwrap();
        let st = client
            .unary(
                err_req,
                err_path,
                ProstCodec::<ErrorRequest, EchoResponse>::default(),
            )
            .await
            .unwrap_err();
        assert_eq!(st.code(), Code::PermissionDenied);
        assert_eq!(st.message(), "denied");
        assert!(!st.details().is_empty());

        let _ = tx.send(());
        let _ = srv.await;
    }
}
