// Command driver-release is what every driver's release does the same way. A
// driver's repository runs it at its kit pin, as go tool driver-release, from
// its own release workflow:
//
//	driver-release check-tag <tag>
//	driver-release entry -name <name> -url <base> -o <dir>
//	    [-statement <json>] <file>
//	driver-release check <entry> <file>
//	driver-release licenses -o <file> [-first <file>] [-add <dir>]
//	    <package>...
//
// check-tag refuses a tag that releases nothing and prints the version of one
// that does. entry writes the registry entry of a driver's file, and check
// holds an entry to its file. licenses collects the licence texts of the
// packages a file is built from.
//
// It exits 0, 1 when something is refused, saying what was wanted, and 2 when
// it is called wrongly.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// usageError is a command line that is none of the program's.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

// command is one subcommand: its arguments as usage prints them, and what it
// does with them, writing its answer to stdout.
type command struct {
	name, args string
	run        func(args []string, stdout io.Writer) error
}

// commands are the program's, in the order usage lists them.
var commands = []command{
	{"check-tag", "<tag>", runCheckTag},
	{"entry", "-name <name> -url <base> -o <dir> [-statement <json>] <file>", runEntry},
	{"check", "<entry> <file>", runCheck},
	{"licenses", "-o <file> [-first <file>] [-add <dir>] <package>...", runLicenses},
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run is main with its streams, returning the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	err := dispatch(args, stdout)
	if err == nil {
		return 0
	}
	fmt.Fprintf(stderr, "driver-release: %v\n", err)
	var usage *usageError
	if !errors.As(err, &usage) {
		return 1
	}
	fmt.Fprintln(stderr, "usage:")
	for _, c := range commands {
		fmt.Fprintf(stderr, "  driver-release %s %s\n", c.name, c.args)
	}
	return 2
}

func dispatch(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		return &usageError{"no command"}
	}
	for _, c := range commands {
		if c.name == args[0] {
			if err := c.run(args[1:], stdout); err != nil {
				return fmt.Errorf("%s: %w", c.name, err)
			}
			return nil
		}
	}
	return &usageError{fmt.Sprintf("no command %q", args[0])}
}

// parse reads args with flags, which name required ones among theirs, and
// returns the arguments after them, of which there are least to most (no
// limit when most is 0).
func parse(flags *flag.FlagSet, args []string, least, most int,
	required ...string) ([]string, error) {
	flags.SetOutput(io.Discard) // run prints the error and the usage
	if err := flags.Parse(args); err != nil {
		return nil, &usageError{err.Error()}
	}
	for _, name := range required {
		if flags.Lookup(name).Value.String() == "" {
			return nil, &usageError{"-" + name + " is required"}
		}
	}
	rest := flags.Args()
	if len(rest) < least || most > 0 && len(rest) > most {
		return nil, &usageError{fmt.Sprintf("%d arguments: %s", len(rest),
			strings.Join(rest, " "))}
	}
	return rest, nil
}

// noFlags is the flags of a command that has none.
func noFlags() *flag.FlagSet { return flag.NewFlagSet("", flag.ContinueOnError) }
