package main

import (
	"fmt"
	"os"

	"blood-interop/oracles/benchutil"
	"gopkg.in/yaml.v3"
)

func yamlNodeChecksum(n *yaml.Node) uint64 {
	if n == nil {
		return 0
	}
	var acc uint64
	switch n.Kind {
	case yaml.MappingNode:
		acc += 23
	case yaml.SequenceNode:
		acc += 17
	case yaml.ScalarNode:
		acc += uint64(len(n.Value))*31 + 13
	}
	for _, ch := range n.Content {
		acc += yamlNodeChecksum(ch)
	}
	return acc
}

func runGoYamlBench(path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	row, err := benchutil.RunTimed(
		"yaml-4k-parse",
		"go-yaml-v3.0.1",
		"Go (gopkg.in/yaml.v3)",
		uint64(len(raw)),
		"yaml.Node full parse + structural node checksum",
		3,
		func() (uint64, uint64, error) {
			var doc yaml.Node
			if err := yaml.Unmarshal(raw, &doc); err != nil {
				return 0, 0, err
			}
			return uint64(len(raw)), yamlNodeChecksum(&doc), nil
		},
	)
	if err != nil {
		return err
	}
	return benchutil.EmitJSON([]benchutil.Row{row})
}

func runGoYamlBenchCLI(path string) {
	if err := runGoYamlBench(path); err != nil {
		fmt.Fprintf(os.Stderr, "yaml bench error: %v\n", err)
		os.Exit(2)
	}
}
