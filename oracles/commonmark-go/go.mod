module blood-interop/oracles/commonmark-go

go 1.26

require (
	blood-interop/oracles/benchutil v0.0.0
	blood-interop/oracles/workerpool v0.0.0
	github.com/yuin/goldmark v1.7.8
)

replace (
	blood-interop/oracles/benchutil => ../benchutil
	blood-interop/oracles/workerpool => ../workerpool
)
