// Command warden-driver-fake is the driver contract's reference fake
// (specs/driver-contract/v1.md). It implements all eleven commands with the
// standard library and a TOML parser, and none of the kit, to show what a
// driver must do by hand. Its "relay" is stubrelay, found beside it, and its
// work is files under the temporary directory it is given.
//
// It declares one flag with a value (--greeting), one switch (--shout), one
// key of its own ([driver.fake] greeting) and six common keys
// (image_refresh_after, and the relay's relay_shapes, relay_source,
// relay_verify, relay_memory_mb and relay_cpus), which it only checks and
// echoes: in a probe it prints each value on stderr with the place it came
// from. Its compatible entries are a shape, conformance-shape/v1, and
// binary:linux/native; it runs no relay of seam 8 and no virtual machine, so
// it resolves nothing from them.
//
// It lists one guest, a linux container of the host's architecture.
// WARDEN_FAKE_SECOND_GUEST names the system of a second one it lists after it,
// and WARDEN_FAKE_CANNOT_RUN the system of a listed guest it refuses with a
// fixable error, in a probe and in a build, as a host that cannot run that
// guest does: the suite's tests of more than one guest use both.
//
// WARDEN_FAKE_VM, when set, makes its guests virtual machines' in describe, and
// nothing else: warden then takes the images it lists by name, fake:1 and
// fake:2, for a build. WARDEN_FAKE_DEFAULT_IMAGE makes the one it names the
// default. WARDEN_FAKE_PREPARE_GATE names a file that preparing an image waits
// for, so that a test can look at a machine where one is being prepared.
//
// WARDEN_FAKE_FAULT names one fault for the suite's self-test (faults.go).
// WARDEN_FAKE_TEARDOWN, a Go duration, makes run's teardown take that long
// after it has stopped the relay, so that a test can signal warden again
// while the driver tears down.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const name = "fake"

// version is what describe reports. A test that needs two versions of a driver
// builds the fake twice, with -ldflags "-X main.version=<version>".
var version = "1.0.0"

// describe is what the fake's describe prints, less what a fault changes.
func describe() map[string]any {
	commands := []string{"run", "reap", "doctor", "setup", "image-prepare", "image-list",
		"image-verify", "clean", "attach", "ext"}
	if fault == faultUndeclaredCommand {
		commands = slices.DeleteFunc(commands, func(c string) bool { return c == "setup" })
	}
	return map[string]any{
		"spec_version": []int{1}, "name": name, "version": version,
		"vendor":   "buildwarden",
		"bug_url":  "https://github.com/buildwarden/buildwarden/issues/new",
		"host":     host(),
		"guests":   guests(),
		"external": external(),
		"commands": commands,
		"capabilities": map[string]any{"shell": true, "keep": "stopped",
			"exited":   true,
			"image_os": []string{"linux"}, "default_image_os": "linux",
			"images":       listedImages(),
			"relay_shapes": relayShapes()},
		"flags": []map[string]any{
			{"name": "greeting", "value": true, "commands": greetingCommands,
				"usage": "the greeting to echo " +
					"(default: [driver.fake] greeting, then hello)"},
			{"name": "shout", "value": false, "commands": []string{"run"},
				"usage": "echo the greeting in capitals"},
		},
		"keys": keys(),
		"ext": []map[string]any{{"path": []string{"echo"},
			"usage": "print its arguments"}},
		"help": map[string]string{
			"doctor": "Checks nothing; a fake host is always ready."},
	}
}

// keys are describe's keys, less what a fault changes.
func keys() []map[string]any {
	out := []map[string]any{
		{"key": "driver.fake.greeting", "type": "string",
			"commands": greetingCommands,
			"usage":    "the greeting to echo"},
		{"key": "driver.image_refresh_after", "type": "string",
			"commands": []string{"run"},
			"usage":    "an age, which the fake only echoes"},
		{"key": "driver.relay_shapes", "type": "array",
			"commands": []string{"run"},
			"usage": "the relay's shapes and binary entries in order of " +
				"preference (default [\"binary:linux/native\"]); " +
				"the fake only checks and echoes them"},
		{"key": "driver.relay_source", "type": "string",
			"commands": []string{"run"},
			"usage": "where the relay's release comes from (default: " +
				"none, the fake runs stubrelay); only echoed"},
		{"key": "driver.relay_verify", "type": "string",
			"commands": []string{"run"},
			"usage": "none (default), manifest or sha256:<hex>; only " +
				"checked and echoed"},
		{"key": "driver.relay_memory_mb", "type": "integer",
			"commands": []string{"run"},
			"usage": "the relay VM's memory in MiB (default: what the " +
				"relay's release states); the fake has no VM and only " +
				"checks and echoes it"},
	}
	if fault == faultOneVMKey {
		return out
	}
	return append(out, map[string]any{"key": "driver.relay_cpus", "type": "integer",
		"commands": []string{"run"},
		"usage": "the relay VM's CPUs (default: 4, or half the host's, rounded up, " +
			"whichever is lower); only checked and echoed"})
}

// host is the platform this binary is built for, less what a fault changes.
func host() string {
	if fault == faultAnotherHost {
		return "plan9/" + runtime.GOARCH
	}
	return runtime.GOOS + "/" + runtime.GOARCH
}

// guests are describe's guests, one container of the host's architecture for
// each of the fake's systems, less what a fault changes.
func guests() []string {
	var out []string
	for _, system := range systems() {
		g := "container:" + system
		if os.Getenv("WARDEN_FAKE_VM") != "" {
			g = "vm:" + system
		}
		if fault != faultPartGuest {
			g += "/" + runtime.GOARCH
		}
		out = append(out, g)
	}
	return out
}

// external is what the fake says it needs on the host: nothing, with the page
// that says so, less what a fault changes.
func external() map[string]any {
	out := map[string]any{"executables": []string{},
		"instructions": "https://github.com/buildwarden/buildwarden"}
	switch fault {
	case faultExternalPath:
		out["executables"] = []string{"/usr/bin/fake"}
	case faultNoURLHost:
		out["instructions"] = "https:///fake"
	}
	return out
}

// systems are the systems of the fake's guests, the guest_os values it takes:
// linux, and the one WARDEN_FAKE_SECOND_GUEST names.
func systems() []string {
	if second := os.Getenv("WARDEN_FAKE_SECOND_GUEST"); second != "" {
		return []string{"linux", second}
	}
	return []string{"linux"}
}

// checkGuest checks start's guest against the systems by hand (DRV-84): one the
// fake does not list is refused by name, and the listed one
// WARDEN_FAKE_CANNOT_RUN names is refused as a host that cannot run it.
func checkGuest(st *start) error {
	accept := fault == faultAcceptGuest || (fault == faultAcceptGuestBuild && !st.Probe)
	switch {
	case !slices.Contains(systems(), st.GuestOS):
		if accept {
			return nil
		}
		return &fixable{msg: fmt.Sprintf("guest_os %q is not one the fake runs (%s)",
			st.GuestOS, strings.Join(systems(), ", ")),
			fix: "ask for a guest the fake lists"}
	case fault == faultGuestInternal:
		return fmt.Errorf("the fake broke checking guest %q", st.GuestOS)
	case st.GuestOS == os.Getenv("WARDEN_FAKE_CANNOT_RUN"):
		return &fixable{msg: fmt.Sprintf("this host cannot run a %s guest", st.GuestOS),
			fix: "run it on a host that can, or unset WARDEN_FAKE_CANNOT_RUN"}
	}
	return nil
}

// compatible are the fake's compatible entries.
var compatible = []string{"conformance-shape/v1", "binary:linux/native"}

// relayShapes are the compatible entries describe declares, less what a
// fault changes.
func relayShapes() []string {
	if fault == faultUnknownOSShape {
		return []string{"conformance-shape/v1", "binary:beos/native"}
	}
	return compatible
}

// greetingCommands are the commands that take --greeting and read
// [driver.fake] greeting.
var greetingCommands = []string{"run", "doctor", "setup", "image-prepare", "clean"}

// fixable is a failure with a known remedy: the contract's fixable error.
type fixable struct{ msg, fix string }

func (e *fixable) Error() string { return e.msg }

// codeError is an error object with its own code and exit code.
type codeError struct {
	code string
	exit int
	msg  string
}

func (e *codeError) Error() string { return e.msg }

func invalid(format string, args ...any) error {
	exit := 2
	if fault == faultWrongExit {
		exit = 1
	}
	return &codeError{code: "invalid-request", exit: exit, msg: fmt.Sprintf(format, args...)}
}

func main() {
	if os.Getenv(waiterEnv) != "" {
		waiter()
		return
	}
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "warden-driver-fake: no command")
		os.Exit(2)
	}
	command := os.Args[1]
	switch command {
	case "describe":
		data, _ := json.Marshal(describe())
		fmt.Println(string(data))
		return
	case "run":
		os.Exit(run())
	}
	os.Exit(oneShot(command, os.Args[2:]))
}

// request is the fields of every request but start that the fake reads.
type request struct {
	Contract   int      `json:"contract"`
	Probe      bool     `json:"probe"`
	BuildID    string   `json:"build_id"`
	TempDir    string   `json:"tmpdir"`
	StateFile  string   `json:"state_file"`
	ConfigFile string   `json:"config_file"`
	Args       []string `json:"args"`
	OS         string   `json:"os"`
	KeepIDs    []string `json:"keep_ids"`
	Cache      bool     `json:"cache"`
	Source     string   `json:"source"`
	ForBuild   bool     `json:"for_build"`
	Update     bool     `json:"update"`
	fields     map[string]json.RawMessage
}

// oneShot runs a command that answers with a result file.
func oneShot(command string, argv []string) int {
	res, err := answer(command, argv)
	if command == "ext" {
		if err != nil {
			fmt.Fprintln(os.Stderr, "warden-driver-fake:", err)
			return 1
		}
		return 0
	}
	code := 0
	out := res
	if command == "attach" && err == nil {
		code, _ = res["exit_code"].(int)
		out = map[string]any{}
	}
	if err != nil {
		obj, exit := errorObject(err)
		out, code = map[string]any{"error": obj}, exit
		fmt.Fprintln(os.Stderr, "warden-driver-fake:", err)
	}
	if path := os.Getenv("WARDEN_DRIVER_RESULT"); path != "" {
		data, _ := json.Marshal(out)
		_ = os.WriteFile(path, data, 0o600)
	}
	return code
}

func errorObject(err error) (map[string]any, int) {
	var f *fixable
	var c *codeError
	switch {
	case errors.As(err, &f):
		obj := map[string]any{"code": "fixable", "msg": f.msg}
		if f.fix != "" {
			obj["fix"] = f.fix
		}
		return obj, 1
	case errors.As(err, &c):
		return map[string]any{"code": c.code, "msg": c.msg}, c.exit
	}
	return map[string]any{"code": "internal", "msg": err.Error()}, 1
}

var known = []string{"reap", "doctor", "setup", "image-prepare", "image-list",
	"image-verify", "clean", "attach", "ext"}

// answer reads and checks command's request, then runs it.
func answer(command string, argv []string) (map[string]any, error) {
	listed, _ := describe()["commands"].([]string)
	if !slices.Contains(known, command) ||
		(!slices.Contains(listed, command) && fault != faultUndeclaredCommand) {
		return nil, &codeError{code: "unsupported-command", exit: 3,
			msg: fmt.Sprintf("the fake does not implement %q", command)}
	}
	req, err := readRequest(command)
	if err != nil {
		return nil, err
	}
	if req == nil {
		// ext started by the system: no config file, the defaults.
		req = &request{}
	}
	cfg, err := readConfig(command, req.ConfigFile, req.Args, req.Probe)
	if err != nil {
		return nil, err
	}
	if command == "image-prepare" {
		if err := checkForBuild(req); err != nil {
			return nil, err
		}
	}
	if req.Probe {
		cfg.echo()
		if req.ForBuild {
			return probeImage(req)
		}
		return map[string]any{}, nil
	}
	return commands[command](req, cfg, argv)
}

// readRequest reads command's request from stdin, or from the request file
// for attach and ext; it is nil for an ext with no request file.
func readRequest(command string) (*request, error) {
	var data []byte
	var err error
	if command == "attach" || command == "ext" {
		path := os.Getenv("WARDEN_DRIVER_REQUEST")
		if path == "" && command == "ext" {
			return nil, nil
		}
		data, err = os.ReadFile(path)
	} else {
		data, err = io.ReadAll(os.Stdin)
	}
	if err != nil {
		return nil, invalid("reading the request: %v", err)
	}
	req := &request{}
	if err := json.Unmarshal(data, &req.fields); err != nil || req.fields == nil {
		return nil, invalid("the request is not a JSON object")
	}
	if err := json.Unmarshal(data, req); err != nil {
		return nil, invalid("the request: %v", err)
	}
	if req.Contract == 0 {
		return nil, invalid("the request has no contract version")
	}
	if req.Contract != 1 {
		return nil, &codeError{code: "unsupported-contract", exit: 4,
			msg: fmt.Sprintf("the fake speaks contract 1, not %d", req.Contract)}
	}
	for _, f := range map[string][]string{"reap": {"build_id", "state_file"},
		"attach": {"build_id", "state_file"}, "clean": {"keep_ids"},
		"image-prepare": {"os"}}[command] {
		if _, ok := req.fields[f]; !ok {
			return nil, invalid("the %s request has no %s", command, f)
		}
	}
	return req, nil
}

// lines reads run's input one message at a time.
func lines(r io.Reader) <-chan map[string]any {
	ch := make(chan map[string]any)
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64<<10), 1<<20+1)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				ch <- m
			}
		}
	}()
	return ch
}

// atoi is strconv.Atoi with 0 for anything that is not a number.
func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}
