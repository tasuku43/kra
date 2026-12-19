package cli

import (
	"fmt"
	"os"

	"github.com/tasuku43/kra/internal/config"
	"github.com/tasuku43/kra/internal/infra/paths"
)

func (c *CLI) loadMergedConfig(root string) (config.Config, error) {
	globalPath, err := paths.ConfigPath()
	if err != nil {
		return config.Config{}, fmt.Errorf("resolve global config path: %w", err)
	}
	globalCfg, err := config.LoadFile(globalPath)
	if err != nil {
		return config.Config{}, fmt.Errorf("load global config %s: %w", globalPath, err)
	}

	rootPath := paths.RootConfigPath(root)
	rootCfg, err := config.LoadFile(rootPath)
	if err != nil {
		return config.Config{}, fmt.Errorf("load root config %s: %w", rootPath, err)
	}

	merged := config.Merge(globalCfg, rootCfg)
	if err := merged.Validate(); err != nil {
		return config.Config{}, err
	}
	return merged, nil
}

// Bind once for the invocation, before scaffolding or any command mutation.
func (c *CLI) configureAdapters(args []string) error {
	switch args[0] {
	case "ws", "task", "doctor":
	case "root":
		if len(args) < 2 || args[1] != "open" {
			return nil
		}
	default:
		return nil
	}
	if len(args) > 1 && (args[1] == "help" || args[1] == "--help" || args[1] == "-h") {
		return nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return err
	}
	root, err := paths.ResolveExistingRoot(wd)
	if err != nil {
		return nil
	} // Keep command-specific missing-root errors.
	cfg, err := c.loadMergedConfig(root)
	if err != nil {
		return err
	}
	c.bindTools(cfg.Adapters.CMUXEnabled())
	c.skipSnapshots = !cfg.Adapters.AutoCommit()
	c.snapshotImports = cfg.Adapters.Git.AutoCommit != nil && !c.skipSnapshots
	return nil
}
