package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/tasuku43/kra/internal/app/lifecycle"
	appopen "github.com/tasuku43/kra/internal/app/open"
	"github.com/tasuku43/kra/internal/app/wsdoc"
)

type toolAdapters struct {
	open     appopen.Provider
	document func(context.Context, wsdoc.OpenRequest) (wsdoc.OpenResult, string, string)
	todo     func() cmuxTodoReconciler
	current  func(string) (wsTaskTarget, error)
	log      func(context.Context, string) error
	closed   lifecycle.Observer
}

func (a toolAdapters) todoReconciler() cmuxTodoReconciler {
	if a.todo == nil {
		return nil
	}
	return a.todo()
}

func (c *CLI) bindTools(enabled bool) {
	c.tools = toolAdapters{}
	if !enabled {
		return
	}
	c.tools = toolAdapters{
		open: c.openCMUX,
		document: func(ctx context.Context, r wsdoc.OpenRequest) (wsdoc.OpenResult, string, string) {
			return newWSDocService().Open(ctx, r)
		},
		todo:    func() cmuxTodoReconciler { return newCMUXTodoReconciler() },
		current: resolveWSTaskTargetFromCMUXCurrent,
		log:     mirrorCMUXLog,
		closed: func(ctx context.Context, e lifecycle.Envelope) error {
			closeMappedCMUXWorkspacesBestEffort(ctx, e.Root, e.WorkspaceID, c.debugf)
			return nil
		},
	}
}

var runCMUXLogCommand = func(ctx context.Context, message string) error {
	cmd := exec.CommandContext(ctx, "cmux", "log", "--level", "info", message)
	if out, err := cmd.CombinedOutput(); err != nil {
		trimmed := strings.TrimSpace(string(out))
		if trimmed == "" {
			return err
		}
		return fmt.Errorf("%s: %w", trimmed, err)
	}
	return nil
}

func mirrorCMUXLog(ctx context.Context, message string) error {
	if strings.TrimSpace(os.Getenv("CMUX_WORKSPACE_ID")) == "" {
		return nil
	}
	return runCMUXLogCommand(ctx, message)
}
