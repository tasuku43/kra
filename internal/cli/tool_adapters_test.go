package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/tasuku43/kra/internal/testutil"
)

func TestDisabledTools(t *testing.T) {
	env := testutil.NewEnv(t)
	initAndConfigureRootRepo(t, env.Root)
	seedWorkspaceMeta(t, env.Root, "active", "W")
	var out, stderr bytes.Buffer
	c := New(&out, &stderr)
	c.bindTools(false)
	if c.tools.open != nil || c.tools.current != nil || c.tools.document != nil || c.tools.closed != nil || c.tools.log != nil || c.tools.todoReconciler() != nil {
		t.Fatal("disabled tool registered")
	}
	if code := c.runWSTaskSync([]string{"--id", "W", "--format", "json"}); code == exitOK {
		t.Fatal("disabled sync succeeded")
	}
	if code := c.runWSTaskList([]string{"--cmux-current", "--format", "json"}); code == exitOK {
		t.Fatal("disabled current succeeded")
	}
	c.bindTools(true)
	if c.tools.open == nil || c.tools.closed == nil {
		t.Fatal("failed to rebind")
	}
}

func TestAdapterCombinations(t *testing.T) {
	env := testutil.NewEnv(t)
	initAndConfigureRootRepo(t, env.Root)
	p := filepath.Join(env.Root, ".kra", "config.yaml")
	c := New(io.Discard, io.Discard)
	for _, enabled := range []bool{true, false} {
		for _, commit := range []bool{false, true} {
			data := fmt.Sprintf("adapters: {cmux: {enabled: %t}, git: {auto_commit: %t}}", enabled, commit)
			if err := os.WriteFile(p, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if code := c.Run([]string{"ws", "list"}); code != exitOK || c.skipSnapshots == commit || (c.tools.open != nil) != enabled {
				t.Fatal(data, code)
			}
		}
	}
	if err := os.WriteFile(p, []byte("adapters: {cmux: {wrong: true}}"), 0600); err != nil {
		t.Fatal(err)
	}
	if code := c.Run([]string{"ws", "create", "W", "--no-prompt"}); code == exitOK {
		t.Fatal("invalid config accepted")
	}
	if _, err := os.Stat(filepath.Join(env.Root, "workspaces", "W")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
