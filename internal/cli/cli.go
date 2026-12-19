package cli

import (
	"bufio"

	"fmt"
	"io"
	"os"
	"strings"

	"github.com/tasuku43/kra/internal/app/lifecycle"
)

const (
	exitOK             = 0
	exitNotImplemented = 1
	exitUsage          = 2
	exitError          = 3
)

type CLI struct {
	tools           toolAdapters
	skipSnapshots   bool
	snapshotImports bool
	events          lifecycle.Bus
	In              io.Reader
	Out             io.Writer
	Err             io.Writer
	Version         string
	Commit          string
	Date            string

	inReader *bufio.Reader
	Debug    bool

	debugSession debugSession
}

func New(out io.Writer, err io.Writer) *CLI {
	c := &CLI{

		In:      os.Stdin,
		Out:     out,
		Err:     err,
		Version: "dev",
	}
	c.events.Diagnostic = func(f lifecycle.Fact, id string, _ error) { c.debugf("observer failed event=%s subscriber=%s", f, id) }
	c.bindTools(true)
	return c
}

func (c *CLI) Run(args []string) int {
	c.inReader = bufio.NewReader(c.In)
	c.Debug = false
	var versionFlag bool
	args, versionFlag = c.consumeGlobalFlags(args)
	defer c.closeDebugLog()

	if versionFlag {
		fmt.Fprintln(c.Out, c.versionLine())
		return exitOK
	}

	if len(args) == 0 {
		c.printRootUsage(c.Err)
		return exitUsage
	}
	if err := c.configureAdapters(args); err != nil {
		if wantsJSONFormat(args) {
			action := args[0]
			if len(args) > 1 && !strings.HasPrefix(args[1], "-") {
				action += "." + args[1]
			}
			_ = writeCLIJSON(c.Out, cliJSONResponse{Action: action, Error: &cliJSONError{Code: "invalid_config", Message: err.Error()}})
		} else {
			fmt.Fprintf(c.Err, "load config: %v\n", err)
		}
		return exitError
	}
	if shouldBootstrapGlobalConfig(args) {
		if err := ensureGlobalConfigScaffold(); err != nil {
			fmt.Fprintf(c.Err, "initialize global config: %v\n", err)
			return exitError
		}
	}

	switch args[0] {
	case "-h", "--help", "help":
		if args[0] == "help" {
			return c.runHelp(args[1:])
		}
		c.printRootUsage(c.Out)
		return exitOK
	case "version":
		fmt.Fprintln(c.Out, c.versionLine())
		return exitOK
	case "init":
		return c.runInit(args[1:])
	case "context":
		return c.runContext(args[1:])
	case "root":
		return c.runRoot(args[1:])
	case "task":
		return c.runTask(args[1:])
	case "repo":
		return c.runRepo(args[1:])
	case "template":
		return c.runTemplate(args[1:])
	case "shell":
		return c.runShell(args[1:])
	case "agent":
		return c.runAgent(args[1:])
	case "ws":
		return c.runWS(args[1:])
	case "doctor":
		return c.runDoctor(args[1:])
	default:
		fmt.Fprintf(c.Err, "unknown command: %q\n", args[0])
		c.printRootUsage(c.Err)
		return exitUsage
	}
}

func (c *CLI) runWS(args []string) int {
	if len(args) == 0 {
		return c.runWSLauncher(nil)
	}

	if strings.HasPrefix(args[0], "-") {
		hasMultiSelect := false
		for _, arg := range args {
			v := strings.TrimSpace(arg)
			if v == "--multi-select" {
				hasMultiSelect = true
			}
		}
		if hasMultiSelect {
			return c.runWSSelectMulti(args)
		}
		switch args[0] {
		case "-h", "--help", "help":
			c.printWSUsage(c.Out)
			return exitOK
		default:
			return c.runWSLauncher(args)
		}
	}

	switch args[0] {
	case "-h", "--help", "help":
		c.printWSUsage(c.Out)
		return exitOK
	case "create":
		return c.runWSCreate(args[1:])
	case "import":
		return c.runWSImport(args[1:])
	case "show":
		return c.runWSShow(args[1:])
	case "list":
		return c.runWSList(args[1:])
	case "ls":
		return c.runWSList(args[1:])
	case "dashboard":
		return c.runWSDashboard(args[1:])
	case "doc":
		return c.runWSDoc(args[1:])
	case "task":
		return c.runWSTask(args[1:])
	case "status":
		return c.runWSStatus(args[1:])
	case "log":
		return c.runWSLog(args[1:])
	case "insight":
		if !c.isExperimentEnabled(experimentInsightCapture) {
			fmt.Fprintf(c.Err, "ws insight is experimental (set %s=%s)\n", experimentsEnvKey, experimentInsightCapture)
			return exitUsage
		}
		return c.runWSInsight(args[1:])
	case "open":
		return c.runWSOpen(args[1:])
	case "add-repo", "remove-repo", "close", "reopen", "purge", "lock", "unlock":
		return c.runWSActionSubcommand(args[0], args[1:])
	default:
		fmt.Fprintf(c.Err, "unknown command: %q\n", strings.Join(append([]string{"ws"}, args[0]), " "))
		c.printWSUsage(c.Err)
		return exitUsage
	}
}

func (c *CLI) notImplemented(name string) int {
	fmt.Fprintf(c.Err, "not implemented: %s\n", name)
	return exitNotImplemented
}

func (c *CLI) versionLine() string {
	version := strings.TrimSpace(c.Version)
	if version == "" {
		version = "dev"
	}
	parts := []string{version}
	if commit := strings.TrimSpace(c.Commit); commit != "" {
		parts = append(parts, commit)
	}
	if date := strings.TrimSpace(c.Date); date != "" {
		parts = append(parts, date)
	}
	return strings.Join(parts, " ")
}

func (c *CLI) consumeGlobalFlags(args []string) ([]string, bool) {
	filtered := make([]string, 0, len(args))
	versionFlag := false
	for _, arg := range args {
		switch arg {
		case "--debug":
			c.Debug = true
		case "--version":
			versionFlag = true
		default:
			filtered = append(filtered, arg)
		}
	}
	return filtered, versionFlag
}
