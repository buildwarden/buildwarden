// Package console is what warden writes to the terminal, and its exit status.
package console

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"runtime"

	"github.com/fatih/color"

	"github.com/buildwarden/buildwarden/driver"
)

// Logger prints lines with warden's prefix.
type Logger struct {
	Out io.Writer
}

// Log prints warden's own lines, on stderr.
var Log = &Logger{Out: os.Stderr}

// Prefix begins each of warden's own lines.
var Prefix = color.New(color.FgCyan).Sprint("[warden]")

// Info prints one of warden's own lines, with its prefix.
func (l *Logger) Info(msg string) {
	fmt.Fprintf(l.Out, "%s %s\n", Prefix, msg)
}

func (l *Logger) Error(msg string) {
	fmt.Fprintf(l.Out, "%s %s\n", Prefix, color.RedString("ERROR: %s", msg))
}

// ErrorWithFix prints a failure with a known cause and the remedy for it.
// It is not a bug, so there is no issue link.
func (l *Logger) ErrorWithFix(err error, fix string) {
	l.Error(err.Error())
	if fix != "" {
		fmt.Fprintf(l.Out, "  To fix: %s\n", fix)
	}
}

// ErrorWithIssueLink prints an error with a link to file a GitHub issue.
func (l *Logger) ErrorWithIssueLink(err error) {
	l.Error(err.Error())

	title := url.QueryEscape(fmt.Sprintf("Bug: %s", err.Error()))
	body := url.QueryEscape(fmt.Sprintf(
		"## Environment\n- OS: %s/%s\n- Version: %s\n"+
			"\n## Error\n```\n%s\n```\n"+
			"\n## Steps to reproduce\n1. \n",
		runtime.GOOS, runtime.GOARCH, driver.WardenVersion, err.Error(),
	))
	link := fmt.Sprintf(
		bugURL+"?title=%s&body=%s", title, body)

	fmt.Fprintf(l.Out,
		"\n  If this is unexpected, please file a bug:\n  %s\n\n", link)
}

// LogError prints err as the end of a command, with its fix or where to report it.
func LogError(err error) {
	Log.ErrorWithIssueLink(err)
}

// SetColorMode applies [output] color and --color.
func SetColorMode(mode string) {
	switch mode {
	case "never":
		color.NoColor = true
	case "always":
		color.NoColor = false
	}
}

// bugURL is where a bug of warden is filed.
const bugURL = "https://github.com/buildwarden/buildwarden/issues/new"

// ExitStatusError ends warden with that exit code, the outcome already
// reported.
type ExitStatusError int

func (e ExitStatusError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// Exit codes for build outcomes the user caused rather than warden: a
// --timeout expiring (as timeout(1) reports it) and an interrupt (128+SIGINT).
const (
	ExitTimedOut    = 124
	ExitInterrupted = 130
)
