// Package open coordinates a single provider transaction across validated targets.
package open

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/tasuku43/kra/internal/app/lifecycle"
)

type Target struct{ WorkspaceID, WorkspacePath, Title string }
type Request struct {
	Root            string
	Targets         []Target
	Concurrency     int
	Multi, RootOnly bool
	Command         string
}
type Item struct {
	WorkspaceID, WorkspacePath, RuntimeID string
	Ordinal                               int
	Title                                 string
	ReusedExisting                        bool
	Command                               string
	CommandExecuted                       bool
	GroupWarning                          string
}
type Failure struct{ WorkspaceID, Code, Message string }
type Result struct {
	Results                 []Item
	Failures                []Failure
	Fallback, Code, Message string
}
type Provider func(context.Context, Request) Result
type Service struct {
	Provider        Provider
	ChangeDirectory func(string) error
	Advance         func(string, []Item) error
	Record          func(context.Context, string, []Item) (string, error)
	Events          *lifecycle.Bus
}

func (s Service) Run(ctx context.Context, r Request) Result {
	if len(r.Targets) == 0 {
		return Result{Code: "invalid_argument", Message: "missing open target"}
	}
	targets := make(map[string]lifecycle.Target, len(r.Targets))
	for _, t := range r.Targets {
		path := filepath.Join("workspaces", t.WorkspaceID)
		if r.RootOnly {
			path = "."
		}
		targets[t.WorkspaceID] = lifecycle.NewTarget(r.Root, t.WorkspaceID, path, path)
	}
	first := r.Targets[0]
	var hook lifecycle.Hook[Request, Result]
	if s.Provider != nil {
		if err := hook.Register(lifecycle.Opening, func(ctx context.Context, _ lifecycle.Envelope, req Request) (Result, error) {
			return s.Provider(ctx, req), nil
		}); err != nil {
			return Result{Code: "internal_error", Message: err.Error()}
		}
	}
	out, err := hook.Call(ctx, targets[first.WorkspaceID], r)
	if err != nil {
		return Result{Code: "internal_error", Message: err.Error()}
	}
	if out.Code != "" {
		return out
	}
	if s.Provider == nil {
		out.Fallback = "no workspace opener configured"
	}
	if out.Fallback != "" {
		if len(r.Targets) != 1 {
			return Result{Code: "opener_unavailable", Message: out.Fallback + "; directory fallback supports a single target only"}
		}
		if err := s.ChangeDirectory(first.WorkspacePath); err != nil {
			return Result{Code: "internal_error", Message: fmt.Sprintf("write shell action: %v", err)}
		}
		if r.Command != "" {
			out.Fallback += "; startup command skipped"
		}
		out.Results = []Item{{WorkspaceID: first.WorkspaceID, WorkspacePath: first.WorkspacePath}}
	}
	if r.RootOnly || len(out.Results) == 0 {
		return out
	}
	if err := s.Advance(r.Root, out.Results); err != nil {
		return Result{Code: "workspace_state_update_failed", Message: fmt.Sprintf("advance workspace work_state: %v", err)}
	}
	if s.Record != nil {
		var record lifecycle.Hook[[]Item, string]
		if err := record.Register(lifecycle.OpenRecord, func(ctx context.Context, e lifecycle.Envelope, items []Item) (string, error) {
			return s.Record(ctx, e.Root, items)
		}); err != nil {
			return Result{Code: "internal_error", Message: err.Error()}
		}
		if _, err := record.Call(ctx, targets[out.Results[0].WorkspaceID], out.Results); err != nil {
			return Result{Code: "workspace_state_commit_failed", Message: fmt.Sprintf("commit workspace open state: %v", err)}
		}
	}
	if s.Events != nil {
		for _, item := range out.Results {
			s.Events.Publish(ctx, lifecycle.Opened, targets[item.WorkspaceID])
		}
	}
	return out
}
