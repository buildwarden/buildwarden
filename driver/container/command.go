package container

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/lesiw/ctrctl"

	"github.com/buildwarden/buildwarden/driver"
	"github.com/buildwarden/buildwarden/driver/drivercmd"
)

// BugURL is where the driver's defects are reported.
const BugURL = "https://github.com/buildwarden/buildwarden/issues/new"

// Driver is the container driver as the kit runs it
// (specs/driver-contract/v1.md): cmd/warden-driver-container's main is
// drivercmd.Main(container.Driver()).
func Driver() *drivercmd.Driver {
	return &drivercmd.Driver{
		Describe: drivercmd.Describe{Name: "container", Version: Version,
			Vendor: "buildwarden", BugURL: BugURL,
			Capabilities: drivercmd.Capabilities{Shell: true, Keep: "none",
				Exited: true, Containerfile: "translate",
				GuestOS:        []string{"linux"},
				ReservedRanges: []string{driver.ContainerBaseCIDR}},
			Settings: Settings},
		Preflight: preflight,
		Run:       run,
		Reap:      reap,
		Doctor:    doctor,
		Clean:     clean,
		Attach:    attach,
	}
}

// state is the driver's state file: the runtime the build runs on, which
// reap and attach use whatever their own settings say (DRV-61, DRV-C10).
type state struct {
	Runtime string `json:"runtime"`
}

// preflight is the probe of run: it refuses a relay image that is not one,
// and resolves the runtime (the setting, else detection), refusing one that
// is not supported or not installed, or a detected one that does not
// answer, before anything is created (Behaviour 20). A named runtime's
// engine is not asked here; the build's first engine call is (checkEngine).
func preflight(_ context.Context, start *driver.Start) error {
	_, err := checkedRunner(start.Settings)
	return err
}

// checkedRunner is buildRunner with the runtime set names, when it names
// one, checked as installed: the probe's checks.
func checkedRunner(set driver.Settings) (*runner, error) {
	d, err := buildRunner(set)
	if err != nil {
		return nil, err
	}
	if err := checkNamedRuntime(d.runtime, set); err != nil {
		return nil, err
	}
	return d, nil
}

// buildRunner checks set's relay image and resolves its runtime, as a
// build does (resolveBuildRuntime).
func buildRunner(set driver.Settings) (*runner, error) {
	img, _ := set.String("relay-image")
	if err := checkRelayImage(img, set.Source("relay-image")); err != nil {
		return nil, err
	}
	rt, startVM, err := resolveBuildRuntime(set)
	if err != nil {
		return nil, err
	}
	return &runner{runtime: rt, relayOrigin: set.Source("relay-image"),
		startFinchVM: startVM}, nil
}

// run is the build: the runtime resolved once more, as after a probe, and
// written to the state file before anything is created; then a named
// runtime's engine is asked, or a detected finch's stopped VM started, the
// build's first engine call (checkEngine).
func run(ctx context.Context, start *driver.Start, host driver.Host) ([]string, error) {
	d, err := buildRunner(start.Settings)
	if err != nil {
		return nil, err
	}
	if start.StateFile != "" {
		err := drivercmd.SaveState(start.StateFile, state{Runtime: d.runtime})
		if err != nil {
			return nil, err
		}
	}
	if err := checkEngine(ctx, d.runtime, start.Settings, d.startFinchVM); err != nil {
		return nil, err
	}
	img, _ := start.Settings.String("relay-image")
	req := &driver.BuildRequest{ContextDir: start.ContextDir, Image: start.Image,
		GuestOS: start.GuestOS, BuildScript: start.BuildScript,
		BaseImage: start.BaseImage, TempDir: start.TempDir, RelayImage: img}
	return d.Run(ctx, req, start, host)
}

// checkEngine is the build's first engine call on the runtime rt that set
// names, or on a detected finch whose start is pending (startVM): its
// check, given doctor's time. For docker, podman and Linux finch that is
// the version query, and one that fails is the error a28 gives, with the
// start hint and a pointer to warden doctor; for finch with a VM it is
// checkFinchVM. The output directory warden made is left after an error,
// as after any failed build. Another detected runtime has just answered
// detection's query, and is not asked again.
func checkEngine(ctx context.Context, rt string, set driver.Settings, startVM bool) error {
	if v, _ := set.String("runtime"); v == "" && !startVM {
		return nil
	}
	if checksVMStatus(rt) {
		return checkFinchVM(ctx, set)
	}
	if runtimeAnswers(rt, doctorTimeout) {
		return nil
	}
	return driver.Fixable(runtimeStartHint(rt)+"; warden doctor checks it",
		"container runtime %s is installed but not running (`%s` failed)",
		rt, versionCommand(rt))
}

// checkFinchVM asks finch its VM's state, with doctorTimeout, and starts a
// stopped VM when start_finch_vm is true (Decision 4). A stopped VM with
// the setting false, and a VM that does not exist or whose state is not
// known, are never started: the build fails with Decision 5's error.
func checkFinchVM(ctx context.Context, set driver.Settings) error {
	vm := finchVMState(doctorTimeout)
	switch {
	case vm.state == vmRunning:
		return nil
	case vm.state != vmStopped:
		return finchVMError(vm, "")
	}
	start, where := startFinchVM(set)
	if !start {
		return finchVMError(vm, where)
	}
	return startFinchVMNow(ctx, buildStderr, where)
}

// buildStderr is the driver's standard error in run, which warden shows;
// tests capture it.
var buildStderr io.Writer = os.Stderr

// startFinchVMNow starts finch's stopped VM: it says so on w, naming the
// setting and where its value came from, runs `finch vm start` with its
// output on w, and asks the state again. The start has no time limit of its
// own but the build's context (Decision 8, a6): finch returns when lima
// reports the VM up or gives up waiting, and a limit of ours that killed
// it would leave the VM starting behind an error that says it is not. The
// VM is left running after the build, as a start by hand leaves it.
func startFinchVMNow(ctx context.Context, w io.Writer, where string) error {
	fmt.Fprintf(w, "[warden] finch's VM is stopped; starting it (finch vm start), "+
		"as [driver.container] start_finch_vm is true (%s)\n", where)
	cmd := exec.CommandContext(ctx, "finch", "vm", "start")
	cmd.Stdout, cmd.Stderr = w, w
	// As in runtimeAnswers: limactl can outlive finch and hold the output.
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return finchVMDidNotStart(" " + err.Error())
	}
	if vm := finchVMState(doctorTimeout); vm.state != vmRunning {
		return finchVMDidNotStart(", then `finch vm status`: " + vmStateWord(vm))
	}
	return nil
}

// stateRuntime is the runtime of a build: the one its state file names,
// checked again as any other value is, else the one set resolves to. set is
// read only when there is no state file (DRV-C10).
func stateRuntime(stateFile string, set driver.Settings) (string, error) {
	var st state
	found, err := drivercmd.LoadState(stateFile, &st)
	if err != nil {
		return "", err
	}
	if !found {
		return resolveRuntime(set)
	}
	if rt, ok := supportedRuntime(st.Runtime); ok {
		return rt, nil
	}
	return "", driver.Fixable("remove the file; warden clean then reaps the build "+
		"with the runtime its settings name",
		"the state file %s names the runtime %q; the container driver supports %s",
		stateFile, st.Runtime, runtimeNames("and"))
}

// reap removes what build req.BuildID left: its containers, network, dev
// relay image and work directories. A runtime that does not answer is an
// error, never nothing to remove (DRV-24); finch's VM is not started.
func reap(_ context.Context, req *drivercmd.ReapRequest) (int, error) {
	rt, err := stateRuntime(req.StateFile, req.Settings)
	if err != nil {
		return 0, err
	}
	useRuntime(rt)
	w := stderrOf(req.Streams)
	removed, err := removeResources(w, func(id string) bool {
		return id == req.BuildID
	})
	if err != nil {
		return removed, notAnswering(rt, rt)
	}
	n, err := removeWorkDirs(w, req.TempDir, func(id string) bool {
		return id == req.BuildID
	})
	return removed + n, err
}

// doctor checks what a build checks before it creates anything: the relay
// image's shape and the runtime, which it names (DRV-25). It resolves the
// runtime as the build does, so the two choose the same one, and is the
// health check of it (doctorRuntime): a named runtime must answer its
// check within doctorTimeout, and one that does not blocks it with the
// fixable error and the start hint (a28). It never starts finch's VM: a
// stopped one that a build would start (start_finch_vm true) is reported
// on a line under the runtime's, and does not block (Decision 6, a8).
// warden prints ok after it when nothing blocks.
func doctor(_ context.Context, req *drivercmd.DoctorRequest) (bool, error) {
	img, _ := req.Settings.String("relay-image")
	if err := checkRelayImage(img, req.Settings.Source("relay-image")); err != nil {
		return false, err
	}
	rt, note, err := doctorRuntime(req.Settings)
	if err != nil {
		return false, err
	}
	out := stdoutOf(req.Streams)
	fmt.Fprintf(out, "container runtime: %s\n", rt)
	if note != "" {
		fmt.Fprintln(out, note)
	}
	return false, nil
}

// clean removes the containers, networks and dev relay images of every build
// that is neither in keep_ids nor waited on by a live driver's waiter
// (DRV-27). It detects as resolveRuntime does, and never starts finch's VM.
func clean(_ context.Context, req *drivercmd.CleanRequest) (int, error) {
	rt, err := resolveRuntime(req.Settings)
	if err != nil {
		return 0, err
	}
	useRuntime(rt)
	live := liveProcessBuilds()
	if live == nil {
		live = map[string]bool{}
	}
	for _, id := range req.KeepIDs {
		live[id] = true
	}
	dead := func(id string) bool { return !live[id] }
	removed, err := removeResources(stderrOf(req.Streams), dead)
	if err != nil {
		return removed, notAnswering(rt, rt)
	}
	// And their work directories, as reap removes a build's (DRV-27). One
	// that cannot be removed, such as another user's in a shared temporary
	// directory, is reported and passed over.
	w := stderrOf(req.Streams)
	n, err := removeWorkDirs(w, req.TempDir, dead)
	if err != nil {
		fmt.Fprintf(w, "warning: %v\n", err)
	}
	return removed + n, nil
}

// attach enters the held build of req.BuildID on the runtime its state file
// names (DRV-28); a held build's runtime is up, and finch's VM is not
// started.
func attach(_ context.Context, req *drivercmd.AttachRequest) (int, error) {
	rt, err := stateRuntime(req.StateFile, req.Settings)
	if err != nil {
		return 0, err
	}
	return (&runner{runtime: rt}).Attach(req.BuildID, stdinOf(req.Streams),
		stdoutOf(req.Streams), stderrOf(req.Streams))
}

// useRuntime makes rt the runtime ctrctl and the listings run.
func useRuntime(rt string) { ctrctl.Cli = []string{rt} }

// The streams of a command that inherits the terminal; nil is the
// process's own.
func stdinOf(s drivercmd.Streams) io.Reader {
	if s.Stdin == nil {
		return os.Stdin
	}
	return s.Stdin
}

func stdoutOf(s drivercmd.Streams) io.Writer {
	if s.Stdout == nil {
		return os.Stdout
	}
	return s.Stdout
}

func stderrOf(s drivercmd.Streams) io.Writer {
	if s.Stderr == nil {
		return os.Stderr
	}
	return s.Stderr
}
