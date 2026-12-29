package registry

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// testEntry is an entry a test can change.
func testEntry() map[string]any {
	return map[string]any{"name": "qemu", "version": "1.0.0", "spec_version": []any{1},
		"host": "linux/amd64", "guests": []any{"vm:linux/amd64"},
		"relay":    map[string]any{"forms": []any{"a/v1"}, "spec_version": []any{1}},
		"external": map[string]any{"executables": []any{"qemu-system-x86_64"}},
		"location": "../files/qemu#sha256:" + strings.Repeat("0", 64)}
}

// qemuAt is an entry of qemu of which a test uses the location alone.
func qemuAt(location string) Entry {
	return Entry{Statement: drivercmd.Statement{Name: "qemu"}, Location: location}
}

func testFile(entries ...map[string]any) map[string]any {
	return map[string]any{"registry_version": 1, "name": "qemu",
		"entries": append([]map[string]any{}, entries...)}
}

func encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseFile(t *testing.T) {
	e := testEntry()
	// Members this version does not know, and one that is another's name in
	// another letter case, which is not that member (REG-39).
	e["x_new"], e["LOCATION"], e["yanked"] = 1, "https://b.example/other", "broken"
	// Values no warden knows, which rule the entry out and not the file (REG-40).
	other := testEntry()
	other["host"], other["spec_version"] = "plan9/mips", []any{json.Number("1e30")}
	other["guests"], other["location"] = []any{"vm:plan9/mips"}, "https://b.example/q"
	delete(other, "external")
	f, err := parseFile("qemu", []byte(encode(t, testFile(e, other))))
	if err != nil {
		t.Fatal(err)
	}
	got := f.Entries[0]
	if got.Location != testEntry()["location"] || got.Digest() != strings.Repeat("0", 64) ||
		got.Yanked != "broken" || got.External.Executables[0] != "qemu-system-x86_64" ||
		got.SpecVersion[0] != 1 {
		t.Errorf("the first entry is %+v", got)
	}
	if n := f.Entries[1]; n.Digest() != "" || n.Speaks([]int{1}) || n.External != nil {
		t.Errorf("the second entry is %+v", n)
	}
	// 1.0 is the integer 1 to JSON Schema.
	text := strings.Replace(encode(t, testFile()), `"registry_version":1`,
		`"registry_version":1.0`, 1)
	if f, err := parseFile("qemu", []byte(text)); err != nil || len(f.Entries) != 0 {
		t.Errorf("no entries: %+v, %v", f, err)
	}
}

// One thing wrong refuses the whole file, and says what it is (REG-38).
func TestParseFileRefuses(t *testing.T) {
	with := func(member string, value any) string {
		e := testEntry()
		e[member] = value
		return encode(t, testFile(testEntry(), e))
	}
	at := func(location string) string {
		e := testEntry()
		e["version"], e["location"] = "2.0.0", location
		return encode(t, testFile(testEntry(), e))
	}
	whole := encode(t, testFile(testEntry()))
	const badLocation = "is not an https URL, an absolute path or a relative reference"
	for name, tc := range map[string]struct{ text, want string }{
		"not JSON":        {"{", "is not JSON"},
		"two values":      {whole + "{}", "is not JSON"},
		"a mark":          {"\ufeff" + whole, "byte order mark"},
		"not UTF-8":       {whole[:len(whole)-1] + `,"x":"` + "\xff" + `"}`, "is not UTF-8"},
		"no object":       {"[]", "is not a driver's file of a registry"},
		"no entries":      {`{"registry_version":1,"name":"qemu"}`, "entries"},
		"another version": {strings.Replace(whole, `n":1`, `n":2`, 1), "registry_version 2"},
		"another name": {strings.Replace(whole, `"entries"`, `"x":0,"entries"`, 1),
			`is of the driver "qemu", not "vz"`},
		"an entry's name":    {with("name", "vz"), `entry 2 (1.0.0 for linux/amd64): its name is "vz"`},
		"an entry twice":     {encode(t, testFile(testEntry(), testEntry())), "two entries of 1.0.0"},
		"build metadata":     {with("version", "1.0.0+x"), "/entries/1/version"},
		"a leading zero":     {with("version", "1.0.0-01"), "not a semantic version"},
		"no host":            {with("host", nil), "/entries/1/host"},
		"no URL host":        {with("external", map[string]any{"instructions": "https:///x"}), "instructions"},
		"http":               {at("http://a.example/q"), badLocation},
		"no scheme":          {at("//a.example/q"), badLocation},
		"nothing":            {at("#sha256:" + strings.Repeat("0", 64)), badLocation},
		"another digest":     {at("q#sha512:00"), "has a fragment that is not sha256:"},
		"an empty digest":    {at("q#"), "has a fragment that is not sha256:"},
		"capitals in digest": {at("q#sha256:" + strings.Repeat("A", 64)), "has a fragment that is not sha256:"},
		// A refused location is not shown: the entry that has it is named.
		"a password": {at("http://u:hidden@a.example/q"),
			"entry 2 (2.0.0 for linux/amd64): its location " + badLocation},
		"a password, no scheme":     {at("ana:hidden@a.example/q"), badLocation},
		"a password, slashes only":  {at("//ana:hidden@a.example/q"), badLocation},
		"a password, a bad scheme":  {at("https:/u:hidden@a.example/q"), badLocation},
		"a password, a question":    {at("http://u:hid?hidden@a.example/q"), badLocation},
		"a password, its @ escaped": {at("https://u:hidden%40a.example/q"), badLocation},
		"a password, its @ after #": {at("http://u:hidden#x@a.example/q"), "has a fragment"},
		"a query":                   {at("http://a.example/q?key=hidden"), badLocation},
	} {
		ask := "qemu"
		if name == "another name" {
			ask = "vz"
		}
		_, err := parseFile(ask, []byte(tc.text))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
			continue
		}
		if strings.ContainsAny(err.Error(), "\n\x1b") || strings.Contains(err.Error(), "hidden") {
			t.Errorf("%s: %q", name, err)
		}
	}
}
