
ç
interop/v1/interop.proto
interop.v1"f
EchoRequest
payload (Rpayload+
response_encoding (	RresponseEncoding
seq (Rseq"Ù
EchoResponse
payload (Rpayload
seq (Rseq!
has_deadline (RhasDeadline2
deadline_remaining_ms (RdeadlineRemainingMs:
observed_request_encoding (	RobservedRequestEncoding.
observed_ascii_meta (	RobservedAsciiMeta*
observed_bin_meta (RobservedBinMeta=
observed_request_wire_bytes (RobservedRequestWireBytes;
observed_request_raw_bytes	 (RobservedRequestRawBytes2
observed_peer_cancels
 (RobservedPeerCancels"‡
ErrorRequest
code (Rcode
message (	Rmessage&
detail_type_url (	RdetailTypeUrl!
detail_value (RdetailValue")
SleepRequest
sleep_ms (RsleepMs"§
StreamRequest
count (Rcount!
payload_size (RpayloadSize

fail_after (R	failAfter
	fail_code (RfailCode!
fail_message (	RfailMessage"q
StreamSummary#
message_count (RmessageCount
total_bytes (R
totalBytes
checksum (Rchecksum2 
InteropServiceE
BidiPingPong.interop.v1.EchoRequest.interop.v1.EchoResponse(0D
ClientStream.interop.v1.EchoRequest.interop.v1.StreamSummary(A
ErrorStatus.interop.v1.ErrorRequest.interop.v1.EchoResponseE
ServerStream.interop.v1.StreamRequest.interop.v1.EchoResponse0;
Sleep.interop.v1.SleepRequest.interop.v1.EchoResponse:
Unary.interop.v1.EchoRequest.interop.v1.EchoResponsebproto3