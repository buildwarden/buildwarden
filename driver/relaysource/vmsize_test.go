package relaysource

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/buildwarden/buildwarden/driver"
)

// withMemory is the test's manifest with memory_mib set in the shape or
// binary entry at index i of list, beside a shape of Hyper-V's.
func withMemory(t *testing.T, list string, i int, memory any) string {
	t.Helper()
	m := testManifest()
	file := map[string]any{"name": "vm/vmlinuz", "size": len(releaseFiles["vm/vmlinuz"]),
		"sha256": hexSHA256([]byte(releaseFiles["vm/vmlinuz"]))}
	shapes, _ := m["shapes"].([]any)
	m["shapes"] = append(shapes, map[string]any{"shape": "hyperv-vm/v1", "os": "linux",
		"arch": "amd64", "files": map[string]any{"disk": file}})
	entries, _ := m[list].([]any)
	entry, _ := entries[i].(map[string]any)
	entry["memory_mib"] = memory
	return encode(t, m)
}

// Get reads the memory the release states for the entry it resolved, the same
// way for any shape and for a binary, and 0 where none is stated.
func TestGetMemory(t *testing.T) {
	single := filepath.Join(t.TempDir(), "relay")
	write(t, single, releaseFiles["relay_linux_amd64"])
	for _, tc := range []struct {
		name, source, entry string
		want                int
	}{
		{"a shape", writeRelease(t, withMemory(t, "shapes", 0, 512)), twoRoles, 512},
		{"another shape", writeRelease(t, withMemory(t, "shapes", 3, 768)),
			"hyperv-vm/v1", 768},
		{"a whole number written otherwise", writeRelease(t, withMemory(t, "shapes", 0,
			json.RawMessage("5.12e2"))), twoRoles, 512},
		{"a shape that states none", writeRelease(t, withMemory(t, "binaries", 0, 64)),
			twoRoles, 0},
		{"a binary", writeRelease(t, withMemory(t, "binaries", 0, 64)), linuxNative, 64},
		{"a binary that states none", writeRelease(t, withMemory(t, "shapes", 0, 512)),
			linuxNative, 0},
		{"a single binary", single, linuxNative, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, _ := request(t, tc.source, tc.entry)
			q.Compatible = append(q.Compatible, "hyperv-vm/v1")
			r, err := Get(context.Background(), q)
			if err != nil || r.MemoryMiB != tc.want {
				t.Errorf("%+v, %v; want %d MiB", r, err, tc.want)
			}
		})
	}
}

// A shape's memory_mib that is no whole number of at least 1 is refused in the
// entry that runs, before any of its files is taken, and is no reason to
// refuse a release that runs another entry (FORM-16).
func TestGetMalformedMemory(t *testing.T) {
	for value, want := range map[string]string{
		"0": "", "-1": "", "0.5": "", "512.5": "", `"512"`: "", "null": "", "true": "",
		"[512]": "", "-1e999": "",
		"1e30":  "gives test-vm/v1 a memory_mib that cannot be read: 1e30",
		"1e999": "gives test-vm/v1 a memory_mib that cannot be read: 1e999",
	} {
		t.Run(value, func(t *testing.T) {
			if want == "" {
				want = "gives test-vm/v1 a memory_mib that is not a whole number of " +
					"at least 1"
			}
			dir := writeRelease(t, withMemory(t, "shapes", 0, json.RawMessage(value)))
			q, _ := request(t, dir, twoRoles)
			_, err := Get(context.Background(), q)
			wantError(t, err, "the relay release's manifest "+
				filepath.Join(dir, manifestName)+" (relay_source in w.toml): "+want,
				"set relay_source to a relay release's directory, manifest or URL")
			q, _ = request(t, dir, linuxNative)
			if r, err := Get(context.Background(), q); err != nil || r.MemoryMiB != 0 {
				t.Errorf("another entry: %+v, %v", r, err)
			}
		})
	}
}

// wantError fails unless err is the FixableError with exactly this message
// and fix.
func wantError(t *testing.T, err error, msg, fix string) {
	t.Helper()
	var fe *driver.FixableError
	if !errors.As(err, &fe) {
		t.Fatalf("%v (%T), want a FixableError", err, err)
	}
	if fe.Msg != msg || fe.Fix != fix {
		t.Errorf("got  %q\n fix %q\nwant %q\n fix %q", fe.Msg, fe.Fix, msg, fix)
	}
}

// The default is one rule for every driver: 4, or half the host's CPUs,
// rounded up, whichever is lower.
func TestDefaultCPUs(t *testing.T) {
	for host, want := range map[int]int{1: 1, 2: 1, 3: 2, 4: 2, 5: 3, 6: 3, 7: 4, 8: 4,
		64: 4} {
		if got := defaultCPUs(host); got != want {
			t.Errorf("a host of %d CPUs: %d, want %d", host, got, want)
		}
	}
}

// Every size the check gives and every refusal it makes, message and fix
// exactly. What is refused is never raised or lowered to a value that would
// do (DRV-86).
func TestCheckVMSize(t *testing.T) {
	shape := func(mib int) *Relay {
		return &Relay{Version: "0.1.0-dev.3", Origin: "https://mirror.example/relay",
			Entry: "linux-vm/v1", Shape: "linux-vm/v1", MemoryMiB: mib}
	}
	single := &Relay{Origin: "/opt/relay", Entry: "binary:linux/native"}
	set := func(key string, v int) VMSetting {
		return VMSetting{Set: true, Value: v, Where: "/w.toml [driver] " + key}
	}
	mem := func(v int) VMSetting { return set("relay_memory_mb", v) }
	cpu := func(v int) VMSetting { return set("relay_cpus", v) }
	limit := func(n int) *VMLimit { return &VMLimit{Max: n, By: "this host has"} }
	std := defaultCPUs(runtime.NumCPU())

	for _, tc := range []struct {
		name string
		q    VMSizeRequest
		want VMSize
	}{
		{"nothing set", VMSizeRequest{Relay: shape(512)}, VMSize{512, std}},
		{"a release that needs 1024", VMSizeRequest{Relay: shape(1024)},
			VMSize{1024, std}},
		{"each at its floor", VMSizeRequest{Memory: mem(512), CPUs: cpu(1),
			Relay: shape(512)}, VMSize{512, 1}},
		{"each above its floor and the default", VMSizeRequest{Memory: mem(1024),
			CPUs: cpu(64), Relay: shape(512)}, VMSize{1024, 64}},
		{"each at its limit", VMSizeRequest{Memory: mem(2048), CPUs: cpu(8),
			MaxMemory: limit(2048), MaxCPUs: limit(8), Relay: shape(512)},
			VMSize{2048, 8}},
		{"the defaults at their limits", VMSizeRequest{MaxMemory: limit(512),
			MaxCPUs: limit(std), Relay: shape(512)}, VMSize{512, std}},
		{"none stated, set", VMSizeRequest{Memory: mem(1), Relay: single},
			VMSize{1, std}},
		{"no relay yet, nothing set", VMSizeRequest{MaxMemory: limit(1)},
			VMSize{0, std}},
		{"no relay yet, a memory no release was asked about",
			VMSizeRequest{Memory: mem(1)}, VMSize{1, std}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.q.Driver = "qemu"
			if got, err := CheckVMSize(tc.q); err != nil || got != tc.want {
				t.Errorf("%+v, %v; want %+v", got, err, tc.want)
			}
		})
	}

	const release = "the relay release 0.1.0-dev.3 from https://mirror.example/relay"
	const noMemory = "0 is no amount of memory: it is in MiB, and at least what the " +
		"relay release states"
	const memoryFix = "set it to at least what the relay release states, or remove it " +
		"to use that"
	const lessFix = "use a host that has the memory, or set relay_source to a release " +
		"that needs less"
	for _, tc := range []struct {
		name     string
		q        VMSizeRequest
		msg, fix string
	}{
		{"no CPU", VMSizeRequest{CPUs: cpu(0), Relay: shape(512)},
			"/w.toml [driver] relay_cpus: 0 is below the floor of 1, the fewest CPUs " +
				"a relay VM runs with",
			"set it to 1 or more, or remove it for the default"},
		{"no memory", VMSizeRequest{Memory: mem(0), Relay: shape(512)},
			"/w.toml [driver] relay_memory_mb: " + noMemory, memoryFix},
		{"no memory, no relay yet", VMSizeRequest{Memory: mem(0)},
			"/w.toml [driver] relay_memory_mb: " + noMemory, memoryFix},
		{"no memory, none stated", VMSizeRequest{Memory: mem(0), Relay: single},
			"/w.toml [driver] relay_memory_mb: " + noMemory, memoryFix},
		{"below the release's", VMSizeRequest{Memory: mem(256), Relay: shape(512)},
			"/w.toml [driver] relay_memory_mb: 256 MiB is below the floor of 512 MiB, " +
				"which " + release + " states for linux-vm/v1",
			"set it to 512 or more, or remove it to use 512"},
		{"the floor before the limit", VMSizeRequest{Memory: mem(256),
			MaxMemory: limit(128), Relay: shape(512)},
			"/w.toml [driver] relay_memory_mb: 256 MiB is below the floor of 512 MiB, " +
				"which " + release + " states for linux-vm/v1",
			"set it to 512 or more, or remove it to use 512"},
		{"CPUs above the limit", VMSizeRequest{CPUs: cpu(64), MaxCPUs: limit(32)},
			"/w.toml [driver] relay_cpus: 64 is more than the 32 CPUs that this host has",
			"set it to 32 or less"},
		{"memory above the limit", VMSizeRequest{Memory: mem(4096),
			MaxMemory: limit(2048), Relay: shape(512)},
			"/w.toml [driver] relay_memory_mb: 4096 is more than the 2048 MiB that " +
				"this host has", "set it to 2048 or less"},
		{"memory above the limit, no relay yet", VMSizeRequest{Memory: mem(4096),
			MaxMemory: limit(2048)},
			"/w.toml [driver] relay_memory_mb: 4096 is more than the 2048 MiB that " +
				"this host has", "set it to 2048 or less"},
		{"the release's figure above the limit", VMSizeRequest{MaxMemory: limit(2048),
			Relay: shape(4096)},
			release + " states 4096 MiB for linux-vm/v1, more than the 2048 MiB that " +
				"this host has", lessFix},
		{"the release's figure and a set memory above the limit",
			VMSizeRequest{Memory: mem(8192), MaxMemory: limit(2048), Relay: shape(4096)},
			release + " states 4096 MiB for linux-vm/v1, more than the 2048 MiB that " +
				"this host has", lessFix},
		{"none stated, none set", VMSizeRequest{Relay: single},
			"the relay release from /opt/relay states no memory for " +
				"binary:linux/native, and relay_memory_mb is not set",
			"set [driver.qemu] relay_memory_mb to the MiB that relay needs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.q.Driver = "qemu"
			got, err := CheckVMSize(tc.q)
			wantError(t, err, tc.msg, tc.fix)
			if got != (VMSize{}) {
				t.Errorf("a refusal gave the size %+v", got)
			}
		})
	}

	// The default CPUs depend on the host, so this one is given a host.
	t.Run("the default CPUs above the limit", func(t *testing.T) {
		q := VMSizeRequest{Driver: "qemu",
			MaxCPUs: &VMLimit{Max: 2, By: "the hypervisor gives a VM"}}
		_, err := q.cpus(64)
		wantError(t, err, "the default of 4 relay CPUs is more than the 2 that the "+
			"hypervisor gives a VM", "set [driver.qemu] relay_cpus to 2")
	})
}
