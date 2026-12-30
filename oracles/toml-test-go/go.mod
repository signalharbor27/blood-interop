module blood-interop/oracles/toml-test-go

go 1.27.3

require (
	blood-interop/oracles/benchutil v0.0.0
	github.com/BurntSushi/toml v1.6.0
	github.com/toml-lang/toml-test/v2 v2.2.0
)

replace blood-interop/oracles/benchutil => ../benchutil
