package main

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestParseFlags: a flag is read wherever it stands among a command's words;
// a command that takes no words refuses the first; everything after "--" is a
// word.
func TestParseFlags(t *testing.T) {
	for _, c := range []struct {
		name    string
		args    []string
		words   bool
		rest    []string
		m       string
		urgent  bool
		refused bool
	}{
		{name: "flags only", args: []string{"-m", "x", "-urgent"}, m: "x", urgent: true},
		{name: "none", args: nil},
		{name: "a flag after a word", args: []string{"-m", "x", "queue/", "-urgent", "b"},
			words: true, rest: []string{"queue/", "b"}, m: "x", urgent: true},
		{name: "words first", args: []string{"a", "b", "-m", "x"}, words: true,
			rest: []string{"a", "b"}, m: "x"},
		{name: "after --", args: []string{"-m", "x", "--", "-urgent", "b"}, words: true,
			rest: []string{"-urgent", "b"}, m: "x"},
		{name: "an unquoted value", args: []string{"-m", "two", "words", "-urgent"},
			refused: true},
		{name: "a trailing word", args: []string{"-urgent", "x"}, refused: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs := flag.NewFlagSet("cmd", flag.ContinueOnError)
			m := fs.String("m", "", "")
			urgent := fs.Bool("urgent", false, "")
			rest, err := parseFlags(fs, c.args, c.words)
			if (err != nil) != c.refused {
				t.Fatalf("err = %v, refused want %v", err, c.refused)
			}
			if c.refused {
				return
			}
			if !slices.Equal(rest, c.rest) || *m != c.m || *urgent != c.urgent {
				t.Fatalf("rest %q, -m %q, -urgent %v", rest, *m, *urgent)
			}
		})
	}
}

// TestStrayWordRefused: a word that is not a flag fails the command, and
// nothing is written, where the flags after it used to be dropped silently:
// here the hold of an item whose -title was not quoted.
func TestStrayWordRefused(t *testing.T) {
	dir := stateDir(t, "")
	refused(t, dir, `"item" is not a flag`, "new", "-worker", "human/jeff",
		"-feature", "a", "-title", "The", "item", "-priority", "1",
		"-hold", "not a program item", "-resumes", "program-end")
	if _, err := os.Stat(filepath.Join(dir, "queue", "a.yaml")); !os.IsNotExist(err) {
		t.Fatalf("the refused wf new wrote the item: %v", err)
	}
	refused(t, dir, `"extra" is not a flag`, "status", "extra")
	for _, cmd := range []string{"rules", "main"} {
		err := run(cmd, []string{"-state", dir, "extra"}, now)
		if cmd == "main" {
			err = run(cmd, []string{"-state", dir, "-sha", "abc", "extra"}, now)
		}
		if err == nil || !strings.Contains(err.Error(), "is not a flag") {
			t.Fatalf("wf %s with a stray word: %v", cmd, err)
		}
	}
}
