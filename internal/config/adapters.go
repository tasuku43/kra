package config

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Pointers preserve explicit false through config merge and preset round trips.
type Adapters struct {
	CMUX struct {
		Enabled *bool `yaml:"enabled,omitempty"`
	} `yaml:"cmux,omitempty"`
	Git struct {
		AutoCommit *bool `yaml:"auto_commit,omitempty"`
	} `yaml:"git,omitempty"`
}

func (a Adapters) CMUXEnabled() bool { return a.CMUX.Enabled == nil || *a.CMUX.Enabled }
func (a Adapters) AutoCommit() bool  { return a.Git.AutoCommit == nil || *a.Git.AutoCommit }

// Validate the adapter subtree strictly without rejecting legacy top-level keys.
func (a *Adapters) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("adapters must be a mapping")
	}
	for i := 0; i < len(node.Content); i += 2 {
		name, fields := node.Content[i].Value, node.Content[i+1]
		key, ok := map[string]string{"cmux": "enabled", "git": "auto_commit"}[name]
		if !ok {
			return fmt.Errorf("unknown adapter %q", name)
		}
		if fields.Kind != yaml.MappingNode {
			return fmt.Errorf("adapters.%s must be a mapping", name)
		}
		for j := 0; j < len(fields.Content); j += 2 {
			if fields.Content[j].Value != key {
				return fmt.Errorf("unknown adapters.%s option %q", name, fields.Content[j].Value)
			}
			if fields.Content[j+1].ShortTag() != "!!bool" {
				return fmt.Errorf("adapters.%s.%s must be a boolean", name, key)
			}
		}
	}
	type plain Adapters
	return node.Decode((*plain)(a))
}
