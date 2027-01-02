package registry

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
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

	// Nothing in the cache has the registry's address, which can hold a
	// mistyped password, and a registry's copies are its own whatever its
	// place in the list is.
	at := parseOne(t, "https://hidden/x@a.example")
	if err := c.keep(Reading{Registry: at, At: time.Now()}, "qemu", nil); err != nil {
		t.Fatal(err)
	}
	if text, err := os.ReadFile(filepath.Join(c.of(at), "qemu.json")); err != nil ||
		strings.Contains(c.of(at)+string(text), "hidden") {
		t.Errorf("the copy %s: %s, %v", c.of(at), text, err)
	}
	moved, err := ParseList("https://hidden/y@a.example,https://hidden/x@a.example")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Kept(moved[0], "qemu"); ok {
		t.Error("another registry at the same place has its copy")
	}
	if _, ok := c.Kept(moved[1], "qemu"); !ok {
		t.Error("the registry at another place has lost its copy")
	}

	// A copy that cannot be read is none.
	write(t, filepath.Join(c.of(reg), "qemu.json"), `{"read_at":"`)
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
