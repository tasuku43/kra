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
	r := Request{Targets: []Target{{WorkspaceID: "a", WorkspacePath: "dir"}}, Command: "private"}
	ctx := context.Background()
	if out := s.Run(ctx, r); calls != "dir+a" || strings.Contains(out.Fallback, r.Command) || !strings.Contains(out.Fallback, "skipped") {
		t.Fatal(calls, out)
	}
	r.Targets = append(r.Targets, Target{WorkspaceID: "b"})
	if out := s.Run(ctx, r); out.Code == "" || calls != "dir+a" {
		t.Fatal(calls, out)
	}
	s.Provider = func(context.Context, Request) Result {
		return Result{Results: []Item{{WorkspaceID: "b"}}, Failures: []Failure{{WorkspaceID: "a"}}}
	}
	if out := s.Run(ctx, r); calls != "dir+a+b" || len(out.Failures) != 1 {
		t.Fatal(calls, out)
	}
	s.Record = func(context.Context, string, []Item) (string, error) { return "", errors.New("failed") }
	if out := s.Run(ctx, r); calls != "dir+a+b+" || out.Code != "workspace_state_commit_failed" {
		t.Fatal(calls, out)
	}
}
