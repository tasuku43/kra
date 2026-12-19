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
type Provider func(context.Context, []lifecycle.Envelope, Request) Result
type Service struct {
	Provider        Provider
	ChangeDirectory func(string) error
	Advance         func(string, []Item) error
	Record          func(context.Context, []lifecycle.Envelope) (string, error)
	Events          *lifecycle.Bus
}

func (s Service) Run(ctx context.Context, r Request) Result {
	if len(r.Targets) == 0 {
		return Result{Code: "invalid_argument", Message: "missing open target"}
	}
	targets := make(map[string]lifecycle.Target, len(r.Targets))
	batch := make([]lifecycle.Target, 0, len(r.Targets))
	for _, t := range r.Targets {
		if _, exists := targets[t.WorkspaceID]; exists {
			return Result{Code: "invalid_argument", Message: "duplicate open target"}
		}
		path := filepath.Join("workspaces", t.WorkspaceID)
		if r.RootOnly {
			path = "."
		}
		target := lifecycle.NewTarget(r.Root, t.WorkspaceID, path, path)
		targets[t.WorkspaceID] = target
		batch = append(batch, target)
	}
	first := r.Targets[0]
	if err := ctx.Err(); err != nil {
		return Result{Code: "internal_error", Message: err.Error()}
	}
	var out Result
	if s.Provider != nil {
		out = s.Provider(ctx, lifecycle.Checkpoint(lifecycle.Opening, batch), r)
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
	successful := make([]lifecycle.Target, 0, len(out.Results))
	for _, item := range out.Results {
		target, ok := targets[item.WorkspaceID]
		if !ok || item.WorkspacePath != filepath.Join(r.Root, target.After) {
			return Result{Code: "internal_error", Message: "unexpected provider target"}
		}
		successful = append(successful, target)
		delete(targets, item.WorkspaceID)
	}
	if err := s.Advance(r.Root, out.Results); err != nil {
		return Result{Code: "workspace_state_update_failed", Message: fmt.Sprintf("advance workspace work_state: %v", err)}
	}
	if s.Record != nil {
		if _, err := s.Record(ctx, lifecycle.Checkpoint(lifecycle.OpenRecord, successful)); err != nil {
			return Result{Code: "workspace_state_commit_failed", Message: fmt.Sprintf("commit workspace open state: %v", err)}
		}
	}
	if s.Events != nil {
		for _, target := range successful {
			s.Events.Publish(ctx, lifecycle.Opened, target)
		}
	}
	return out
}
