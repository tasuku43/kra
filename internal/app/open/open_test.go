package open

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tasuku43/kra/internal/app/lifecycle"
)

func TestOpen(t *testing.T) {
	var bus lifecycle.Bus
	calls := ""
	if err := bus.Subscribe(lifecycle.Opened, "test", func(_ context.Context, e lifecycle.Envelope) error { calls += e.WorkspaceID; return nil }); err != nil {
		t.Fatal(err)
	}
	s := Service{Events: &bus, ChangeDirectory: func(p string) error { calls += p; return nil }, Advance: func(_ string, _ []Item) error { calls += "+"; return nil }}
	r := Request{Targets: []Target{{WorkspaceID: "a", WorkspacePath: "workspaces/a"}}, Command: "private"}
	ctx := context.Background()
	if out := s.Run(ctx, r); calls != "workspaces/a+a" || strings.Contains(out.Fallback, r.Command) || !strings.Contains(out.Fallback, "skipped") {
		t.Fatal(calls, out)
	}
	r.Targets = append(r.Targets, Target{WorkspaceID: "b"})
	if out := s.Run(ctx, r); out.Code == "" || calls != "workspaces/a+a" {
		t.Fatal(calls, out)
	}
	var opened []lifecycle.Envelope
	s.Provider = func(_ context.Context, events []lifecycle.Envelope, _ Request) Result {
		opened = events
		if len(events) != 2 || events[0].OperationID == events[1].OperationID || events[1].Name != "workspace.opening" {
			t.Fatal(events)
		}
		return Result{Results: []Item{{WorkspaceID: "b", WorkspacePath: "workspaces/b"}}, Failures: []Failure{{WorkspaceID: "a"}}}
	}
	if out := s.Run(ctx, r); calls != "workspaces/a+a+b" || len(out.Failures) != 1 {
		t.Fatal(calls, out)
	}
	s.Record = func(_ context.Context, events []lifecycle.Envelope) (string, error) {
		if len(events) != 1 || events[0].OperationID != opened[1].OperationID || events[0].Name != "workspace.open.record" {
			t.Fatal(events)
		}
		return "", errors.New("failed")
	}
	if out := s.Run(ctx, r); calls != "workspaces/a+a+b+" || out.Code != "workspace_state_commit_failed" {
		t.Fatal(calls, out)
	}
}
