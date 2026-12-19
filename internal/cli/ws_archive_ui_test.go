package cli

import (
	"github.com/tasuku43/kra/internal/app/wstask"
	"strings"
	"testing"
)

func TestArchiveTaskHints(t *testing.T) {
	blocked := []wstask.Item{{Status: wstask.StatusBlocked, Title: strings.Repeat("面接", 24)}}
	hint := taskStateHint(blocked, summarizeWSTaskItems(blocked), 36)
	if displayWidth(hint) > 36 || !strings.HasPrefix(hint, "Blocked: 面接") {
		t.Fatal(hint)
	}
	if !strings.Contains(taskStateHint(nil, wsTaskTUISummary{Total: 1, Done: 1}, 56), "completed") {
		t.Fatal("missing completion hint")
	}
}
