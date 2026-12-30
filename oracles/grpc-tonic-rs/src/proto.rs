use prost::Message;

/// Matches `proto/interop/v1/interop.proto` field-for-field.
#[derive(Clone, PartialEq, Message)]
pub struct EchoRequest {
    #[prost(bytes = "vec", tag = "1")]
    pub payload: Vec<u8>,
    #[prost(string, tag = "2")]
    pub response_encoding: String,
    #[prost(uint32, tag = "3")]
    pub seq: u32,
}

#[derive(Clone, PartialEq, Message)]
pub struct EchoResponse {
    #[prost(bytes = "vec", tag = "1")]
    pub payload: Vec<u8>,
    #[prost(uint32, tag = "2")]
    pub seq: u32,
    #[prost(bool, tag = "3")]
    pub has_deadline: bool,
    #[prost(int64, tag = "4")]
    pub deadline_remaining_ms: i64,
    #[prost(string, tag = "5")]
    pub observed_request_encoding: String,
    #[prost(string, tag = "6")]
    pub observed_ascii_meta: String,
    #[prost(bytes = "vec", tag = "7")]
    pub observed_bin_meta: Vec<u8>,
    #[prost(uint32, tag = "8")]
    pub observed_request_wire_bytes: u32,
    #[prost(uint32, tag = "9")]
    pub observed_request_raw_bytes: u32,
    #[prost(uint64, tag = "10")]
    pub observed_peer_cancels: u64,
}

#[derive(Clone, PartialEq, Message)]
pub struct StreamRequest {
    #[prost(uint32, tag = "1")]
    pub count: u32,
    #[prost(uint32, tag = "2")]
    pub payload_size: u32,
    #[prost(uint32, tag = "3")]
    pub fail_after: u32,
    #[prost(uint32, tag = "4")]
    pub fail_code: u32,
    #[prost(string, tag = "5")]
    pub fail_message: String,
}

#[derive(Clone, PartialEq, Message)]
pub struct StreamSummary {
    #[prost(uint32, tag = "1")]
    pub message_count: u32,
    #[prost(uint64, tag = "2")]
    pub total_bytes: u64,
    #[prost(uint64, tag = "3")]
    pub checksum: u64,
}

#[derive(Clone, PartialEq, Message)]
pub struct ErrorRequest {
    #[prost(uint32, tag = "1")]
    pub code: u32,
    #[prost(string, tag = "2")]
    pub message: String,
    #[prost(string, tag = "3")]
    pub detail_type_url: String,
    #[prost(bytes = "vec", tag = "4")]
    pub detail_value: Vec<u8>,
}

#[derive(Clone, PartialEq, Message)]
pub struct SleepRequest {
    #[prost(uint32, tag = "1")]
    pub sleep_ms: u32,
}

/// Minimal `google.rpc.Status` + `google.protobuf.Any` for `grpc-status-details-bin`.
#[derive(Clone, PartialEq, Message)]
pub struct ProtoAny {
    #[prost(string, tag = "1")]
    pub type_url: String,
    #[prost(bytes = "vec", tag = "2")]
    pub value: Vec<u8>,
}

#[derive(Clone, PartialEq, Message)]
pub struct RpcStatusProto {
    #[prost(int32, tag = "1")]
    pub code: i32,
    #[prost(string, tag = "2")]
    pub message: String,
    #[prost(message, repeated, tag = "3")]
    pub details: Vec<ProtoAny>,
}
