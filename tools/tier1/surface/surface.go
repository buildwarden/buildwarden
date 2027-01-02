// Package surface extracts warden's user-facing surface, cobra flag names and
// toml config keys, from Go source at two revisions, and checks it against
// the reference docs (UX-01, ORCH-03) and for silent removals (UX-03).
//
// The bundled drivers declare their flags and keys as drivercmd.Setting
// literals in their own packages, so the surface also holds what those
// declare: a Setting's Flag is a flag, and its Key is a key by the last
// element of its path, which is the identity a toml tag gives. Its Common,
// a common key the driver honours, is a key by its name. Each of its Aliases,
// a key's old names, is a key the same way, so a key moved with its old name
// kept is not removed.
package surface

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/buildwarden/buildwarden/tools/tier1/diff"
	"github.com/buildwarden/buildwarden/tools/tier1/report"
)

// Name is one surface element. Kind is "flag" or "key".
type Name struct {
	Kind, Name, File string
	Line             int
}

func (n Name) id() string { return n.Kind + " " + n.Name }

// Surface is the set of names at one revision, plus every string literal in
// the same files: a removed name that still appears as a literal is taken to
// have an alias or a deprecation entry.
type Surface struct {
	Names    map[string]Name
	Literals map[string]bool
}

// driverRoot is the directory of the bundled drivers, whose Setting
// literals are read in it and in each directory directly under it.
const driverRoot = "driver/"

// anyDepth is the depth of a directory read whole.
const anyDepth = -1

// Extract parses files (path to source) without type-checking: their flag
// calls, toml tags and string literals, and their drivercmd.Setting
// literals.
func Extract(files map[string]string) (*Surface, error) {
	return extract(files, true)
}

// extract is Extract; with all false it reads the Setting literals only.
func extract(files map[string]string, all bool) (*Surface, error) {
	s := &Surface{Names: map[string]Name{}, Literals: map[string]bool{}}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, p, files[p], parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("surface: %w", err)
		}
		s.settings(fset, p, f)
		if all {
			s.file(fset, p, f)
		}
	}
	return s, nil
}

// settings adds the flags and keys of f's drivercmd.Setting literals,
// the elements of a []drivercmd.Setting whose type is elided included.
func (s *Surface) settings(fset *token.FileSet, path string, f *ast.File) {
	inKit := f.Name.Name == "drivercmd"
	ast.Inspect(f, func(n ast.Node) bool {
		cl, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if isSetting(cl.Type, inKit) {
			s.setting(fset, path, cl)
			return true
		}
		arr, ok := cl.Type.(*ast.ArrayType)
		if !ok || !isSetting(arr.Elt, inKit) {
			return true
		}
		for _, e := range cl.Elts {
			if el, ok := e.(*ast.CompositeLit); ok && el.Type == nil {
				s.setting(fset, path, el)
			}
		}
		return true
	})
}

// isSetting reports whether e names drivercmd.Setting: as a selector, or as
// Setting inside package drivercmd.
func isSetting(e ast.Expr, inKit bool) bool {
	switch t := e.(type) {
	case *ast.SelectorExpr:
		x, ok := t.X.(*ast.Ident)
		return ok && x.Name == "drivercmd" && t.Sel.Name == "Setting"
	case *ast.Ident:
		return inKit && t.Name == "Setting"
	}
	return false
}

// setting adds the flag and key one Setting literal declares.
func (s *Surface) setting(fset *token.FileSet, path string, cl *ast.CompositeLit) {
	line := fset.Position(cl.Pos()).Line
	for _, e := range cl.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		field, ok := kv.Key.(*ast.Ident)
		if !ok {
			continue
		}
		if field.Name == "Aliases" {
			s.aliases(path, line, kv.Value)
			continue
		}
		v, ok := stringLit(kv.Value)
		if !ok || v == "" {
			continue
		}
		switch field.Name {
		case "Flag":
			s.add("flag", v, path, line)
		case "Key":
			s.add("key", lastElement(v), path, line)
		case "Common":
			s.add("key", v, path, line)
		}
	}
}

// aliases adds each string of a Setting's Aliases as a key, by the last
// element of its path.
func (s *Surface) aliases(path string, line int, e ast.Expr) {
	cl, ok := e.(*ast.CompositeLit)
	if !ok {
		return
	}
	for _, el := range cl.Elts {
		if v, ok := stringLit(el); ok && v != "" {
			s.add("key", lastElement(v), path, line)
		}
	}
}

// stringLit is e's value when e is a string literal.
func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	v, err := strconv.Unquote(lit.Value)
	return v, err == nil
}

// lastElement is the last element of a dotted key path.
func lastElement(key string) string {
	return key[strings.LastIndex(key, ".")+1:]
}

func (s *Surface) add(kind, name, file string, line int) {
	n := Name{Kind: kind, Name: name, File: file, Line: line}
	if _, dup := s.Names[n.id()]; !dup {
		s.Names[n.id()] = n
	}
}

func (s *Surface) file(fset *token.FileSet, path string, f *ast.File) {
	flagSets := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == len(as.Rhs) {
			for i, rhs := range as.Rhs {
				if id, ok := as.Lhs[i].(*ast.Ident); ok && isFlagSet(rhs, nil) {
					flagSets[id.Name] = true
				}
			}
		}
		return true
	})
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			v, err := strconv.Unquote(x.Value)
			if err == nil && x.Kind == token.STRING {
				s.Literals[v] = true
			}
		case *ast.CallExpr:
			if name, ok := flagName(x, flagSets); ok {
				s.add("flag", name, path, fset.Position(x.Pos()).Line)
			}
		case *ast.Field:
			if key := tomlKey(x); key != "" {
				s.add("key", key, path, fset.Position(x.Pos()).Line)
			}
		}
		return true
	})
}

// isFlagSet reports whether e is X.Flags(), X.PersistentFlags(), or an
// identifier assigned from one.
func isFlagSet(e ast.Expr, sets map[string]bool) bool {
	switch x := e.(type) {
	case *ast.Ident:
		return sets[x.Name]
	case *ast.CallExpr:
		sel, ok := x.Fun.(*ast.SelectorExpr)
		return ok && (sel.Sel.Name == "Flags" || sel.Sel.Name == "PersistentFlags")
	}
	return false
}

// notDefiners are pflag.FlagSet methods that take a flag name but do not
// define a flag.
var notDefiners = []string{"Mark", "Set", "Lookup", "Parse", "Add", "Visit", "Changed",
	"Get", "Has", "Arg", "Init", "Print", "Sort", "Shorthand"}

func flagName(call *ast.CallExpr, sets map[string]bool) (string, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !isFlagSet(sel.X, sets) {
		return "", false
	}
	for _, p := range notDefiners {
		if strings.HasPrefix(sel.Sel.Name, p) {
			return "", false
		}
	}
	for _, a := range call.Args {
		if lit, ok := a.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			v, err := strconv.Unquote(lit.Value)
			return v, err == nil
		}
	}
	return "", false
}

func tomlKey(f *ast.Field) string {
	if f.Tag == nil {
		return ""
	}
	tag, err := strconv.Unquote(f.Tag.Value)
	if err != nil {
		return ""
	}
	key, _, _ := strings.Cut(reflect.StructTag(tag).Get("toml"), ",")
	if key == "-" {
		return ""
	}
	return key
}

// Check compares the surface in the non-test Go files under dirs, and the
// Setting literals of the non-test Go files of driver/ and of each directory
// directly under it, at the diff's base and HEAD. It runs when the diff touches
// one of dirs or driver/. sev gives each rule's severity.
func Check(d *diff.Diff, dirs []string, docs []string,
	sev func(string) report.Severity) ([]report.Finding, error) {
	if !touched(d, driverRoot) &&
		!slices.ContainsFunc(dirs, func(dir string) bool { return touched(d, dir) }) {
		return nil, nil
	}
	base, err := loadAll(d, d.Base, dirs)
	if err != nil {
		return nil, err
	}
	head, err := loadAll(d, d.Head, dirs)
	if err != nil {
		return nil, err
	}
	var added, removed []Name
	for id, n := range head.Names {
		if _, ok := base.Names[id]; !ok {
			added = append(added, n)
		}
	}
	for id, n := range base.Names {
		if _, ok := head.Names[id]; !ok {
			removed = append(removed, n)
		}
	}
	sortNames(added)
	sortNames(removed)
	out := docsFinding(d, docs, added, removed, sev)
	for _, n := range removed {
		if !head.Literals[n.Name] {
			msg := fmt.Sprintf("%s %q was removed with no alias or deprecation; "+
				"keep it, marked deprecated, for a documented window",
				n.Kind, n.Name)
			out = append(out, report.Finding{Rule: "UX-03", Severity: sev("UX-03"),
				File: n.File, Check: "surface-removed", Message: msg})
		}
	}
	return out, nil
}

func docsFinding(d *diff.Diff, docs []string, added, removed []Name,
	sev func(string) report.Severity) []report.Finding {
	if len(added)+len(removed) == 0 {
		return nil
	}
	for _, doc := range docs {
		if d.Touched(doc) {
			return nil
		}
	}
	var names []string
	for _, n := range added {
		names = append(names, "+"+n.id())
	}
	for _, n := range removed {
		names = append(names, "-"+n.id())
	}
	first := append(added, removed...)[0]
	msg := fmt.Sprintf("the surface changed (%s) and neither %s changed",
		strings.Join(names, ", "), strings.Join(docs, " nor "))
	return []report.Finding{{Rule: "UX-01", Severity: sev("UX-01"), File: first.File,
		Check: "surface-docs", Message: msg}}
}

func sortNames(ns []Name) {
	sort.Slice(ns, func(i, j int) bool { return ns[i].id() < ns[j].id() })
}

func touched(d *diff.Diff, dir string) bool {
	for _, f := range d.Files {
		if strings.HasPrefix(f.Path, dir) || strings.HasPrefix(f.Old, dir) {
			return true
		}
	}
	return false
}

// loadAll is the surface of dirs at rev with the drivers' Setting literals added;
// the literals that stand for an alias are those of dirs alone.
func loadAll(d *diff.Diff, rev string, dirs []string) (*Surface, error) {
	files := map[string]string{}
	for _, dir := range dirs {
		maps.Copy(files, sources(d, rev, dir, anyDepth))
	}
	s, err := extract(files, true)
	if err != nil {
		return nil, err
	}
	drivers, err := extract(sources(d, rev, driverRoot, 1), false)
	if err != nil {
		return nil, err
	}
	for id, n := range drivers.Names {
		if _, dup := s.Names[id]; !dup {
			s.Names[id] = n
		}
	}
	return s, nil
}

// sources are the non-test Go files at rev in dir and in its directories
// down to depth below it, or in all of them for anyDepth.
func sources(d *diff.Diff, rev, dir string, depth int) map[string]string {
	files := map[string]string{}
	for _, p := range d.List(rev, dir) {
		rest := strings.TrimPrefix(p, dir)
		if depth != anyDepth && strings.Count(rest, "/") > depth ||
			!strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			continue
		}
		if src, ok := d.Show(rev, p); ok {
			files[p] = src
		}
	}
	return files
}
