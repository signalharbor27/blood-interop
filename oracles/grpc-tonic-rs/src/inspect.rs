use bytes::Bytes;
use futures_core::Stream;
use http::HeaderMap;
use http_body::{Body as HttpBody, Frame, SizeHint};
use std::io;
use std::pin::Pin;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::Arc;
use std::task::{Context, Poll};
use tokio::io::{AsyncRead, AsyncWrite, ReadBuf};
use tokio::net::{TcpListener, TcpStream};
use tonic::body::Body as TonicBody;
use tonic::transport::server::Connected;
use tonic::Status;

const H2_CLIENT_PREFACE: &[u8] = b"PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n";

fn scan_out_frames_slice(buf: &mut Vec<u8>, record: Option<(&AtomicU64, &AtomicU64)>) {
    while buf.len() >= 9 {
        let frame_len =
            ((buf[0] as usize) << 16) | ((buf[1] as usize) << 8) | (buf[2] as usize);
        if buf.len() < 9 + frame_len {
            return;
        }
        let frame_type = buf[3];
        if let Some((flag_out, bytes_out)) = record {
            if frame_type == 0x00 && frame_len >= 5 {
                flag_out.store(buf[9] as u64, Ordering::Relaxed);
                let msg_len = u32::from_be_bytes([buf[10], buf[11], buf[12], buf[13]]);
                bytes_out.store(msg_len as u64, Ordering::Relaxed);
            }
        }
        buf.drain(..(9 + frame_len));
    }
}

/// Passively inspects incoming TCP bytes for RFC 9113 `RST_STREAM(CANCEL)` frames
/// and outgoing HTTP/2 `DATA` frames for the 5-byte gRPC envelope compression flag/length.
pub struct H2CancelInspectStream {
    inner: TcpStream,
    cancel_resets: Arc<AtomicU64>,
    last_resp_wire_flag: Arc<AtomicU64>,
    last_resp_wire_bytes: Arc<AtomicU64>,
    buf: Vec<u8>,
    preface_done: bool,
    out_buf: Vec<u8>,
}

impl H2CancelInspectStream {
    pub fn new(
        inner: TcpStream,
        cancel_resets: Arc<AtomicU64>,
        last_resp_wire_flag: Arc<AtomicU64>,
        last_resp_wire_bytes: Arc<AtomicU64>,
    ) -> Self {
        Self {
            inner,
            cancel_resets,
            last_resp_wire_flag,
            last_resp_wire_bytes,
            buf: Vec::with_capacity(256),
            preface_done: false,
            out_buf: Vec::with_capacity(256),
        }
    }

    fn scan_frames(&mut self) {
        if !self.preface_done {
            if self.buf.len() < H2_CLIENT_PREFACE.len() {
                return;
            }
            if self.buf.starts_with(H2_CLIENT_PREFACE) {
                self.buf.drain(..H2_CLIENT_PREFACE.len());
            }
            self.preface_done = true;
        }
        while self.buf.len() >= 9 {
            let frame_len = ((self.buf[0] as usize) << 16)
                | ((self.buf[1] as usize) << 8)
                | (self.buf[2] as usize);
            if self.buf.len() < 9 + frame_len {
                return;
            }
            let frame_type = self.buf[3];
            if frame_type == 0x03 && frame_len == 4 {
                let code = u32::from_be_bytes([
                    self.buf[9],
                    self.buf[10],
                    self.buf[11],
                    self.buf[12],
                ]);
                if code == 0x08 {
                    self.cancel_resets.fetch_add(1, Ordering::Relaxed);
                }
            }
            self.buf.drain(..(9 + frame_len));
        }
    }
}

impl Connected for H2CancelInspectStream {
    type ConnectInfo = tonic::transport::server::TcpConnectInfo;

    fn connect_info(&self) -> Self::ConnectInfo {
        self.inner.connect_info()
    }
}

impl AsyncRead for H2CancelInspectStream {
    fn poll_read(
        self: Pin<&mut Self>,
        cx: &mut Context<'_>,
        buf: &mut ReadBuf<'_>,
    ) -> Poll<io::Result<()>> {
        let me = self.get_mut();
        let before = buf.filled().len();
        let poll = Pin::new(&mut me.inner).poll_read(cx, buf);
        if let Poll::Ready(Ok(())) = &poll {
            let after = buf.filled().len();
            if after > before {
                me.buf.extend_from_slice(&buf.filled()[before..after]);
                me.scan_frames();
            }
        }
        poll
    }
}

impl AsyncWrite for H2CancelInspectStream {
    fn poll_write(
        self: Pin<&mut Self>,
        cx: &mut Context<'_>,
        buf: &[u8],
    ) -> Poll<io::Result<usize>> {
        let me = self.get_mut();
        // Preview outbound HTTP/2 DATA frames BEFORE writing to TCP so last_resp_wire_*
        // is guaranteed visible before the peer can receive trailers and send the probe RPC.
        if !buf.is_empty() {
            let mut preview = Vec::with_capacity(me.out_buf.len() + buf.len());
            preview.extend_from_slice(&me.out_buf);
            preview.extend_from_slice(buf);
            scan_out_frames_slice(
                &mut preview,
                Some((&me.last_resp_wire_flag, &me.last_resp_wire_bytes)),
            );
        }
        let poll = Pin::new(&mut me.inner).poll_write(cx, buf);
        if let Poll::Ready(Ok(n)) = &poll {
            if *n > 0 {
                me.out_buf.extend_from_slice(&buf[..*n]);
                scan_out_frames_slice(&mut me.out_buf, None);
            }
        }
        poll
    }

    fn poll_flush(self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<io::Result<()>> {
        Pin::new(&mut self.get_mut().inner).poll_flush(cx)
    }

    fn poll_shutdown(self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<io::Result<()>> {
        Pin::new(&mut self.get_mut().inner).poll_shutdown(cx)
    }
}

pub struct H2InspectIncoming {
    pub listener: TcpListener,
    pub cancel_resets: Arc<AtomicU64>,
    pub last_resp_wire_flag: Arc<AtomicU64>,
    pub last_resp_wire_bytes: Arc<AtomicU64>,
}

impl Stream for H2InspectIncoming {
    type Item = io::Result<H2CancelInspectStream>;

    fn poll_next(self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<Option<Self::Item>> {
        let me = self.get_mut();
        match me.listener.poll_accept(cx) {
            Poll::Ready(Ok((stream, _))) => {
                let _ = stream.set_nodelay(true);
                Poll::Ready(Some(Ok(H2CancelInspectStream::new(
                    stream,
                    Arc::clone(&me.cancel_resets),
                    Arc::clone(&me.last_resp_wire_flag),
                    Arc::clone(&me.last_resp_wire_bytes),
                ))))
            }
            Poll::Ready(Err(e)) => Poll::Ready(Some(Err(e))),
            Poll::Pending => Poll::Pending,
        }
    }
}

/// Appends custom gRPC trailing metadata entries onto tonic's response trailer frame.
pub struct TrailingMetaBody {
    pub inner: TonicBody,
    pub extra_trailers: Option<HeaderMap>,
}

impl HttpBody for TrailingMetaBody {
    type Data = Bytes;
    type Error = Status;

    fn poll_frame(
        self: Pin<&mut Self>,
        cx: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Self::Data>, Self::Error>>> {
        let me = self.get_mut();
        match Pin::new(&mut me.inner).poll_frame(cx) {
            Poll::Ready(Some(Ok(mut frame))) => {
                if let Some(trailers) = frame.trailers_mut() {
                    if let Some(extra) = me.extra_trailers.take() {
                        for (k, v) in extra.iter() {
                            trailers.append(k.clone(), v.clone());
                        }
                    }
                }
                Poll::Ready(Some(Ok(frame)))
            }
            other => other,
        }
    }

    fn is_end_stream(&self) -> bool {
        self.inner.is_end_stream()
    }

    fn size_hint(&self) -> SizeHint {
        self.inner.size_hint()
    }
}
