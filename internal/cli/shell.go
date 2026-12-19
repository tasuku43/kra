package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func (c *CLI) runShell(args []string) int {
	if len(args) == 0 {
		c.printShellUsage(c.Err)
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		c.printShellUsage(c.Out)
		return exitOK

	case "completion":
		return c.runShellCompletion(args[1:])
	default:
		fmt.Fprintf(c.Err, "unknown command: %q\n", strings.Join(append([]string{"shell"}, args[0]), " "))
		c.printShellUsage(c.Err)
		return exitUsage
	}
}

func (c *CLI) runShellCompletion(args []string) int {
	if len(args) > 1 {
		fmt.Fprintf(c.Err, "unexpected args for shell completion: %q\n", strings.Join(args[1:], " "))
		c.printShellUsage(c.Err)
		return exitUsage
	}

	shellName := ""
	if len(args) == 1 {
		shellName = strings.TrimSpace(args[0])
	} else {
		shellName = detectShellName()
	}
	if shellName == "" {
		shellName = "zsh"
	}

	script, err := renderShellCompletionScript(shellName)
	if err != nil {
		fmt.Fprintf(c.Err, "render shell completion script: %v\n", err)
		return exitUsage
	}
	fmt.Fprint(c.Out, script)
	return exitOK
}

func detectShellName() string {
	raw := strings.TrimSpace(os.Getenv("SHELL"))
	if raw == "" {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(filepath.Base(raw)))
}
