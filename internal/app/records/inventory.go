package records

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tasuku43/kra/internal/app/workspacemeta"
)

type File struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}
type Activity struct {
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
	Path string    `json:"path"`
	Line int       `json:"line,omitempty"`
}
type Inventory struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	SourceURL string     `json:"source_url"`
	Path      string     `json:"path"`
	Files     []File     `json:"files"`
	Activity  []Activity `json:"activity"`
}
type Period struct{ Start, End time.Time }

func (p Period) Matches(t time.Time) bool {
	return !t.IsZero() && !t.Before(p.Start) && (p.End.IsZero() || t.Before(p.End))
}

func Files(dir string) ([]File, error) {
	files := []File{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || path == filepath.Join(dir, "repos") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || d.Name() == "AGENTS.md" || d.Name() == "CLAUDE.md" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files = append(files, File{filepath.ToSlash(rel), info.Size()})
		return nil
	})
	return files, err
}

func Inspect(root, scope, id string, p Period) (Inventory, error) {
	rel := filepath.Join(scope, id)
	dir := filepath.Join(root, rel)
	v := Inventory{ID: id, Path: filepath.ToSlash(rel), Activity: []Activity{}}
	for _, name := range []string{filepath.Join(root, scope), dir, filepath.Join(dir, workspacemeta.FileName)} {
		info, err := os.Lstat(name)
		if err != nil {
			return v, err
		}
		if info.Mode()&os.ModeSymlink != 0 || (!info.IsDir() && !info.Mode().IsRegular()) {
			return v, fmt.Errorf("unsupported workspace path: %s", name)
		}
	}
	meta, err := workspacemeta.Load(dir)
	if err != nil {
		return v, err
	}
	if meta.Workspace.ID != id {
		return v, fmt.Errorf("workspace ID mismatch: %s", rel)
	}
	v.Title = meta.Workspace.Title
	v.SourceURL = meta.Workspace.SourceURL
	add := func(kind string, t time.Time, path string, line int) {
		if p.Matches(t) {
			v.Activity = append(v.Activity, Activity{kind, t.UTC(), path, line})
		}
	}
	if meta.Workspace.CreatedAt > 0 {
		add("created", time.Unix(meta.Workspace.CreatedAt, 0), workspacemeta.FileName, 0)
	}
	v.Files, err = Files(dir)
	if err != nil {
		return v, err
	}
	for _, file := range v.Files {
		if strings.HasPrefix(file.Path, "worklog/insights/") && strings.HasSuffix(file.Path, ".md") {
			name := filepath.Base(file.Path)
			if len(name) > 15 && name[15] == '-' {
				if t, err := time.Parse("20060102-150405", name[:15]); err == nil {
					add("insight", t, file.Path, 0)
				}
			}
		}
		if file.Path != "log.txt" {
			continue
		}
		f, err := os.Open(filepath.Join(dir, file.Path))
		if err != nil {
			return v, err
		}
		defer f.Close()
		r := bufio.NewReader(f)
		for n := 1; ; n++ {
			line, err := r.ReadString('\n')
			if stamp, _, ok := strings.Cut(line, "\t"); ok {
				if t, e := time.Parse(time.RFC3339, stamp); e == nil {
					add("logged", t, file.Path, n)
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return v, err
			}
		}
	}
	return v, nil
}
