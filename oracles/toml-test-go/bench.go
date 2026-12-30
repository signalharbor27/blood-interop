package main

import (
	"os"
	"time"

	"blood-interop/oracles/benchutil"
	"github.com/BurntSushi/toml"
)

func tomlValChecksum(v any) uint64 {
	switch t := v.(type) {
	case bool:
		if t {
			return 3
		}
		return 2
	case int64:
		return uint64(t) + 7
	case float64:
		return 11
	case string:
		return uint64(len(t))*31 + 13
	case time.Time:
		return 19
	case []any:
		acc := uint64(len(t)) * 17
		for _, el := range t {
			acc += tomlValChecksum(el)
		}
		return acc
	case []map[string]any:
		acc := uint64(len(t)) * 17
		for _, el := range t {
			acc += tomlValChecksum(el)
		}
		return acc
	case map[string]any:
		acc := uint64(len(t)) * 23
		for k, val := range t {
			acc += uint64(len(k)) * 37
			acc += tomlValChecksum(val)
		}
		return acc
	default:
		return 5
	}
}

func runBurntSushiBench(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	src := string(raw)
	row, err := benchutil.RunTimed(
		"toml-3k-parse",
		"go-BurntSushi-toml",
		"Go (BurntSushi)",
		uint64(len(raw)),
		"full TOML DOM decode + structural checksum",
		3,
		func() (uint64, uint64, error) {
			var m map[string]any
			if _, err := toml.Decode(src, &m); err != nil {
				return 0, 0, err
			}
			return uint64(len(raw)), tomlValChecksum(m), nil
		},
	)
	if err != nil {
		return err
	}
	return benchutil.EmitJSON([]benchutil.Row{row})
}
