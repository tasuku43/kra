package cli

import (
	"bytes"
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
