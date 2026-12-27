package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// inModules makes a module example.com/app in a scratch directory and the
// working one. It is built from example.com/dep and, on Windows alone, from
// example.com/win, whose one package is below its root; files are added to
// them or, when empty, left out.
func inModules(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	all := map[string]string{
		"app/go.mod": "module example.com/app\n\ngo 1.26\n\n" +
			"require example.com/dep v1.0.0\nrequire example.com/win v2.0.0+incompatible\n\n" +
			"replace example.com/dep => ../dep\nreplace example.com/win => ../win\n",
		"app/main.go":        "package main\n\nimport _ \"example.com/dep\"\n\nfunc main() {}\n",
		"app/win_windows.go": "package main\n\nimport _ \"example.com/win/sub/deep\"\n",
		"app/LICENSE":        "the app's licence\n",
		"dep/go.mod":         "module example.com/dep\n\ngo 1.26\n",
		"dep/dep.go":         "package dep\n",
		"dep/license.go":     "package dep\n",
		"dep/COPYING.md":     "the dep's licence\n",
		"dep/NOTICE":         "the dep's notice\n",
		"dep/unused/LICENSE": "of a package not built\n",
		"dep/unused/u.go":    "package unused\n",
		"win/go.mod":         "module example.com/win\n\ngo 1.26\n",
		"win/Licence.txt":    "win's licence\n",
		"win/sub/COPYRIGHT":  "of code win took\n",
		"win/sub/deep/d.go":  "package deep\n",
	}
	for name, data := range files {
		all[name] = data
	}
	for name, data := range all {
		if data == "" {
			continue
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(dir, "app"))
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOWORK", "off")
}

// The text begins with -first's, then has Go's licence, every module's that
// is built from on some platform a driver is released for, with those kept
// beside the packages used, and -add's files. A module's unused package and a
// Go file named license add nothing.
func TestLicenses(t *testing.T) {
	inModules(t, map[string]string{
		"app/offer.txt":          "The offer.\n\n",
		"app/add/musl-COPYRIGHT": "musl's\n"})
	code, _, errs := call("licenses", "-o", "out.txt", "-first", "offer.txt", "-add", "add", ".")
	if code != 0 {
		t.Fatalf("exit %d %s", code, errs)
	}
	data, err := os.ReadFile("out.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	if !strings.HasPrefix(got, "The offer.\n\n==== Go ") ||
		!strings.Contains(got, "The Go Authors") {
		t.Errorf("the file begins\n%.200s\nwant the offer, then Go's licence", got)
	}
	_, modules, _ := strings.Cut(got, "==== example.com")
	want := `/app: LICENSE ====

the app's licence

==== example.com/dep v1.0.0: COPYING.md ====

the dep's licence

==== example.com/dep v1.0.0: NOTICE ====

the dep's notice

==== example.com/win v2.0.0+incompatible: Licence.txt ====

win's licence

==== example.com/win v2.0.0+incompatible: sub/COPYRIGHT ====

of code win took

==== musl-COPYRIGHT ====

musl's
`
	if modules != want {
		t.Errorf("after Go's licence:\n%s\nwant\n%s", modules, want)
	}
}

// A module with no licence file at its root is refused by name, though one
// is below it, and nothing is written.
func TestLicensesRefusesAModuleWithNone(t *testing.T) {
	inModules(t, map[string]string{"win/Licence.txt": ""})
	refused(t, "at the root of example.com/win v2.0.0+incompatible", "licenses", "-o",
		"out.txt", ".")
	if _, err := os.Stat("out.txt"); err == nil {
		t.Error("a refused run wrote its file")
	}
}

// A directory of texts to add that has none, as when a release's download
// found nothing, is refused.
func TestLicensesRefusesNothingToAdd(t *testing.T) {
	inModules(t, nil)
	refused(t, "has no licence text to add", "licenses", "-o", "out.txt", "-add", t.TempDir(), ".")
}
