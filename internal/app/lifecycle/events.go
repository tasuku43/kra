// Package lifecycle coordinates synchronous application hooks and transient facts.
// Registration finishes before a command starts dispatching targets.
package lifecycle

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

type Fact string
type Phase string

const (
	Created       Fact = "workspace.created"
	Opened        Fact = "workspace.opened"
	Closed        Fact = "workspace.closed"
	Reopened      Fact = "workspace.reopened"
	Purged        Fact = "workspace.purged"
	Attached      Fact = "repository.attached"
	Detached      Fact = "repository.detached"
	Locked        Fact = "workspace.locked"
	Unlocked      Fact = "workspace.unlocked"
	Logged        Fact = "log.appended"
	InsightAdded  Fact = "insight.added"
	TaskCreated   Fact = "task.created"
	TaskCompleted Fact = "task.completed"

	CreateRecord Phase = "workspace.create.record"
	Opening      Phase = "workspace.opening"
	OpenRecord   Phase = "workspace.open.record"
	Closing      Phase = "workspace.closing"
	CloseRecord  Phase = "workspace.close.record"
	Reopening    Phase = "workspace.reopening"
	ReopenRecord Phase = "workspace.reopen.record"
	Purging      Phase = "workspace.purging"
	PurgeRecord  Phase = "workspace.purge.record"
	AttachRecord Phase = "repository.attach.record"
	DetachRecord Phase = "repository.detach.record"
	LockRecord   Phase = "workspace.lock.record"
	UnlockRecord Phase = "workspace.unlock.record"
)

// Target is copied by value. It deliberately has no generic payload or environment.
type Target struct {
	OperationID, Root, WorkspaceID string
	Before, After                  string
	TaskID, RepoAlias              string
}

func NewTarget(root, id, before, after string) Target {
	return Target{OperationID: NewOperationID(), Root: root, WorkspaceID: id, Before: before, After: after}
}

type Envelope struct {
	Target
	Version int
	Name    string
	At      time.Time
}

func (t Target) envelope(name string) Envelope {
	return Envelope{Target: t, Version: 1, Name: name, At: time.Now().UTC()}
}

type Observer func(context.Context, Envelope) error
type subscription struct {
	id   string
	call Observer
}
type Bus struct {
	observers  map[Fact][]subscription
	Diagnostic func(Fact, string, error)
}

func (b *Bus) Subscribe(f Fact, id string, call Observer) error {
	if call == nil || id == "" || f == "" {
		return fmt.Errorf("invalid lifecycle subscription")
	}
	if b.observers == nil {
		b.observers = make(map[Fact][]subscription)
	}
	for _, s := range b.observers[f] {
		if s.id == id {
			return fmt.Errorf("duplicate subscriber %q for %s", id, f)
		}
	}
	b.observers[f] = append(b.observers[f], subscription{id, call})
	return nil
}

func (b *Bus) Publish(ctx context.Context, f Fact, t Target) {
	b.PublishWith(ctx, f, t, nil)
}

// PublishWith gives one invocation-local observer private data via a closure.
// It receives the same immutable fact and deadline policy as other subscribers.
func (b *Bus) PublishWith(ctx context.Context, f Fact, t Target, private Observer) {
	e := t.envelope(string(f))
	observers := b.observers[f]
	if private != nil {
		observers = append(observers[:len(observers):len(observers)], subscription{"private", private})
	}
	for _, s := range observers {
		// Handlers must propagate the deadline to their IO. Never detach mutations.
		bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := s.call(bounded, e)
		cancel()
		if err != nil && b.Diagnostic != nil {
			b.Diagnostic(f, s.id, err)
		}
	}
}

// Hook has a single owner for private input and typed results. Multiple required
// phases are invoked in use-case order, stopping at the first error.
type Hook[Input, Result any] struct {
	phase Phase
	run   func(context.Context, Envelope, Input) (Result, error)
}

func (h *Hook[I, R]) Register(phase Phase, run func(context.Context, Envelope, I) (R, error)) error {
	if h.run != nil || run == nil || phase == "" {
		return fmt.Errorf("invalid or conflicting provider for %s", phase)
	}
	h.phase, h.run = phase, run
	return nil
}
func (h Hook[I, R]) Call(ctx context.Context, t Target, input I) (R, error) {
	var zero R
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if h.run == nil {
		return zero, nil
	}
	return h.run(ctx, t.envelope(string(h.phase)), input)
}

// NewOperationID returns a UUID suitable for both lifecycle and provider retries.
func NewOperationID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	v := hex.EncodeToString(b[:])
	return v[:8] + "-" + v[8:12] + "-" + v[12:16] + "-" + v[16:20] + "-" + v[20:]
}

// Checkpoint delivers a batch in request order without exposing private inputs
// to the metadata writer or leaking provider mutations back into the use case.
func Checkpoint(phase Phase, targets []Target) []Envelope {
	events := make([]Envelope, len(targets))
	for i, t := range targets {
		events[i] = t.envelope(string(phase))
	}
	return events
}
