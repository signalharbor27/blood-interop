package main

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	tomltest "github.com/toml-lang/toml-test/v2"
)

type burntSushiParser struct{}

func toTagged(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = toTagged(val)
		}
		return out
	case []map[string]any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = toTagged(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = toTagged(val)
		}
		return out
	case string:
		return map[string]string{"type": "string", "value": x}
	case bool:
		return map[string]string{"type": "bool", "value": strconv.FormatBool(x)}
	case int64:
		return map[string]string{"type": "integer", "value": strconv.FormatInt(x, 10)}
	case float64:
		if math.IsNaN(x) {
			return map[string]string{"type": "float", "value": "nan"}
		}
		if math.IsInf(x, 1) {
			return map[string]string{"type": "float", "value": "inf"}
		}
		if math.IsInf(x, -1) {
			return map[string]string{"type": "float", "value": "-inf"}
		}
		return map[string]string{"type": "float", "value": strconv.FormatFloat(x, 'g', -1, 64)}
	case time.Time:
		return map[string]string{"type": "datetime", "value": x.Format(time.RFC3339Nano)}
	default:
		return x
	}
}

func (burntSushiParser) Run(_ context.Context, input string) (int, string, bool, error) {
	var data map[string]any
	if _, err := toml.Decode(input, &data); err != nil {
		return 0, err.Error(), true, nil
	}
	b, err := json.Marshal(toTagged(data))
	if err != nil {
		return 0, err.Error(), true, nil
	}
	return 0, string(b), false, nil
}

func (burntSushiParser) Cmd() []string { return []string{"burntsushi"} }

func TestTomlTestRunnerSelfCheck(t *testing.T) {
	runner := tomltest.Runner{
		Files:    tomltest.TestCases(),
		Decoder:  burntSushiParser{},
		Version:  "1.0.0",
		Parallel: 2,
		RunTests: []string{"valid/bool/bool", "valid/integer/integer", "invalid/key/*"},
		Timeout:  2 * time.Second,
	}
	res, err := runner.Run()
	if err != nil {
		t.Fatalf("runner.Run failed: %v", err)
	}
	if res.PassedValid != 2 || res.PassedInvalid < 1 || res.FailedValid != 0 || res.FailedInvalid != 0 {
		t.Fatalf("unexpected self-test counts: %+v", res)
	}
}
