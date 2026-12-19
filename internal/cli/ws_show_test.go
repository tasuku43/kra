package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShowRecords(t *testing.T) {
	root := prepareCurrentRootForTest(t)
	seedWorkspaceMeta(t, root, "active", "A")
	seedWorkspaceMeta(t, root, "archived", "B")
	dir := filepath.Join(root, "archive", "B")
	for name, body := range map[string]string{"log.txt": "undated\n2024-01-31T23:59:59Z\tprivate body\n", "custom/project.xyz": "data", "repos/pkg/x": "code", ".env": "secret", "AGENTS.md": "test"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, ".env"), filepath.Join(dir, "secret-link")); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	run := func(args ...string) int {
		out.Reset()
		return New(&out, &stderr).Run(append([]string{"ws", "show", "--format", "json"}, args...))
	}
	if run("--all", "--since", "2024-01-31", "--until", "2024-01-31") != 0 || !json.Valid(out.Bytes()) {
		t.Fatal(out.String(), stderr.String())
	}
	for _, s := range []string{"archive/B", "custom/project.xyz", `"line":2`} {
		if !strings.Contains(out.String(), s) {
			t.Fatal(s, out.String())
		}
	}
	for _, s := range []string{"workspaces/A", "repos/pkg", "AGENTS.md", "private body", ".env", "secret-link"} {
		if strings.Contains(out.String(), s) {
			t.Fatal(s, out.String())
		}
	}
	if run("--id", "A") != 0 || !strings.Contains(out.String(), "workspaces/A") {
		t.Fatal(out.String())
	}
	for _, args := range [][]string{{"--id", ".."}, {"--all", "--id", "A"}, {"--id", "missing"}, {"--all", "--since", "2026-03-01", "--until", "2026-02-01"}} {
		if run(args...) == 0 || !json.Valid(out.Bytes()) {
			t.Fatal(args, out.String())
		}
	}
}

func TestShowRepeatedCloseRevisions(t *testing.T) {
	env, _ := prepareActiveWorkspaceForCloseTest(t)
	dirs, err := filepath.Glob(filepath.Join(env.Root, "workspaces/WS1/repos/*"))
	if err != nil || len(dirs) != 1 {
		t.Fatal(dirs, err)
	}
	head := strings.TrimSpace(mustGitOutput(t, dirs[0], "rev-parse", "HEAD"))
	for _, verb := range []string{"close", "reopen", "close", "show"} {
		var out, stderr bytes.Buffer
		args := []string{"ws", verb, "--id", "WS1"}
		if verb == "show" {
			args = append(args, "--format", "json")
		} else {
			args = append(args, "--no-commit")
		}
		if New(&out, &stderr).Run(args) != exitOK {
			t.Fatal(verb, out.String(), stderr.String())
		}
		if verb == "show" {
			for _, part := range []string{`"kind":"closed"`, `"head_commit":"` + head + `"`, `"base_commit":"` + head + `"`} {
				if strings.Count(out.String(), part) != 2 {
					t.Fatal(part, out.String())
				}
			}
		}
	}
}

func TestShowRejectsInvalidTimeAndPreservesJSON(t *testing.T) {
	root := prepareCurrentRootForTest(t)
	seedWorkspaceMeta(t, root, "active", "A")
	dir := seedWorkspaceMeta(t, root, "active", "BAD")
	if err := writeWorkspaceMetaFile(dir, newWorkspaceMetaFileForCreate("BAD", "", "", 1700000000000)); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if New(&out, &stderr).Run([]string{"ws", "show", "--unknown", "--format", "json"}) != exitUsage || !json.Valid(out.Bytes()) {
		t.Fatal(out.String())
	}
	out.Reset()
	if New(&out, &stderr).Run([]string{"ws", "show", "--all", "--format", "json"}) != exitOK || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), "invalid created_at") || !strings.Contains(out.String(), "workspaces/A") {
		t.Fatal(out.String())
	}
	if New(failedInventoryWriter{}, &stderr).Run([]string{"ws", "show", "--all", "--format", "json"}) != exitError {
		t.Fatal("ignored output error")
	}
}

type failedInventoryWriter struct{}

func (failedInventoryWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }
