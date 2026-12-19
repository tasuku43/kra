package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tasuku43/kra/internal/app/lifecycle"
	"github.com/tasuku43/kra/internal/app/records"
	"github.com/tasuku43/kra/internal/infra/paths"
)

func (c *CLI) runWSLog(args []string) int {
	workspaceID := ""
	useCurrent := false
	list := false
	rest := append([]string{}, args...)

parseFlags:
	for len(rest) > 0 {
		arg := strings.TrimSpace(rest[0])
		switch {
		case arg == "--":
			rest = rest[1:]
			break parseFlags
		case arg == "-h" || arg == "--help" || arg == "help":
			c.printWSLogUsage(c.Out)
			return exitOK
		case arg == "--id":
			if len(rest) < 2 {
				fmt.Fprintln(c.Err, "--id requires a value")
				c.printWSLogUsage(c.Err)
				return exitUsage
			}
			workspaceID = strings.TrimSpace(rest[1])
			rest = rest[2:]
		case arg == "--list":
			list = true
			rest = rest[1:]
		case arg == "--current":
			useCurrent = true
			rest = rest[1:]
		default:
			if strings.HasPrefix(arg, "--id=") {
				workspaceID = strings.TrimSpace(strings.TrimPrefix(arg, "--id="))
				rest = rest[1:]
				continue
			}
			if strings.HasPrefix(arg, "--current=") {
				v := strings.TrimSpace(strings.TrimPrefix(arg, "--current="))
				if v != "" {
					fmt.Fprintln(c.Err, "--current does not take a value")
					c.printWSLogUsage(c.Err)
					return exitUsage
				}
				useCurrent = true
				rest = rest[1:]
				continue
			}
			if strings.HasPrefix(arg, "-") {
				fmt.Fprintf(c.Err, "unknown flag for ws log: %q\n", arg)
				c.printWSLogUsage(c.Err)
				return exitUsage
			}
			break parseFlags
		}
	}

	if workspaceID != "" && useCurrent {
		fmt.Fprintln(c.Err, "--id and --current cannot be used together")
		c.printWSLogUsage(c.Err)
		return exitUsage
	}
	if workspaceID != "" {
		if err := validateWorkspaceID(workspaceID); err != nil {
			fmt.Fprintf(c.Err, "invalid workspace id: %v\n", err)
			return exitUsage
		}
	}

	message := strings.Join(rest, " ")
	if list && len(rest) > 0 {
		fmt.Fprintln(c.Err, "--list cannot take a message")
		return exitUsage
	}
	if !list && strings.TrimSpace(message) == "" {
		fmt.Fprintln(c.Err, "log message is required")
		c.printWSLogUsage(c.Err)
		return exitUsage
	}

	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(c.Err, "get working dir: %v\n", err)
		return exitError
	}
	root, err := paths.ResolveExistingRoot(wd)
	if err != nil {
		fmt.Fprintf(c.Err, "resolve KRA_ROOT: %v\n", err)
		return exitError
	}

	if workspaceID == "" {
		current, ok := detectWorkspaceFromCWD(root, wd)
		if !ok {
			if useCurrent {
				fmt.Fprintln(c.Err, "ws log --current requires current path under workspaces/<id>/... or archive/<id>/...")
				return exitError
			}
			fmt.Fprintln(c.Err, "ws log requires --id <id> or current path under workspaces/<id>/... or archive/<id>/...")
			c.printWSLogUsage(c.Err)
			return exitUsage
		}
		workspaceID = current.ID
	}

	workspacePath, ok, err := resolveWorkspacePathByID(root, workspaceID)
	if err != nil {
		fmt.Fprintf(c.Err, "resolve workspace path: %v\n", err)
		return exitError
	}
	if !ok {
		fmt.Fprintf(c.Err, "workspace not found: %s\n", workspaceID)
		return exitError
	}

	logPath := filepath.Join(workspacePath, "log.txt")
	if list {
		if err := records.CheckLog(logPath); err != nil {
			fmt.Fprintln(c.Err, err)
			return exitError
		}
		f, err := os.Open(logPath)
		if os.IsNotExist(err) {
			return exitOK
		}
		if err != nil {
			fmt.Fprintln(c.Err, err)
			return exitError
		}
		defer f.Close()
		if _, err := io.Copy(c.Out, f); err != nil {
			fmt.Fprintln(c.Err, err)
			return exitError
		}
		return exitOK
	}
	if err := records.Append(logPath, message, time.Now()); err != nil {
		fmt.Fprintf(c.Err, "append workspace log: %v\n", err)
		return exitError
	}

	rel, _ := filepath.Rel(root, workspacePath)
	t := lifecycle.NewTarget(root, workspaceID, rel, rel)
	c.publishLog(t, message)

	useColorOut := writerSupportsColor(c.Out)
	printResultSection(
		c.Out,
		useColorOut,
		styleSuccess(fmt.Sprintf("log appended: %s", logPath), useColorOut),
		styleMuted(fmt.Sprintf("workspace: %s", workspaceID), useColorOut),
	)
	return exitOK
}

// The private message is captured only by the mirror, never in the public envelope.
func (c *CLI) publishLog(t lifecycle.Target, message string) {
	var mirror lifecycle.Observer
	if c.tools.log != nil {
		mirror = func(ctx context.Context, _ lifecycle.Envelope) error { return c.tools.log(ctx, message) }
	}
	c.events.PublishWith(context.Background(), lifecycle.Logged, t, mirror)
}
