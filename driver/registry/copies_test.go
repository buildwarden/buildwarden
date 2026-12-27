package registry

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestCopies(t *testing.T) {
	dir := t.TempDir()
	place := filepath.Join(dir, "drivers", "qemu.json")
	write(t, place, encode(t, testFile(testEntry())))
	reg, other := parseOne(t, dir), parseOne(t, t.TempDir())
	c := Copies{Dir: filepath.Join(t.TempDir(), "registries")}
	if _, ok := c.Kept(reg, "qemu"); ok || c.Names(reg) != nil {
		t.Error("there is a copy before a read")
	}
	before := time.Now().Add(-2 * time.Second)
	for _, name := range []string{"qemu", "vz"} {
		if _, saved, err := c.Read(t.Context(), reg, name); saved != nil || err != nil {
			t.Fatal(saved, err)
		}
	}
	kept := func(name string) Reading {
		t.Helper()
		got, ok := c.Kept(reg, name)
		if !ok || got.At.Before(before) || got.At.After(time.Now()) {
			t.Fatalf("the copy of %s: %+v, %v", name, got, ok)
		}
		return got
	}
	if got := kept("qemu"); len(got.File.Entries) != 1 || got.Registry != reg {
		t.Errorf("the copy is %+v", got)
	}
	if got := kept("vz"); got.File != nil { // that it does not have it is kept too
		t.Errorf("the copy of a name it does not have: %+v", got)
	}
	names := c.Names(reg)
	slices.Sort(names)
	if !slices.Equal(names, []string{"qemu", "vz"}) || c.Names(other) != nil {
		t.Errorf("copies of %v, and of the other registry %v", names, c.Names(other))
	}

	// A read that fails leaves the copy.
	write(t, place, "{")
	if _, _, err := c.Read(t.Context(), reg, "qemu"); err == nil {
		t.Error("a file that is not JSON was read")
	}
	if got := kept("qemu"); len(got.File.Entries) != 1 {
		t.Errorf("the copy after a failed read is %+v", got)
	}

	// A copy that cannot be read is none.
	write(t, filepath.Join(c.of(reg), "qemu.json"), `{"registry":"`)
	if _, ok := c.Kept(reg, "qemu"); ok {
		t.Error("a broken copy was read")
	}

	// A copy that cannot be kept is no failure of the read.
	write(t, place, encode(t, testFile()))
	file := filepath.Join(t.TempDir(), "file")
	write(t, file, "")
	got, saved, err := (Copies{Dir: file}).Read(t.Context(), reg, "qemu")
	if err != nil || saved == nil || got.File == nil {
		t.Errorf("a read with no place for its copy: %+v, %v, %v", got, saved, err)
	}
	if left, _ := os.ReadDir(c.of(reg)); len(left) != 2 {
		t.Errorf("files beside the copies: %v", left)
	}
}
