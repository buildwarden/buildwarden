package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// releasePlatforms are what a driver, or a guest's program inside one, is
// released for: licenses covers the modules of each, whichever of them a
// release has.
var releasePlatforms = []string{"darwin/amd64", "darwin/arm64", "linux/amd64",
	"linux/arm64", "windows/amd64", "windows/arm64"}

// licenseForm is the name of a file that holds a licence, a copyright or a
// notice; not of a Go file, as license.go.
var licenseForm = regexp.MustCompile(
	`(?i)^(licen[cs]es?|copying|copyright|notice)([-._].*)?$`)

// text is one file of the output, under the title that says whose it is.
type text struct{ title, path string }

// runLicenses writes the licence texts of what packages are built from: Go
// itself, whose runtime and library every program holds, and their modules.
func runLicenses(args []string, stdout io.Writer) error {
	flags := noFlags()
	out := flags.String("o", "", "the file to write")
	first := flags.String("first", "", "a file whose text comes first")
	add := flags.String("add", "", "a directory of further licence texts")
	packages, err := parse(flags, args, 1, 0, "o")
	if err != nil {
		return err
	}
	texts, err := goTexts()
	if err != nil {
		return err
	}
	modules, err := moduleTexts(packages)
	if err != nil {
		return err
	}
	texts = append(texts, modules...)
	if *add != "" {
		added, err := addedTexts(*add)
		if err != nil {
			return err
		}
		texts = append(texts, added...)
	}
	var b bytes.Buffer
	if *first != "" {
		data, err := os.ReadFile(*first)
		if err != nil {
			return err
		}
		b.Write(bytes.TrimRight(data, "\n"))
		b.WriteString("\n\n")
	}
	for _, t := range texts {
		data, err := os.ReadFile(t.path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "==== %s ====\n\n%s\n\n", t.title, bytes.Trim(data, "\n"))
	}
	if err := os.WriteFile(*out, append(bytes.TrimRight(b.Bytes(), "\n"), '\n'),
		0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %d licence texts\n", *out, len(texts))
	return nil
}

func goTexts() ([]text, error) {
	out, err := goCommand("", "env", "GOROOT", "GOVERSION")
	if err != nil {
		return nil, err
	}
	root, version, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	names, err := licensesIn(strings.TrimSpace(root))
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("the Go at %s has no licence file: install it from go.dev",
			root)
	}
	return titled("Go "+strings.TrimPrefix(version, "go"), root, "", names), nil
}

// listed is what licenses reads of a package go list prints.
type listed struct {
	Dir    string
	Module *struct{ Path, Version, Dir string }
}

// module is one that packages are built from: its root, and the directories
// below it down to each package used.
type module struct {
	title, root string
	below       []string
}

// modulesOf are the modules packages are built from on any release platform,
// by title.
func modulesOf(packages []string) ([]*module, error) {
	byRoot := map[string]*module{}
	for _, platform := range releasePlatforms {
		out, err := goCommand(platform, append([]string{"list", "-deps",
			"-json=Dir,Module", "--"}, packages...)...)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(out))
		for {
			var p listed
			if err := dec.Decode(&p); errors.Is(err, io.EOF) {
				break
			} else if err != nil {
				return nil, fmt.Errorf("reading go list: %w", err)
			}
			if p.Module == nil { // Go's library, whose text is Go's
				continue
			}
			m := byRoot[p.Module.Dir]
			if m == nil {
				title := strings.TrimSpace(p.Module.Path + " " + p.Module.Version)
				m = &module{title: title, root: p.Module.Dir}
				byRoot[m.root] = m
			}
			m.use(p.Dir)
		}
	}
	return slices.SortedFunc(maps.Values(byRoot), func(a, b *module) int {
		return strings.Compare(a.title, b.title)
	}), nil
}

// use adds the directory of a package used, and those between it and the
// module's root.
func (m *module) use(dir string) {
	for ; len(dir) > len(m.root); dir = filepath.Dir(dir) {
		if !slices.Contains(m.below, dir) {
			m.below = append(m.below, dir)
		}
	}
}

// moduleTexts are the licence files of each module packages are built from:
// those at its root, which it must have one of, and those between there and a
// package used, as a module keeps beside code it took from another project.
func moduleTexts(packages []string) ([]text, error) {
	modules, err := modulesOf(packages)
	if err != nil {
		return nil, err
	}
	var texts []text
	var missing []string
	for _, m := range modules {
		names, err := licensesIn(m.root)
		if err != nil {
			return nil, err
		}
		if len(names) == 0 {
			missing = append(missing, m.title)
		}
		texts = append(texts, titled(m.title, m.root, "", names)...)
		slices.Sort(m.below)
		for _, d := range m.below {
			names, err := licensesIn(d)
			if err != nil {
				return nil, err
			}
			below := filepath.ToSlash(strings.TrimPrefix(d, m.root))[1:] + "/"
			texts = append(texts, titled(m.title, d, below, names)...)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("no licence, copyright or notice file at the root of %s: "+
			"a file that holds it cannot be released without its terms",
			strings.Join(missing, ", "))
	}
	return texts, nil
}

// addedTexts are every file of dir, by name.
func addedTexts(dir string) ([]text, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("%s has no licence text to add", dir)
	}
	var texts []text
	for _, e := range entries {
		texts = append(texts, text{e.Name(), filepath.Join(dir, e.Name())})
	}
	return texts, nil
}

func titled(whose, dir, below string, names []string) []text {
	var texts []text
	for _, n := range names {
		texts = append(texts, text{whose + ": " + below + n, filepath.Join(dir, n)})
	}
	return texts
}

// licensesIn are the names of the licence files in dir itself.
func licensesIn(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && licenseForm.MatchString(e.Name()) &&
			filepath.Ext(e.Name()) != ".go" {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// goCommand runs go in the working directory for platform, or for this host
// when it is empty, without cgo, as a release compiles.
func goCommand(platform string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	if platform != "" {
		goos, goarch, _ := strings.Cut(platform, "/")
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w %s", args[0], err,
			strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
