package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/tasuku43/kra/internal/app/records"
)

func (c *CLI) printWSShowUsage(w io.Writer) {
	fmt.Fprintln(w, `Usage:
  kra ws show (--id <id> | --all) [--since YYYY-MM-DD] [--until YYYY-MM-DD] [--format human|json]

List workspace files and dated activity across active and archived work.
Inclusive UTC dates select workspaces. Files can be undated or outside the period.
Inspect original files for context. Hidden files, symlinks, controls and repos are excluded.`)
}

func (c *CLI) runWSShow(args []string) int {
	const action = "ws.show"
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	id := flags.String("id", "", "")
	all := flags.Bool("all", false, "")
	since := flags.String("since", "", "")
	until := flags.String("until", "", "")
	format := flags.String("format", "human", "")
	err := flags.Parse(args)
	if err == flag.ErrHelp {
		c.printWSShowUsage(c.Out)
		return exitOK
	}
	invalid := func(msg string) int {
		if wantsJSONFormat(args) {
			_ = writeCLIJSON(c.Out, cliJSONResponse{Action: action, Error: &cliJSONError{Code: "invalid_argument", Message: msg}})
		} else {
			fmt.Fprintln(c.Err, msg)
			c.printWSShowUsage(c.Err)
		}
		return exitUsage
	}
	if err != nil {
		return invalid(err.Error())
	}
	if flags.NArg() != 0 || (*format != "human" && *format != "json") || *all == (*id != "") || (!*all && validateWorkspaceID(*id) != nil) {
		return invalid("choose --all or one valid --id and format human or json")
	}
	var p records.Period
	if *since != "" {
		p.Start, err = time.Parse(time.DateOnly, *since)
		if err != nil {
			return invalid(err.Error())
		}
	}
	if *until != "" {
		p.End, err = time.Parse(time.DateOnly, *until)
		if err != nil {
			return invalid(err.Error())
		}
		p.End = p.End.AddDate(0, 0, 1)
		if !p.Start.Before(p.End) {
			return invalid("--until precedes --since")
		}
	}
	root, code := c.resolveRootForRootCommand(*format, action)
	if code != exitOK {
		return code
	}
	items := []records.Inventory{}
	warnings := []string{}
	found := false
	for _, scope := range []string{"workspaces", "archive"} {
		base := filepath.Join(root, scope)
		info, err := os.Lstat(base)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !info.IsDir() {
			return c.writeRootRuntimeError(*format, action, "internal_error", "cannot inspect "+scope)
		}
		dirs, err := os.ReadDir(base)
		if err != nil {
			return c.writeRootRuntimeError(*format, action, "internal_error", err.Error())
		}
		for _, d := range dirs {
			if !d.IsDir() || (!*all && d.Name() != *id) {
				continue
			}
			found = true
			v, err := records.Inspect(root, scope, d.Name(), p)
			if err != nil {
				if !*all {
					return c.writeRootRuntimeError(*format, action, "internal_error", err.Error())
				}
				warnings = append(warnings, err.Error())
				continue
			}
			if len(v.Activity) > 0 || (*since == "" && *until == "") {
				items = append(items, v)
			}
		}
	}
	if !*all && !found {
		return c.writeRootRuntimeError(*format, action, "not_found", "workspace not found: "+*id)
	}
	if *format == "json" {
		if err := writeCLIJSON(c.Out, cliJSONResponse{OK: true, Action: action, Result: map[string]any{"items": items, "warnings": warnings}}); err != nil {
			fmt.Fprintln(c.Err, err)
			return exitError
		}
		return exitOK
	}
	for _, v := range items {
		fmt.Fprintf(c.Out, "%s  %s\n", v.Path, v.Title)
		if v.SourceURL != "" {
			fmt.Fprintln(c.Out, "  "+v.SourceURL)
		}
		for _, a := range v.Activity {
			ref := a.Path
			if a.Line > 0 {
				ref += fmt.Sprintf(":%d", a.Line)
			}
			fmt.Fprintf(c.Out, "  %s  %s  %s\n", a.At.Format(time.RFC3339), a.Kind, ref)
			for _, rev := range a.Revisions {
				fmt.Fprintf(c.Out, "    %s  %s", rev.Alias, rev.Branch)
				if rev.HeadCommit != "" {
					fmt.Fprintf(c.Out, "  head %s", rev.HeadCommit)
				}
				if rev.BaseCommit != "" {
					fmt.Fprintf(c.Out, "  base %s", rev.BaseCommit)
				}
				fmt.Fprintln(c.Out)
			}
		}
		for _, f := range v.Files {
			fmt.Fprintf(c.Out, "  %s  (%d bytes)\n", f.Path, f.Bytes)
		}
	}
	if len(items) == 0 {
		fmt.Fprintln(c.Out, "No matching workspaces.")
	}
	for _, w := range warnings {
		fmt.Fprintln(c.Err, "Warning:", w)
	}
	return exitOK
}
