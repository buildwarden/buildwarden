package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/internal/console"
	"github.com/buildwarden/buildwarden/internal/drivers"
	"github.com/buildwarden/buildwarden/internal/wardentest"
)

// lockedLines is what one goroutine logs and another waits for.
type lockedLines struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedLines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLines) waitFor(t *testing.T, s string) {
	t.Helper()
	deadline := time.Now().Add(time.Minute)
	for {
		l.mu.Lock()
		text := l.b.String()
		l.mu.Unlock()
		if strings.Contains(text, s) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("warden did not print %q:\n%s", s, text)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

var readAt = regexp.MustCompile(`as read on \d{4}-\d\d-\d\d \d\d:\d\d: `)

// sinceRead is s with the time of the last read as T.
func sinceRead(s string) string { return readAt.ReplaceAllString(s, "as read on T: ") }

const readLine = "as read on T: warden driver refresh reads the registries again"

// outdated and upgrade work from warden's copy, which refresh reads again.
func TestDriverOutdatedAndUpgrade(t *testing.T) {
	b := newInstallBox(t)
	b.fakesListed("1.0.0")
	out := b.says([]string{"outdated"})
	if out != "no driver is installed in "+b.folder+"\n" {
		t.Errorf("outdated with none installed:\n%s", out)
	}
	b.says([]string{"upgrade"}, "no driver is installed in "+b.folder)
	b.says([]string{"refresh"}, "nothing to read again: no driver is installed, and there is "+
		"no copy of what a registry said")
	if _, _, err := b.run("install", "fake"); err != nil {
		t.Fatal(err)
	}
	const newest = "every installed driver is the newest its registry has\n" + readLine + "\n"
	if out := sinceRead(b.says([]string{"outdated"})); out != newest {
		t.Errorf("outdated with nothing newer:\n%s", out)
	}

	b.fakesListed("1.0.0", "1.1.0")
	if out := sinceRead(b.says([]string{"outdated"})); out != newest {
		t.Errorf("outdated read the registry, of which it has a copy:\n%s", out)
	}
	b.says([]string{"refresh"}, "read fake: "+b.reg)
	want := "NAME  INSTALLED  NEWEST  REGISTRY\nfake  1.0.0      1.1.0   " + b.reg + "\n" +
		readLine + "\n"
	if out := sinceRead(b.says([]string{"outdated"})); out != want {
		t.Errorf("outdated:\n%swant\n%s", out, want)
	}
	var list struct {
		Drivers []map[string]string `json:"drivers"`
	}
	if err := json.Unmarshal([]byte(b.says([]string{"outdated", "--json"})), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Drivers) != 1 {
		t.Fatalf("outdated --json: %v", list)
	}
	at, err := time.Parse(time.RFC3339, list.Drivers[0]["read_at"])
	if err != nil || time.Since(at) > time.Hour {
		t.Errorf("read_at: %v, %v", at, err)
	}
	delete(list.Drivers[0], "read_at")
	if got, _ := json.Marshal(list.Drivers[0]); string(got) != jsonOf(t, map[string]string{
		"installed": "1.0.0", "name": "fake", "newest": "1.1.0", "registry": b.reg}) {
		t.Errorf("outdated --json: %s", got)
	}

	// The registry is gone, and the copy is enough to say what is newer. The
	// driver itself is not in it.
	gone := b.reg + ".gone"
	if err := os.Rename(b.reg, gone); err != nil {
		t.Fatal(err)
	}
	if out := sinceRead(b.says([]string{"outdated"})); out != want {
		t.Errorf("outdated without the registry:\n%s", out)
	}
	if _, _, err := b.run("upgrade"); err == nil {
		t.Error("upgraded from a registry that is gone")
	}
	b.holds(map[string]string{"fake": "1.0.0"})
	if err := os.Rename(gone, b.reg); err != nil {
		t.Fatal(err)
	}

	_, lines, err := b.run("upgrade", "fake")
	if err != nil {
		t.Fatal(err)
	}
	if got := sinceRead(strings.Join(lines, "\n")); got != "registry: "+b.reg+
		"\ncopying fake 1.1.0 for "+thisPlatform+" from "+
		filepath.Join(b.reg, "files", "fake-1.1.0")+
		"\ninstalled fake 1.1.0: "+b.installedFile("fake")+"\n"+readLine {
		t.Errorf("upgrade says\n%s", got)
	}
	b.holds(map[string]string{"fake": "1.1.0"})
	_, lines, err = b.run("upgrade")
	if err != nil || len(lines) != 2 || lines[0] != "fake 1.1.0 is the newest that "+b.reg+
		" has for this warden" {
		t.Errorf("upgrade again: %v\n%v", err, lines)
	}
	if out := b.says([]string{"outdated", "--json"}); out != "{\"drivers\":[]}\n" {
		t.Errorf("outdated --json with none: %s", out)
	}

	// A withdrawn newest is not upgraded to, and an older one never is.
	b.list(b.reg, "fake", b.entry(b.reg, fakeDriver(t, "1.0.0"), nil),
		b.entry(b.reg, fakeDriver(t, "1.1.0"), map[string]any{"version": "1.2.0",
			"yanked": "broken"}))
	if _, _, err := b.run("refresh"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.run("upgrade"); err != nil {
		t.Fatal(err)
	}
	b.holds(map[string]string{"fake": "1.1.0"})
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A driver built from source, and one no registry has, are named and left.
func TestDriversNotCompared(t *testing.T) {
	fake := fakeDriver(t, "dev") // while PATH still has go
	b := newInstallBox(t)
	b.fakesListed("1.0.0")
	b.put(b.installedFile("fake"), fake)
	const dev = `fake is not compared: "dev" is not a semantic version`
	if out := b.says([]string{"outdated"}, dev); out != "" {
		t.Errorf("outdated prints %q", out)
	}
	b.says([]string{"upgrade"}, dev+"; it is left as it is")
	b.holds(map[string]string{"fake": "dev"})

	b.put(b.installedFile("fake"), fakeDriver(t, "1.1.0"))
	if err := os.RemoveAll(filepath.Join(b.reg, "drivers")); err != nil {
		t.Fatal(err)
	}
	none := `fake 1.1.0 is not compared: no registry has a driver "fake" (read: ` + b.reg + ")"
	b.says([]string{"outdated"}, none)
	b.says([]string{"upgrade", "fake"}, none+"; it is left as it is")
	b.says([]string{"refresh"}, "read fake: no registry has it")
	b.holds(map[string]string{"fake": "1.1.0"})
}

// The first registry that has a name owns it, also from the copies; one that
// fails is named, and refresh goes on with the other names.
func TestDriverRegistriesInOrder(t *testing.T) {
	b := newInstallBox(t)
	first := filepath.Join(filepath.Dir(b.reg), "first")
	if err := os.MkdirAll(first, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WARDEN_REGISTRIES", first+","+b.reg)
	b.fakesListed("1.0.0") // only the second has it
	if _, lines, err := b.run("install", "fake"); err != nil || lines[0] != "registry: "+b.reg {
		t.Fatalf("install: %v\n%v", err, lines)
	}
	b.fakesListed("1.0.0", "1.1.0")
	b.says([]string{"refresh"}, "read fake: "+b.reg)
	if out := b.says([]string{"outdated"}); !strings.Contains(out, "1.1.0   "+b.reg) {
		t.Errorf("outdated:\n%s", out)
	}

	// The first has it now, and nothing newer: the second is not asked.
	b.list(first, "fake", b.entry(first, fakeDriver(t, "1.0.0"), nil))
	b.says([]string{"refresh"}, "read fake: "+first)
	if out := b.says([]string{"outdated"}); !strings.Contains(out, drivers.AllNewest) {
		t.Errorf("outdated with the first owning the name:\n%s", out)
	}

	// The first fails: that is the outcome for the name, and the others are
	// read. The copy that was there stays.
	b.t.Setenv("WARDEN_TEST_GUESTS_aaa", "vm:linux/arm64")
	b.put(b.installedFile("aaa"), wardentest.DriverPath)
	b.put(b.installedFile("zzz"), wardentest.DriverPath)
	wardentest.Write(t, filepath.Join(first, "drivers"), "fake.json", "{")
	_, lines, err := b.run("refresh")
	if err != console.ExitStatusError(1) || len(lines) != 3 ||
		!strings.HasPrefix(lines[1], "ERROR: fake was not read: "+
			filepath.Join(first, "drivers", "fake.json")+": is not JSON") {
		t.Errorf("refresh with one that fails: %v\n%s", err, strings.Join(lines, "\n"))
	}
	if out := b.says([]string{"outdated"}, `aaa 0.1.0 is not compared: no registry has a `+
		`driver "aaa" (read: `+first+", "+b.reg+")", `zzz 0.1.0 is not compared: no registry `+
		`has a driver "zzz" (read: `+first+", "+b.reg+")"); !strings.Contains(out, drivers.AllNewest) {
		t.Errorf("outdated after a refresh that failed:\n%s", out)
	}

	// With no copy the registry is read, and its failure is an error.
	if err := os.RemoveAll(driver.CacheDir()); err != nil {
		t.Fatal(err)
	}
	_, lines, err = b.run("outdated")
	if err != console.ExitStatusError(1) || !strings.Contains(strings.Join(lines, "\n"),
		"ERROR: fake was not compared: ") {
		t.Errorf("outdated with no copy: %v\n%v", err, lines)
	}
}
