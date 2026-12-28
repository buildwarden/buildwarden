package drivercmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/buildwarden/buildwarden/driver"
)

// The test binary is also a driver: with testDriverEnv set it runs Main
// on the scenario it names, so that what only a process shows (its
// descriptors, its signals) is tested on a real one.
const testDriverEnv = "DRIVERCMD_TEST_DRIVER"

func TestMain(m *testing.M) {
	switch os.Getenv(testDriverEnv) {
	case "":
		os.Exit(m.Run())
	case "child":
		// A child of the driver that prints to the stdout it inherits.
		fmt.Println("child stray line")
		os.Exit(0)
	case "stray":
		Main(strayDriver())
	case "teardown":
		Main(teardownDriver())
	case "collected":
		os.Exit(writeAfterCollect())
	case "several":
		MainOf(severalNames, severalDriver)
	}
	os.Exit(99)
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// nullHost is a driver.Host that claims at once and never stops.
type nullHost struct{}

func (*nullHost) ClaimRelay(context.Context, driver.RelayStarted) error { return nil }
func (*nullHost) Started() error                                        { return nil }
func (*nullHost) Exited(driver.ExitedPart, string)                      {}
func (*nullHost) Wait(context.Context) string {
	return driver.StopCompleted
}

// kitDriver is a driver with every command, whose functions report what
// they were given.
func kitDriver(t *testing.T) *Driver {
	t.Helper()
	return &Driver{
		Describe: Describe{Name: "kit", Version: "1.2.3", Vendor: "test",
			BugURL: "https://example.invalid/bugs",
			Guests: []string{"container:linux/arm64"},
			Capabilities: Capabilities{Shell: true, Keep: "none", Exited: true,
				Containerfile: "translate", ImageOS: []string{"linux"},
				DefaultImageOS: "linux",
				Images: []Image{{Name: "a:1", OS: "linux"},
					{Name: "nowhere", OS: "linux", Default: true}}},
			Settings: []Setting{
				{Name: "greeting", Type: String, Flag: "greeting",
					Key:      "driver.kit.greeting",
					Commands: EveryCommand, Usage: "a greeting"},
				{Name: "force", Type: Bool, Flag: "force",
					Commands: []string{CmdImagePrepare}, Usage: "re-acquire"},
				{Name: "image-refresh-after", Type: Age,
					Common:   "image_refresh_after",
					Commands: []string{CmdRun}, Usage: "refresh age"},
			},
			Ext:  []ExtCommand{{Path: []string{"echo"}, Usage: "echo its arguments"}},
			Help: map[string]string{CmdDoctor: "Checks nothing."}},
		Preflight: func(context.Context, *driver.Start) error { return nil },
		Run: func(ctx context.Context, start *driver.Start, host driver.Host) ([]string,
			error) {
			if err := host.ClaimRelay(ctx, driver.RelayStarted{
				Claim: driver.ClaimEndpoint{Network: driver.ClaimTCP,
					Address: "127.0.0.1:1"},
				GuestOS: "linux"}); err != nil {
				return nil, err
			}
			if err := host.Started(); err != nil {
				return nil, err
			}
			host.Wait(ctx)
			return []string{"kept-" + start.BuildID}, nil
		},
		Reap: func(_ context.Context, req *ReapRequest) (int, error) {
			if req.BuildID == "failfail" {
				return 0, driver.Fixable("start the runtime",
					"the runtime does not answer")
			}
			return 4, nil
		},
		Doctor: func(_ context.Context, req *DoctorRequest) (bool, error) {
			fmt.Fprintln(req.stdout(), "ok")
			return true, nil
		},
		Setup: func(context.Context, *SetupRequest) error { return errors.New("boom") },
		Prepare: func(_ context.Context, req *PrepareRequest) (string, error) {
			switch {
			case req.Update:
				return "/images/updated/" + req.Source, nil
			case req.ForBuild && req.Source == "nowhere":
				return "", nil
			case req.ForBuild:
				return "/images/" + req.Source, nil
			}
			return "/images/" + req.OS, nil
		},
		PrepareProbe: func(_ context.Context, req *PrepareRequest) (string, error) {
			if req.Source == "" {
				return "/images/the default", nil
			}
			return "", nil
		},
		List: func(context.Context, *ListRequest) (int, error) { return 2, nil },
		Verify: func(context.Context, *VerifyRequest) (int, int, error) {
			return 3, 1,
				nil
		},
		Clean: func(_ context.Context, req *CleanRequest) (int, error) {
			return len(req.KeepIDs), &Error{Code: CodeBusy, Msg: "another clean runs"}
		},
		Attach: func(context.Context, *AttachRequest) (int, error) { return 7, nil },
		Ext: func(_ context.Context, req *ExtRequest, args []string) error {
			v, _ := req.Settings.String("greeting")
			fmt.Fprintln(req.stdout(), strings.Join(append([]string{v}, args...), " "))
			return nil
		},
	}
}

// invoke runs one command of d as a driver process would, with the request
// on stdin (or in the request file), and returns the exit code, stdout and
// the result file's object.
func invoke(t *testing.T, d *Driver, args []string, request string,
	env ...string) (int, string, map[string]any) {
	t.Helper()
	dir := t.TempDir()
	result := filepath.Join(dir, "result.json")
	env = append(env, EnvResult+"="+result)
	stdin := strings.NewReader(request)
	if args[0] == CmdAttach || args[0] == CmdExt {
		reqFile := filepath.Join(dir, "request.json")
		if err := os.WriteFile(reqFile, []byte(request), 0o600); err != nil {
			t.Fatal(err)
		}
		env = append(env, EnvRequest+"="+reqFile)
		stdin = strings.NewReader("")
	}
	var stdout, stderr bytes.Buffer
	code := runMain(d, args, env, stdin, &stdout, &stderr)
	var res map[string]any
	if data, err := os.ReadFile(result); err == nil {
		if err := json.Unmarshal(data, &res); err != nil {
			t.Fatalf("result file %q: %v", data, err)
		}
	}
	return code, stdout.String(), res
}

// DRV-14, DRV-16, DRV-21, DRV-24 to DRV-29, DRV-65, DRV-66: each command is
// dispatched to its function, and its result and exit code are the
// contract's, an error object included.
func TestDispatch(t *testing.T) {
	d := kitDriver(t)
	state := `"state_file": "/s/build.state"`
	for _, tc := range []struct {
		name    string
		args    []string
		request string
		code    int
		result  string
		stdout  string
	}{
		{"reap", []string{CmdReap, "k3v9x2ab"},
			`{"contract":1,"build_id":"k3v9x2ab",` + state + `}`, 0, `{"removed":4}`,
			""},
		{"reap that cannot look", []string{CmdReap, "failfail"},
			`{"contract":1,"build_id":"failfail",` + state + `}`, 1,
			`{"error":{"code":"fixable","fix":"start the runtime",` +
				`"msg":"the runtime does not answer"}}`, ""},
		{"doctor", []string{CmdDoctor}, `{"contract":1}`, 0, `{"blocked":true}`, "ok\n"},
		{"setup", []string{CmdSetup}, `{"contract":1}`, 1,
			`{"error":{"code":"internal","msg":"boom"}}`, ""},
		{"image-prepare", []string{CmdImagePrepare}, `{"contract":1,"os":"linux"}`, 0,
			`{"path":"/images/linux"}`, ""},
		// DRV-88 to DRV-90: a build's image, its probe, and its update. A probe
		// with no for_build still does nothing.
		{"image-prepare for a build", []string{CmdImagePrepare},
			`{"contract":1,"os":"linux","source":"a:1","for_build":true}`, 0,
			`{"path":"/images/a:1"}`, ""},
		{"its update", []string{CmdImagePrepare},
			`{"contract":1,"os":"linux","source":"a:1","for_build":true,"update":true}`, 0,
			`{"path":"/images/updated/a:1"}`, ""},
		{"its probe, not prepared", []string{CmdImagePrepare},
			`{"contract":1,"os":"linux","source":"a:1","for_build":true,"probe":true}`, 0,
			`{"path":""}`, ""},
		{"its probe, the default prepared", []string{CmdImagePrepare},
			`{"contract":1,"os":"linux","for_build":true,"probe":true}`, 0,
			`{"path":"/images/the default"}`, ""},
		{"image-prepare for a build with no path", []string{CmdImagePrepare},
			`{"contract":1,"os":"linux","source":"nowhere","for_build":true}`, 1,
			`{"error":{"code":"internal","msg":"preparing the build's image gave no path"}}`,
			""},
		{"probe of image-prepare", []string{CmdImagePrepare},
			`{"contract":1,"os":"linux","source":"a:1","probe":true}`, 0,
			`{"path":""}`, ""},
		{"image-list", []string{CmdImageList}, `{"contract":1}`, 0, `{"count":2}`, ""},
		{"image-verify", []string{CmdImageVerify}, `{"contract":1}`, 0,
			`{"checked":3,"drift":1}`, ""},
		{"clean busy", []string{CmdClean}, `{"contract":1,"keep_ids":["k3v9x2ab"]}`, 1,
			`{"error":{"code":"busy","msg":"another clean runs"}}`, ""},
		{"attach", []string{CmdAttach, "k3v9x2ab"},
			`{"contract":1,"build_id":"k3v9x2ab",` + state + `}`, 7, `{}`, ""},
		{"ext", []string{CmdExt, "echo", "a"}, `{"contract":1}`, 0, ``, " echo a\n"},
		{"probe of clean", []string{CmdClean}, `{"contract":1,"keep_ids":[],"probe":true}`,
			0,
			`{"removed":0}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, res := invoke(t, d, tc.args, tc.request)
			if code != tc.code {
				t.Errorf("exit %d, want %d", code, tc.code)
			}
			if stdout != tc.stdout {
				t.Errorf("stdout %q, want %q", stdout, tc.stdout)
			}
			got := ""
			if res != nil {
				b, _ := json.Marshal(res)
				got = string(b)
			}
			if got != tc.result {
				t.Errorf("result %s, want %s", got, tc.result)
			}
		})
	}
}

// DRV-21, DRV-23, DRV-69, DRV-70: the exit codes of a request the driver
// cannot take, each with its error object.
func TestRefusals(t *testing.T) {
	d := kitDriver(t)
	d.Setup, d.Prepare, d.PrepareProbe = nil, nil, nil
	for _, tc := range []struct {
		name, command, request string
		code                   int
		errCode                string
	}{
		{"not JSON", CmdDoctor, `not json`, 2, CodeInvalidRequest},
		{"not an object", CmdDoctor, `[1]`, 2, CodeInvalidRequest},
		{"no contract", CmdDoctor, `{}`, 2, CodeInvalidRequest},
		{"wrong field type", CmdDoctor, `{"contract":1,"verbose":"yes"}`, 2,
			CodeInvalidRequest},
		{"missing field", CmdReap, `{"contract":1,"build_id":"k3v9x2ab"}`, 2,
			CodeInvalidRequest},
		{"bad build ID", CmdReap, `{"contract":1,"build_id":"X","state_file":"/s"}`, 2,
			CodeInvalidRequest},
		{"no common version", CmdDoctor, `{"contract":99}`, 4, CodeUnsupportedContract},
		{"not listed", CmdSetup, `{"contract":1}`, 3, CodeUnsupportedCommand},
		// DRV-21: a command the driver does not list exits 3 whatever its
		// request lacks; image-prepare's requires os.
		{"not listed, a field missing", CmdImagePrepare, `{"contract":1}`, 3,
			CodeUnsupportedCommand},
		{"not a command", "frobnicate", `{"contract":1}`, 3, CodeUnsupportedCommand},
		{"undeclared flag", CmdDoctor, `{"contract":1,"args":["--nope=1"]}`, 1,
			CodeFixable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, _, res := invoke(t, d, []string{tc.command}, tc.request)
			if code != tc.code {
				t.Errorf("exit %d, want %d", code, tc.code)
			}
			e, _ := res["error"].(map[string]any)
			if e["code"] != tc.errCode {
				t.Errorf("error %v, want code %s", res, tc.errCode)
			}
		})
	}
}

// DRV-34: ext started with no request runs with no config file and the
// defaults, and does not exit 2.
func TestExtWithoutRequest(t *testing.T) {
	d := kitDriver(t)
	var stdout bytes.Buffer
	code := runMain(d, []string{CmdExt, "echo", "x"}, []string{}, strings.NewReader(""),
		&stdout, io.Discard)
	if code != 0 || stdout.String() != " echo x\n" {
		t.Errorf("exit %d, stdout %q", code, stdout.String())
	}
}

// contractSchema is the definition def of the contract's schema.
func contractSchema(t *testing.T, def string) *jsonschema.Schema {
	t.Helper()
	data, err := os.ReadFile("../../specs/driver-contract/v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	m, _ := doc.(map[string]any)
	id, _ := m["$id"].(string)
	c := jsonschema.NewCompiler()
	if err := c.AddResource(id, doc); err != nil {
		t.Fatal(err)
	}
	sch, err := c.Compile(id + "#/$defs/" + def)
	if err != nil {
		t.Fatal(err)
	}
	return sch
}

// DRV-36, DRV-37: describe is built from the Go value, is one JSON object
// valid against the schema, and is the same each time.
func TestDescribeMatchesSchema(t *testing.T) {
	sch := contractSchema(t, "describe")
	minimal := &Driver{Describe: Describe{Name: "min", Version: "0",
		Guests:       []string{"vm:linux/arm64"},
		Capabilities: Capabilities{Keep: "none"}},
		Run: func(context.Context, *driver.Start, driver.Host) ([]string,
			error) {
			return nil, nil
		},
		Reap: func(context.Context, *ReapRequest) (int, error) { return 0, nil }}
	for name, d := range map[string]*Driver{"every command": kitDriver(t),
		"minimal": minimal} {
		t.Run(name, func(t *testing.T) {
			var out1, out2 bytes.Buffer
			if code := runMain(d, []string{CmdDescribe}, nil, nil, &out1,
				io.Discard); code != 0 {
				t.Fatalf("describe exit %d", code)
			}
			runMain(d, []string{CmdDescribe}, nil, nil, &out2, io.Discard)
			if out1.String() != out2.String() {
				t.Error("describe differs between two calls")
			}
			if strings.Count(out1.String(), "\n") != 1 {
				t.Errorf("describe prints %q, want one line", out1.String())
			}
			// Only a driver that still sets the capability prints it.
			if got := strings.Contains(out1.String(), `"containerfile"`); got !=
				(d.Describe.Capabilities.Containerfile != "") {
				t.Errorf("describe prints containerfile: %v: %s", got, out1.String())
			}
			v, err := jsonschema.UnmarshalJSON(&out1)
			if err != nil {
				t.Fatal(err)
			}
			if err := sch.Validate(v); err != nil {
				t.Errorf("describe is not valid: %v", err)
			}
		})
	}
	var desc Description
	var out bytes.Buffer
	runMain(kitDriver(t), []string{CmdDescribe}, nil, nil, &out, io.Discard)
	if err := json.Unmarshal(out.Bytes(), &desc); err != nil {
		t.Fatal(err)
	}
	want := `[{"name":"greeting","value":true,` +
		`"commands":["run","doctor","setup","image-prepare","clean"],` +
		`"usage":"a greeting"},` +
		`{"name":"force","value":false,"commands":["image-prepare"],"usage":"re-acquire"}]`
	if b, _ := json.Marshal(desc.Flags); string(b) != want {
		t.Errorf("flags %s\nwant %s", b, want)
	}
	if len(desc.Keys) != 2 || desc.Keys[1].Key != "driver.image_refresh_after" ||
		desc.Keys[0].Commands[len(desc.Keys[0].Commands)-1] != CmdExt {
		t.Errorf("keys %+v", desc.Keys)
	}
}

// DRV-C1, DRV-37: describe refuses what it could not report truthfully.
func TestDescribeRefuses(t *testing.T) {
	for name, edit := range map[string]func(*Driver){
		"reserved flag": func(d *Driver) {
			d.Describe.Settings = append(d.Describe.Settings, Setting{Name: "o",
				Type: String,
				Flag: "output", Commands: []string{CmdRun}, Usage: "u"})
		},
		"flag of a command not listed": func(d *Driver) {
			d.Setup = nil
			d.Describe.Settings = append(d.Describe.Settings, Setting{Name: "s",
				Type: Int,
				Flag: "slots", Commands: []string{CmdSetup}, Usage: "u"})
		},
		"shell without attach": func(d *Driver) { d.Attach = nil },
		"ext without commands": func(d *Driver) { d.Describe.Ext = nil },
		"image_os without prepare": func(d *Driver) {
			d.Prepare = nil
			d.Describe.Settings = d.Describe.Settings[:1]
		},
		"no reap": func(d *Driver) { d.Reap = nil },
		// DRV-87, and an image that a build could not ask about first.
		"an image of a system not in image_os": func(d *Driver) {
			d.Describe.Capabilities.Images[0].OS = "windows"
		},
		"an image given twice": func(d *Driver) {
			d.Describe.Capabilities.Images[1].Name = "a:1"
		},
		"two default images for a system": func(d *Driver) {
			d.Describe.Capabilities.Images[0].Default = true
		},
		"an image's name that is a path": func(d *Driver) {
			d.Describe.Capabilities.Images[0].Name = "./a:1"
		},
		"images without a probe": func(d *Driver) { d.PrepareProbe = nil },
		"a compatible entry that is neither a shape nor a binary entry": func(d *Driver) {
			d.Describe.Capabilities.RelayShapes = []string{"self-built"}
		},
		"a compatible entry of no architecture a binary entry names": func(d *Driver) {
			d.Describe.Capabilities.RelayShapes = []string{"binary:linux/x86_64"}
		},
		"a compatible entry twice": func(d *Driver) {
			d.Describe.Capabilities.RelayShapes = []string{"binary:linux/native",
				"binary:linux/native"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := kitDriver(t)
			edit(d)
			var out bytes.Buffer
			if code := runMain(d, []string{CmdDescribe}, nil, nil, &out,
				io.Discard); code == 0 {
				t.Errorf("describe exit 0: %s", out.String())
			}
		})
	}
}

// DRV-36, DRV-37: describe reports the contract versions the kit speaks, the
// platform this binary is built for, and the driver's guests and external as
// it gives them, with no external for a driver that gives none.
func TestDescribeStatement(t *testing.T) {
	d := kitDriver(t)
	for want, external := range map[string]*External{
		`[1] "` + runtime.GOOS + "/" + runtime.GOARCH +
			`" ["container:linux/arm64"] {"executables":["finch"],` +
			`"services":["WardenHyperV"],"instructions":"https://example.com/get"}`: {
			Executables: []string{"finch"}, Services: []string{"WardenHyperV"},
			Instructions: "https://example.com/get"},
		`[1] "` + runtime.GOOS + "/" + runtime.GOARCH +
			`" ["container:linux/arm64"] `: nil,
	} {
		d.Describe.External = external
		var out bytes.Buffer
		if code := runMain(d, []string{CmdDescribe}, nil, nil, &out, io.Discard); code != 0 {
			t.Fatalf("describe exit %d", code)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		// As strings: how fmt prints an absent raw message differs between Go
		// releases.
		s := strings.Join([]string{string(got["spec_version"]), string(got["host"]),
			string(got["guests"]), string(got["external"])}, " ")
		if s != want {
			t.Errorf("describe states %s\nwant %s", s, want)
		}
	}
}

// A driver's statement for the platform it runs on is what its describe
// prints, member for member; asked for another platform it differs in host
// alone; and a host that is no platform is refused. It is what a release takes
// for a file its own machine cannot run.
func TestStatementIsDescribes(t *testing.T) {
	d := kitDriver(t)
	d.Describe.External = &External{Executables: []string{"finch"},
		Instructions: "https://example.com/get"}
	own := runtime.GOOS + "/" + runtime.GOARCH
	stated, err := d.Describe.Statement(own)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := runMain(d, []string{CmdDescribe}, nil, nil, &out, io.Discard); code != 0 {
		t.Fatalf("describe exit %d", code)
	}
	var described Statement
	if err := json.Unmarshal(out.Bytes(), &described); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&described, stated) {
		t.Errorf("describe states %+v, the statement for %s is %+v", described, own, stated)
	}
	other, err := d.Describe.Statement("plan9/mips")
	if err != nil {
		t.Fatal(err)
	}
	if other.Host != "plan9/mips" {
		t.Errorf("host %q, want the one asked for", other.Host)
	}
	other.Host = own
	if !reflect.DeepEqual(other, stated) {
		t.Errorf("another host's statement is %+v, want %+v but for host", other, stated)
	}
	if _, err := d.Describe.Statement("linux"); err == nil ||
		!strings.Contains(err.Error(), `host: "linux" is not a platform`) {
		t.Errorf("the host linux gives %v, want its refusal", err)
	}
}

// The kit refuses to describe a driver whose statement is not of the form
// the contract gives, naming the field and the value.
func TestDescribeRefusesStatement(t *testing.T) {
	many := make([]string, maxStated+1)
	for i := range many {
		many[i] = fmt.Sprintf("p%d", i)
	}
	guest := []string{"vm:linux/arm64"}
	for name, tc := range map[string]struct {
		guests   []string
		external *External
		want     string
	}{
		"no guest": {nil, nil, "guests is empty"},
		"a guest twice": {[]string{"vm:linux/arm64", "vm:linux/arm64"}, nil,
			`guests: "vm:linux/arm64" is given twice`},
		"a guest with no kind": {[]string{"linux/arm64"}, nil, `guests: "linux/arm64" is not`},
		"a guest with no architecture": {[]string{"vm:linux"}, nil,
			`guests: "vm:linux" is not`},
		"a guest of another kind": {[]string{"jail:freebsd/arm64"}, nil,
			`guests: "jail:freebsd/arm64" is not`},
		"a program's path": {guest, &External{Executables: []string{"/usr/bin/qemu-img"}},
			`external.executables: "/usr/bin/qemu-img" is not`},
		"a program twice": {guest, &External{Executables: []string{"finch", "finch"}},
			`external.executables: "finch" is given twice`},
		"a service with a space": {guest, &External{Services: []string{"Warden HyperV"}},
			`external.services: "Warden HyperV" is not`},
		"too many programs": {guest, &External{Executables: many},
			"external.executables has 65 values"},
		"an http URL": {guest, &External{Instructions: "http://example.com/get"},
			`external.instructions: "http://example.com/get" is not`},
		"a URL with no host": {guest, &External{Instructions: "https:///get"},
			`external.instructions: "https:///get" is not`},
		"a URL too long": {guest, &External{
			Instructions: "https://example.com/" + strings.Repeat("a", maxInstructions)},
			"external.instructions has 2068 bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			d := kitDriver(t)
			d.Describe.Guests, d.Describe.External = tc.guests, tc.external
			if _, err := d.Description(); err == nil ||
				!strings.Contains(err.Error(), tc.want) {
				t.Errorf("Description() = %v, want an error with %q", err, tc.want)
			}
		})
	}
}

// ErrorObject maps a fixable error with its fix, an *Error as it is, and
// anything else as internal; their exit codes are the contract's.
func TestErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want Error
		code int
	}{
		{driver.Fixable("do x", "y is wrong"), Error{Code: CodeFixable, Msg: "y is wrong",
			Fix: "do x"}, 1},
		{fmt.Errorf("wrapped: %w", driver.Fixable("f", "m")), Error{Code: CodeFixable,
			Msg: "m", Fix: "f"}, 1},
		{errors.New("boom"), Error{Code: CodeInternal, Msg: "boom"}, 1},
		{&Error{Code: CodeBusy, Msg: "b"}, Error{Code: CodeBusy, Msg: "b"}, 1},
		{&Error{Code: CodeInvalidRequest, Msg: "i"}, Error{Code: CodeInvalidRequest,
			Msg: "i"}, 2},
	} {
		got := ErrorObject(tc.err)
		if got.Code != tc.want.Code || got.Msg != tc.want.Msg || got.Fix != tc.want.Fix {
			t.Errorf("ErrorObject(%v) = %+v, want %+v", tc.err, got, tc.want)
		}
		if exitCode(got.Code) != tc.code {
			t.Errorf("exit code of %s = %d, want %d", got.Code, exitCode(got.Code),
				tc.code)
		}
	}
}

// runPipe starts run of d in this process over pipes and returns the
// orchestrator's ends.
func runPipe(t *testing.T, d *Driver) (in io.WriteCloser, out *bufio.Reader, done <-chan int) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ch := make(chan int, 1)
	go func() {
		code := runMain(d, []string{CmdRun}, []string{}, inR, outW, io.Discard)
		_ = outW.Close()
		ch <- code
	}()
	return inW, bufio.NewReader(outR), ch
}

const startLine = `{"type":"start","contract":1,"build_id":"k3v9x2ab","mode":"build",` +
	`"claim_token":"t","guest_os":"linux","context_dir":"/c","build_script":"/s/b.sh",` +
	`"diagnostics_dir":"/o","state_file":"/l/s.state","args":[]}` + "\n"

func readType(t *testing.T, r *bufio.Reader) string {
	t.Helper()
	line, err := r.ReadString('\n')
	if err != nil {
		t.Fatalf("reading a message: %v", err)
	}
	var m struct{ Type string }
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("%q is not a message: %v", line, err)
	}
	return m.Type
}

// DRV-45, DRV-47, DRV-49: the messages of a build, in order.
func TestRunSequence(t *testing.T) {
	in, out, done := runPipe(t, kitDriver(t))
	_, _ = io.WriteString(in, startLine)
	if got := readType(t, out); got != "relay-started" {
		t.Fatalf("first message %s", got)
	}
	_, _ = io.WriteString(in, `{"type":"unknown-type"}`+"\n"+`{"type":"claimed"}`+"\n")
	if got := readType(t, out); got != "environment-started" {
		t.Fatalf("second message %s", got)
	}
	_, _ = io.WriteString(in, `{"type":"stop","reason":"completed","detail":"x"}`+"\n")
	line, _ := out.ReadString('\n')
	if line != `{"type":"stopped","kept":["kept-k3v9x2ab"]}`+"\n" {
		t.Errorf("last message %q", line)
	}
	if code := <-done; code != 0 {
		t.Errorf("exit %d", code)
	}
}

// DRV-50: the end of input is a stop, and cancels the build's context; a
// run whose input ends before start writes nothing.
func TestRunEndOfInput(t *testing.T) {
	var sawCancel bool
	d := kitDriver(t)
	d.Run = func(ctx context.Context, _ *driver.Start, host driver.Host) ([]string, error) {
		if err := host.ClaimRelay(ctx, driver.RelayStarted{GuestOS: "linux",
			Claim: driver.ClaimEndpoint{Network: "tcp",
				Address: "127.0.0.1:1"}}); err == nil {
			return nil, errors.New("claimed with no claimed message")
		}
		if reason := host.Wait(ctx); reason != driver.StopInterrupted {
			return nil, fmt.Errorf("Wait = %q", reason)
		}
		<-ctx.Done()
		sawCancel = true
		return nil, nil
	}
	in, out, done := runPipe(t, d)
	_, _ = io.WriteString(in, startLine)
	if got := readType(t, out); got != "relay-started" {
		t.Fatalf("first message %s", got)
	}
	_ = in.Close()
	if got := readType(t, out); got != "stopped" {
		t.Errorf("last message %s", got)
	}
	if code := <-done; code != 0 || !sawCancel {
		t.Errorf("exit %d, context cancelled %v", code, sawCancel)
	}

	var stdout bytes.Buffer
	if code := runMain(d, []string{CmdRun}, nil, strings.NewReader(""), &stdout,
		io.Discard); code != 0 || stdout.Len() != 0 {
		t.Errorf("run with no start: exit %d, stdout %q", code, stdout.String())
	}
}

// DRV-30, DRV-32, DRV-68: a probe of run answers with one message, failed
// with a fixable error for a bad value, without calling Run.
func TestRunProbe(t *testing.T) {
	d := kitDriver(t)
	d.Run = nil
	d.Describe.Commands = []string{CmdRun, CmdReap}
	d.Describe.Capabilities.Shell = false
	d.Describe.Capabilities.ImageOS = nil
	d.Describe.Ext = nil
	d.Describe.Settings = d.Describe.Settings[:1]
	probe := `{"type":"start","contract":1,"probe":true,"mode":"build","guest_os":"linux",` +
		`"context_dir":"/c","args":%s}` + "\n"
	var out bytes.Buffer
	if code := runMain(d, []string{CmdRun}, nil, strings.NewReader(fmt.Sprintf(probe, `[]`)),
		&out, io.Discard); code != 0 || out.String() != `{"type":"stopped"}`+"\n" {
		t.Errorf("probe: exit %d, %q", code, out.String())
	}
	out.Reset()
	code := runMain(d, []string{CmdRun}, nil,
		strings.NewReader(fmt.Sprintf(probe, `["--bogus=1"]`)), &out, io.Discard)
	if code != 1 || !strings.Contains(out.String(), `"code":"fixable"`) ||
		!strings.Contains(out.String(), "--bogus=1") {
		t.Errorf("probe with an undeclared flag: exit %d, %q", code, out.String())
	}
	out.Reset()
	bad := strings.Replace(fmt.Sprintf(probe, `[]`), `"probe":true`,
		`"probe":true,"build_id":"k3v9x2ab"`, 1)
	if code := runMain(d, []string{CmdRun}, nil, strings.NewReader(bad), &out,
		io.Discard); code != 2 {
		t.Errorf("probe with a build ID: exit %d, %q", code, out.String())
	}
}

// DRV-88, DRV-90, DRV-91: requests about a build's image that the orchestrator
// may not send are invalid, and an image to come reaches the driver's checks.
func TestBuildImageRequests(t *testing.T) {
	d := kitDriver(t)
	for name, request := range map[string]string{
		"a name not listed":          `"os":"linux","source":"b:1","for_build":true`,
		"a name of another system":   `"os":"windows","source":"a:1","for_build":true`,
		"no default for the system":  `"os":"windows","for_build":true`,
		"an update for no build":     `"os":"linux","source":"a:1","update":true`,
		"a probe of an unlisted one": `"os":"linux","source":"b:1","for_build":true,"probe":true`,
	} {
		code, _, res := invoke(t, d, []string{CmdImagePrepare}, `{"contract":1,`+request+`}`)
		if e, _ := res["error"].(map[string]any); code != 2 || e["code"] != CodeInvalidRequest {
			t.Errorf("%s: exit %d, %v", name, code, res)
		}
	}

	var pending bool
	d.Preflight = func(_ context.Context, s *driver.Start) error {
		pending = s.ImagePending
		return nil
	}
	start := func(fields string) (int, string) {
		var out bytes.Buffer
		code := runMain(d, []string{CmdRun}, nil, strings.NewReader(`{"type":"start",`+
			`"contract":1,"mode":"build","guest_os":"linux","context_dir":"/c",`+fields+
			"}\n"), &out, io.Discard)
		return code, out.String()
	}
	if code, out := start(`"probe":true,"image_pending":true`); code != 0 || !pending {
		t.Errorf("a probe with an image to come: exit %d, pending %v, %s", code, pending, out)
	}
	if code, out := start(`"probe":true,"image":"/i","image_pending":true`); code != 2 {
		t.Errorf("an image to come beside an image: exit %d, %s", code, out)
	}
}

// strayDriver prints to its stdout, and starts a child that prints to the
// stdout it inherits, during run.
func strayDriver() *Driver {
	return &Driver{Describe: Describe{Name: "stray", Version: "0",
		Guests:       []string{"vm:linux/arm64"},
		Capabilities: Capabilities{Keep: "none", Containerfile: "ignore"}},
		Run: func(ctx context.Context, _ *driver.Start, host driver.Host) ([]string,
			error) {
			fmt.Println("stray line")
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), testDriverEnv+"=child")
			cmd.Stdout = os.Stdout
			if err := cmd.Run(); err != nil {
				return nil, err
			}
			host.Wait(ctx)
			return nil, nil
		},
		Reap: func(context.Context, *ReapRequest) (int, error) { return 0, nil }}
}

// DRV-16, DRV-39: during run nothing but messages reaches stdout; the
// driver's and its child's prints go to stderr.
func TestRunRedirectsStdout(t *testing.T) {
	cmd := exec.Command(os.Args[0], CmdRun)
	cmd.Env = append(os.Environ(), testDriverEnv+"=stray")
	cmd.Stdin = strings.NewReader(startLine)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v; stderr %s", err, stderr.String())
	}
	if stdout.String() != `{"type":"stopped"}`+"\n" {
		t.Errorf("stdout %q, want only the stopped message", stdout.String())
	}
	for _, want := range []string{"stray line", "child stray line"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr %q lacks %q", stderr.String(), want)
		}
	}
}

// teardownDriver reports its relay, then, once its input has ended, writes
// to its closed stdout and stderr many times before it marks its teardown
// done in the file DRIVERCMD_TEST_MARK names.
func teardownDriver() *Driver {
	return &Driver{Describe: Describe{Name: "teardown", Version: "0",
		Guests:       []string{"vm:linux/arm64"},
		Capabilities: Capabilities{Keep: "none", Containerfile: "ignore"}},
		Run: func(ctx context.Context, _ *driver.Start, host driver.Host) ([]string,
			error) {
			_ = host.ClaimRelay(ctx, driver.RelayStarted{GuestOS: "linux",
				Claim: driver.ClaimEndpoint{Network: "tcp",
					Address: "127.0.0.1:1"}})
			// Wait returns when stdin ends, which the test closes only
			// after stdout and stderr, so both are closed by now.
			host.Wait(ctx)
			for range 100 {
				fmt.Fprintln(os.Stderr, "tearing down")
				host.Exited(driver.ExitedBuild, "tearing down")
			}
			return nil, os.WriteFile(os.Getenv("DRIVERCMD_TEST_MARK"), []byte("done"),
				0o600)
		},
		Reap: func(context.Context, *ReapRequest) (int, error) { return 0, nil }}
}

// DRV-51: with stdin, stdout and stderr all closed, as a killed orchestrator
// leaves them, the driver still completes its teardown.
func TestRunTeardownWithClosedOutput(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "mark")
	cmd := exec.Command(os.Args[0], CmdRun)
	cmd.Env = append(os.Environ(), testDriverEnv+"=teardown", "DRIVERCMD_TEST_MARK="+mark)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(stdin, startLine)
	if got := readType(t, bufio.NewReader(stdout)); got != "relay-started" {
		t.Fatalf("first message %s", got)
	}
	// Close the driver's output first and its input last, so the
	// teardown it starts when stdin ends always writes to closed pipes.
	_ = stdout.Close()
	_ = stderr.Close()
	_ = stdin.Close()
	_ = cmd.Wait()
	if data, err := os.ReadFile(mark); err != nil || string(data) != "done" {
		t.Errorf("teardown did not complete: %q, %v", data, err)
	}
}

// DRV-61: the state file is written atomically, read back, absent when not
// written, and refused over 64 KiB.
func TestStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "build-kit-k3v9x2ab.state")
	var got struct{ Runtime string }
	if found, err := LoadState(path, &got); found || err != nil {
		t.Fatalf("LoadState of nothing = %v, %v", found, err)
	}
	if err := SaveState(path, struct{ Runtime string }{"podman"}); err != nil {
		t.Fatal(err)
	}
	if found, err := LoadState(path, &got); !found || err != nil || got.Runtime != "podman" {
		t.Fatalf("LoadState = %v, %v, %+v", found, err, got)
	}
	if err := SaveState(path, strings.Repeat("x", MaxStateFile)); err == nil {
		t.Error("SaveState wrote more than 64 KiB")
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("the directory holds %d files, want the state file only", len(entries))
	}
}

// relayDriver is a driver with two compatible entries that lists the relay's
// five common keys and offers a further check of its own.
func relayDriver() *Driver {
	return &Driver{Describe: Describe{Name: "rel", Version: "0",
		Guests: []string{"vm:linux/arm64"},
		Capabilities: Capabilities{Keep: "none", Containerfile: "ignore",
			RelayShapes: []string{"conformance-shape/v1", "binary:linux/native"}},
		RelayChecks: []string{"cosign"},
		Settings: []Setting{
			{Name: "shapes", Type: StringList, Common: "relay_shapes",
				Commands: []string{CmdRun},
				Usage:    "default [\"binary:linux/native\"]"},
			{Name: "source", Type: String, Common: "relay_source",
				Commands: []string{CmdRun}, Usage: "default: the release"},
			{Name: "verify", Type: String, Common: "relay_verify",
				Commands: []string{CmdRun}, Usage: "none (default), manifest, " +
					"sha256:<hex>, or cosign"},
			{Name: "relay-memory", Type: Int, Common: "relay_memory_mb",
				Commands: []string{CmdRun, CmdDoctor, CmdReap}, Usage: "MiB"},
			{Name: "relay-cpus", Type: Int, Common: "relay_cpus",
				Commands: []string{CmdRun, CmdDoctor, CmdReap}, Usage: "CPUs"},
		}},
		Doctor: func(context.Context, *DoctorRequest) (bool, error) { return false, nil },
		Run: func(context.Context, *driver.Start, driver.Host) ([]string, error) {
			return nil, nil
		},
		Reap: func(context.Context, *ReapRequest) (int, error) { return 0, nil }}
}

// describe reports the compatible entries and the five keys with the types
// the contract gives them, and is valid against the schema (DRV-71, DRV-C4).
func TestDescribeRelayShapes(t *testing.T) {
	var out bytes.Buffer
	if code := runMain(relayDriver(), []string{CmdDescribe}, nil, nil, &out,
		io.Discard); code != 0 {
		t.Fatalf("describe exit %d", code)
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if err := contractSchema(t, "describe").Validate(v); err != nil {
		t.Errorf("describe is not valid: %v", err)
	}
	var desc Description
	if err := json.Unmarshal(out.Bytes(), &desc); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(desc.Capabilities.RelayShapes,
		[]string{"conformance-shape/v1", "binary:linux/native"}) {
		t.Errorf("relay_shapes %v", desc.Capabilities.RelayShapes)
	}
	types := map[string]string{}
	for _, k := range desc.Keys {
		types[k.Key] = k.Type
	}
	want := map[string]string{"driver.relay_shapes": "array",
		"driver.relay_source": "string", "driver.relay_verify": "string",
		"driver.relay_memory_mb": "integer", "driver.relay_cpus": "integer"}
	if !maps.Equal(types, want) {
		t.Errorf("keys %v, want %v", types, want)
	}
}

// The relay's keys are read with every common key's precedence and checked
// at DRV-C7's points: an entry that is not literally a compatible entry
// (binary:linux/amd64 against a declared binary:linux/native), a repeat, a
// relay_verify that is no check, and a value of the wrong type are each a
// FixableError naming the file and the key (DRV-C13 to DRV-C15).
func TestRelayKeys(t *testing.T) {
	d := relayDriver()
	relay := RelayKeys{Compatible: d.Describe.Capabilities.RelayShapes,
		Checks: d.Describe.RelayChecks}
	resolve := func(body string) (driver.Settings, error) {
		return ResolveRelay("rel", d.Describe.Settings, relay, CmdRun, nil,
			writeFile(t, body), nil)
	}
	set, err := resolve("[driver]\nrelay_shapes = [\"conformance-shape/v1\"]\n" +
		"relay_verify = \"manifest\"\n[driver.rel]\n" +
		"relay_shapes = [\"binary:linux/native\", \"conformance-shape/v1\"]\n" +
		"relay_source = \"https://mirror.example/relay/\"\n")
	if err != nil {
		t.Fatal(err)
	}
	var shapes []string
	if ok, err := set.Decode("shapes", &shapes); !ok || err != nil ||
		!slices.Equal(shapes, []string{"binary:linux/native", "conformance-shape/v1"}) {
		t.Errorf("relay_shapes %v, %v, %v: want the driver's own table's", shapes, ok, err)
	}
	if v, _ := set.String("verify"); v != "manifest" {
		t.Errorf("relay_verify %q, want [driver]'s", v)
	}
	if v, _ := set.String("source"); v != "https://mirror.example/relay/" {
		t.Errorf("relay_source %q", v)
	}
	// An unset relay_verify is not set at all, so a driver takes the
	// default none without parsing a value.
	unset, err := resolve("[driver]\nrelay_source = \"https://mirror.example/relay/\"\n")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := unset.String("verify"); ok {
		t.Errorf("relay_verify unset reads as set to %q, want unset (none)", v)
	}
	for _, ok := range []string{"none", "cosign", "sha256:" + strings.Repeat("ab", 32)} {
		if _, err := resolve("[driver]\nrelay_verify = \"" + ok + "\"\n"); err != nil {
			t.Errorf("relay_verify %s: %v", ok, err)
		}
	}
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"an undeclared entry", "[driver]\nrelay_shapes = [\"other/v1\"]\n",
			[]string{"[driver] relay_shapes", `"other/v1"`, "conformance-shape/v1",
				"binary:linux/native"}},
		{"a concrete architecture against native",
			"[driver.rel]\nrelay_shapes = [\"binary:linux/amd64\"]\n",
			[]string{"[driver.rel] relay_shapes", `"binary:linux/amd64"`,
				"binary:linux/native"}},
		{"a repeat", "[driver]\nrelay_shapes = [\"binary:linux/native\", " +
			"\"binary:linux/native\"]\n",
			[]string{"[driver] relay_shapes", "given twice"}},
		{"a relay_verify that is no check", "[driver]\nrelay_verify = \"signature\"\n",
			[]string{"[driver] relay_verify", `"signature"`}},
		{"an empty relay_verify", "[driver]\nrelay_verify = \"\"\n",
			[]string{"[driver] relay_verify", `""`}},
		{"an empty relay_verify in the driver's table",
			"[driver.rel]\nrelay_verify = \"\"\n",
			[]string{"[driver.rel] relay_verify", `""`}},
		{"a sha256 in upper case", "[driver]\nrelay_verify = \"sha256:" +
			strings.Repeat("AB", 32) + "\"\n", []string{"[driver] relay_verify"}},
		{"a relay_source that is not a string", "[driver]\nrelay_source = 7\n",
			[]string{"[driver] relay_source", "want a string"}},
		{"a relay_shapes that is not an array", "[driver]\nrelay_shapes = " +
			"\"binary:linux/native\"\n",
			[]string{"[driver] relay_shapes", "want an array of strings"}},
		{"a relay_shapes holding a number", "[driver]\nrelay_shapes = [1]\n",
			[]string{"[driver] relay_shapes", "want an array of strings"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := resolve(tc.body)
			fixable(t, err, append(tc.want, "warden.toml")...)
		})
	}
	// With no compatible entries declared, every entry is refused.
	_, err = Resolve("rel", d.Describe.Settings, CmdRun, nil,
		writeFile(t, "[driver]\nrelay_shapes = [\"binary:linux/native\"]\n"), nil)
	fixable(t, err, "(none)")
}

// The relay VM's two sizes are read apart, each from the driver's own table
// before [driver] (DRV-C8), and one nobody sets is not set at all, so that the
// driver's default stands and 0 never means it.
func TestRelayVMKeys(t *testing.T) {
	d := relayDriver()
	for _, tc := range []struct {
		name, body               string
		memory, cpus             int // 0 is not set
		memorySource, cpusSource string
	}{
		{"[driver]", "[driver]\nrelay_memory_mb = 1024\nrelay_cpus = 4\n", 1024, 4,
			"[driver] relay_memory_mb", "[driver] relay_cpus"},
		{"the driver's own table", "[driver.rel]\nrelay_memory_mb = 1024\n" +
			"relay_cpus = 4\n", 1024, 4,
			"[driver.rel] relay_memory_mb", "[driver.rel] relay_cpus"},
		{"one in each", "[driver]\nrelay_memory_mb = 1024\nrelay_cpus = 4\n" +
			"[driver.rel]\nrelay_cpus = 2\n", 1024, 2,
			"[driver] relay_memory_mb", "[driver.rel] relay_cpus"},
		{"memory alone", "[driver]\nrelay_memory_mb = 1\n", 1, 0,
			"[driver] relay_memory_mb", ""},
		{"CPUs alone", "[driver]\nrelay_cpus = 1\n", 0, 1, "", "[driver] relay_cpus"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := writeFile(t, tc.body)
			set, err := Resolve("rel", d.Describe.Settings, CmdRun, nil, file, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, k := range []struct {
				name, source string
				want         int
			}{{"relay-memory", tc.memorySource, tc.memory},
				{"relay-cpus", tc.cpusSource, tc.cpus}} {
				source := ""
				if k.source != "" {
					source = file + " " + k.source
				}
				if n, ok := set.Int(k.name); n != k.want || ok != (k.want != 0) ||
					set.Source(k.name) != source {
					t.Errorf("%s = %d, %v from %q; want %d from %q", k.name, n, ok,
						set.Source(k.name), k.want, source)
				}
			}
		})
	}
}

// A size that is no whole number of at least 1 is refused in run's probe and
// in doctor, before any function of the driver's (DRV-C15, DRV-C16, DRV-C7),
// and never by reap, which a bad file must not stop (DRV-C10).
func TestRelayVMKeysRefused(t *testing.T) {
	const cpusFix = "set it to 1 or more, or remove it for the default"
	const memoryFix = "set it to at least what the relay release states, or remove it " +
		"to use that"
	for _, tc := range []struct{ table, key, value, msg, fix string }{
		{"driver", "relay_cpus", "0", "0 is below the floor of 1, the fewest CPUs a " +
			"relay VM runs with", cpusFix},
		{"driver.rel", "relay_cpus", "-2", "-2 is below the floor of 1, the fewest " +
			"CPUs a relay VM runs with", cpusFix},
		{"driver", "relay_cpus", `"4"`, "want an integer, not a string",
			"set it to an integer"},
		{"driver", "relay_memory_mb", "0", "0 is no amount of memory: it is in MiB, " +
			"and at least what the relay release states", memoryFix},
		{"driver.rel", "relay_memory_mb", "-512", "-512 is no amount of memory: it is " +
			"in MiB, and at least what the relay release states", memoryFix},
		{"driver.rel", "relay_memory_mb", `"1024"`, "want an integer, not a string",
			"set it to an integer"},
	} {
		t.Run(tc.table+" "+tc.key+" "+tc.value, func(t *testing.T) {
			file := writeFile(t, "["+tc.table+"]\n"+tc.key+" = "+tc.value+"\n")
			d, called := relayDriver(), false
			d.Preflight = func(context.Context, *driver.Start) error {
				called = true
				return nil
			}
			d.Doctor = func(context.Context, *DoctorRequest) (bool, error) {
				called = true
				return false, nil
			}
			call := func(command string) error {
				_, err := Call(context.Background(), d, command, &Request{
					Contract: 1, ConfigFile: file, Environ: []string{},
					Start: &driver.Start{Contract: 1, Probe: true, GuestOS: "linux",
						ConfigFile: file}}, nil)
				return err
			}
			want := file + " [" + tc.table + "] " + tc.key + ": " + tc.msg
			for _, command := range []string{CmdRun, CmdDoctor} {
				var fe *driver.FixableError
				if err := call(command); !errors.As(err, &fe) || fe.Msg != want ||
					fe.Fix != tc.fix {
					t.Errorf("%s: %#v, want %q and %q", command, err, want, tc.fix)
				}
			}
			if called {
				t.Error("the driver's function was called")
			}
			if err := call(CmdReap); err != nil {
				t.Errorf("reap: %v", err)
			}
		})
	}
}

// Listing one of the relay VM's keys without the other is the driver's own
// defect, so describe fails and the error is not the user's to fix (DRV-72).
func TestDescribeRelayVMKeysTogether(t *testing.T) {
	for _, drop := range []string{"relay_memory_mb", "relay_cpus"} {
		d := relayDriver()
		d.Describe.Settings = slices.DeleteFunc(d.Describe.Settings,
			func(s Setting) bool { return s.Common == drop })
		_, err := d.Description()
		var fe *driver.FixableError
		if err == nil || errors.As(err, &fe) ||
			!strings.Contains(err.Error(), "without the other") {
			t.Errorf("without %s: %v", drop, err)
		}
	}
}

// DRV-84: a start whose guest_os the driver does not list, or that carries
// none, is refused with a fixable error naming the value, in a probe and in
// a build, before Preflight and Run are called; a listed one reaches them;
// and a flag the driver does not declare is still reported first.
func TestCallChecksGuest(t *testing.T) {
	for _, tc := range []struct {
		name, guest string
		probe       bool
		args        []string
		want        string // "" when the driver's function is reached
	}{
		{"listed, probe", "linux", true, nil, ""},
		{"listed, build", "linux", false, nil, ""},
		{"unlisted, probe", "plan9", true, nil,
			`guest_os "plan9" is not one this driver runs (linux)`},
		{"unlisted, build", "plan9", false, nil,
			`guest_os "plan9" is not one this driver runs (linux)`},
		{"none, probe", "", true, nil, `guest_os "" is not one this driver runs (linux)`},
		{"none, build", "", false, nil, `guest_os "" is not one this driver runs (linux)`},
		{"a bad flag comes first", "plan9", true, []string{"--undeclared=1"},
			"--undeclared"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			d := kitDriver(t)
			d.Preflight = func(context.Context, *driver.Start) error {
				called = true
				return nil
			}
			d.Run = func(context.Context, *driver.Start, driver.Host) ([]string, error) {
				called = true
				return nil, nil
			}
			req := &Request{Environ: []string{}, Start: &driver.Start{Contract: 1,
				Probe: tc.probe, GuestOS: tc.guest, Args: tc.args}}
			_, err := Call(context.Background(), d, CmdRun, req, &nullHost{})
			if tc.want == "" {
				if err != nil || !called {
					t.Fatalf("Call = %v, the driver called: %v", err, called)
				}
				return
			}
			var fe *driver.FixableError
			if !errors.As(err, &fe) || !strings.Contains(fe.Msg, tc.want) {
				t.Fatalf("Call = %v, want a fixable error holding %q", err, tc.want)
			}
			if called {
				t.Error("the driver's function was called")
			}
		})
	}
}
