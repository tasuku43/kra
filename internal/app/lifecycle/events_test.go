package lifecycle

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDispatch(t *testing.T) {
	ctx := context.Background()
	a, b := NewTarget("root", "id", "", "workspaces/id"), NewTarget("root", "id", "", "workspaces/id")
	if a.OperationID == b.OperationID {
		t.Fatal("reused operation")
	}
	var bus Bus
	bus.Publish(ctx, Created, a)
	calls := ""
	bus.Diagnostic = func(f Fact, id string, err error) { calls += "!" }
	observe := func(ctx context.Context, e Envelope) error {
		if _, ok := ctx.Deadline(); !ok || e.Target != a || e.Version != 1 || e.At.Location() != time.UTC || e.Name != string(Created) {
			t.Fatal(e)
		}
		calls += "a"
		e.Root = "changed"
		return errors.New("offline")
	}
	if bus.Subscribe(Created, "first", observe) != nil || bus.Subscribe(Created, "first", observe) == nil || bus.Subscribe(Created, "second", observe) != nil {
		t.Fatal("registration")
	}
	bus.Publish(ctx, Opened, b)
	bus.Publish(ctx, Created, a)
	if calls != "a!a!" {
		t.Fatal(calls)
	}
}
func TestHook(t *testing.T) {
	var h Hook[string, string]
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := NewTarget("root", "a", "", "")
	if v, err := h.Call(ctx, a, ""); err != nil || v != "" {
		t.Fatal(v, err)
	}
	run := func(_ context.Context, e Envelope, in string) (string, error) {
		if e.Name != string(Opening) || in != "private" {
			t.Fatal(e)
		}
		if e.WorkspaceID == "b" {
			return "", errors.New("failed target")
		}
		return e.OperationID, nil
	}
	if h.Register(Opening, run) != nil || h.Register(Opening, run) == nil {
		t.Fatal("conflict")
	}
	if _, err := h.Call(ctx, NewTarget("root", "b", "", ""), "private"); err == nil {
		t.Fatal("lost failure")
	}
	if v, err := h.Call(ctx, a, "private"); v != a.OperationID || err != nil {
		t.Fatal(v, err)
	}
	cancel()
	if _, err := h.Call(ctx, a, "private"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
