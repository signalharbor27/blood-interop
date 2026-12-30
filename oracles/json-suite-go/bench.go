package main

import (
	"bytes"
	"encoding/json"
	"os"
	"runtime"
	"sync"

	"blood-interop/oracles/benchutil"
)

func goJsonChecksum(v any) uint64 {
	switch t := v.(type) {
	case nil:
		return 1
	case bool:
		if t {
			return 3
		}
		return 2
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return uint64(i) + 7
		}
		return 11
	case string:
		return uint64(len(t))*31 + 13
	case []any:
		acc := uint64(len(t)) * 17
		for _, el := range t {
			acc += goJsonChecksum(el)
		}
		return acc
	case map[string]any:
		acc := uint64(len(t)) * 23
		for k, val := range t {
			acc += uint64(len(k)) * 37
			acc += goJsonChecksum(val)
		}
		return acc
	default:
		return 5
	}
}

type benchLimits struct {
	MaxStreams uint64 `json:"max_streams"`
	Window     uint64 `json:"window"`
}

type benchService struct {
	ID        uint64      `json:"id"`
	Name      string      `json:"name"`
	Port      uint64      `json:"port"`
	Delta     int64       `json:"delta"`
	Weight    float64     `json:"weight"`
	Enabled   bool        `json:"enabled"`
	LastError *string     `json:"last_error"`
	Tags      []string    `json:"tags"`
	Limits    benchLimits `json:"limits"`
}

type benchConfig struct {
	Schema     string         `json:"schema"`
	Active     bool           `json:"active"`
	Deprecated bool           `json:"deprecated"`
	Owner      *string        `json:"owner"`
	Services   []benchService `json:"services"`
}

func typedJsonChecksum(cfg *benchConfig) uint64 {
	var ownerLen uint64
	if cfg.Owner != nil {
		ownerLen = uint64(len(*cfg.Owner))
	}
	acc := uint64(len(cfg.Schema))*31 + ownerLen*17
	if cfg.Active {
		acc += 3
	} else {
		acc += 2
	}
	if cfg.Deprecated {
		acc += 3
	} else {
		acc += 2
	}
	for i := range cfg.Services {
		s := &cfg.Services[i]
		var errLen uint64
		if s.LastError != nil {
			errLen = uint64(len(*s.LastError))
		}
		acc += s.ID*3 + uint64(len(s.Name))*5 + s.Port*7 + uint64(s.Delta)*11 + uint64(s.Weight*4.0)*13 + errLen*29 + s.Limits.MaxStreams*37 + s.Limits.Window*41
		if s.Enabled {
			acc += 19
		} else {
			acc += 23
		}
		for _, tag := range s.Tags {
			acc += uint64(len(tag)) * 43
		}
	}
	return acc
}

func runGoJSONBench(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	domRow, err := benchutil.RunTimed(
		"json-8k-parse",
		"go-encoding-json",
		"Go (stdlib)",
		uint64(len(raw)),
		"DOM Value decode + structural checksum",
		3,
		func() (uint64, uint64, error) {
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber()
			var v any
			if err := dec.Decode(&v); err != nil {
				return 0, 0, err
			}
			return uint64(len(raw)), goJsonChecksum(v), nil
		},
	)
	if err != nil {
		return err
	}
	typedRow, err := benchutil.RunTimed(
		"json-8k-typed",
		"go-encoding-json-struct",
		"Go (stdlib)",
		uint64(len(raw)),
		"typed struct Unmarshal + field checksum",
		3,
		func() (uint64, uint64, error) {
			var cfg benchConfig
			if err := json.Unmarshal(raw, &cfg); err != nil {
				return 0, 0, err
			}
			return uint64(len(raw)), typedJsonChecksum(&cfg), nil
		},
	)
	if err != nil {
		return err
	}
	runtime.GOMAXPROCS(8)
	parRow, err := benchutil.RunTimed(
		"par8-json-typed-128",
		"go-encoding-json-par8",
		"Go (8 goroutines)",
		uint64(len(raw)*128),
		"8-core goroutines x 16 typed json.Unmarshal (128 docs/batch)",
		3,
		func() (uint64, uint64, error) {
			var partials [8]uint64
			var errs [8]error
			var wg sync.WaitGroup
			wg.Add(8)
			for w := 0; w < 8; w++ {
				go func(wid int) {
					defer wg.Done()
					var acc uint64
					for k := 0; k < 16; k++ {
						var cfg benchConfig
						if err := json.Unmarshal(raw, &cfg); err != nil {
							errs[wid] = err
							return
						}
						acc += typedJsonChecksum(&cfg)
					}
					partials[wid] = acc
				}(w)
			}
			wg.Wait()
			var sum uint64
			for w := 0; w < 8; w++ {
				if errs[w] != nil {
					return 0, 0, errs[w]
				}
				sum += partials[w]
			}
			return uint64(len(raw) * 128), sum, nil
		},
	)
	if err != nil {
		return err
	}
	return benchutil.EmitJSON([]benchutil.Row{domRow, typedRow, parRow})
}
