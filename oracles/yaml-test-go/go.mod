module blood-interop/oracles/yaml-test-go

go 1.26

require (
	blood-interop/oracles/benchutil v0.0.0
	blood-interop/oracles/workerpool v0.0.0
	gopkg.in/yaml.v3 v3.0.1
)

replace (
	blood-interop/oracles/benchutil => ../benchutil
	blood-interop/oracles/workerpool => ../workerpool
)
