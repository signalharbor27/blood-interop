module blood-interop/oracles/grpc-go

go 1.26.0

require (
	blood-interop/oracles/benchutil v0.0.0
	github.com/klauspost/compress v1.21.0
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261221170044-6871568f69e5
	google.golang.org/grpc v1.86.0
	google.golang.org/protobuf v1.36.12
)

require (
	golang.org/x/net v0.60.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/text v0.42.0 // indirect
)

replace blood-interop/oracles/benchutil => ../benchutil
